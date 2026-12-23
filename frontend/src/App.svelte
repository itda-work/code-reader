<script lang="ts">
  import { onMount, tick } from "svelte";
  import {
    pickBackend, type Answer, type AppInfo, type FileData, type LangChanged, type LangStatus, type Listing, type Location, type RepoInfo,
    type SymbolAnswer, type TrustInfo, type TypographyInfo,
  } from "./lib/bridge";
  import { applyVars, loadCodeFont, profileVars, type FontState } from "./lib/profile";
  import { History } from "./lib/history";
  import { prepare, type Prepared } from "./lib/fuzzy";
  import { isAt, langOf, wordAtText, type Lang, type MenuItem, type Spot } from "./lib/nav";
  import FileTree from "./components/FileTree.svelte";
  import CodeView from "./components/CodeView.svelte";
  import QuickOpen from "./components/QuickOpen.svelte";
  import LocationList from "./components/LocationList.svelte";
  import SymbolPicker from "./components/SymbolPicker.svelte";
  import TrustBand from "./components/TrustBand.svelte";
  import ContextMenu from "./components/ContextMenu.svelte";
  import TitleBar from "./components/TitleBar.svelte";
  import SearchPanel from "./components/SearchPanel.svelte";
  import RelationPanel from "./components/RelationPanel.svelte";
  import ChatPanel, { type Context as ChatContext } from "./components/ChatPanel.svelte";
  import { Conversation } from "./lib/chat.svelte";
  import ChangeInbox from "./components/ChangeInbox.svelte";
  import ChangePane from "./components/ChangePane.svelte";
  import FileNote from "./components/FileNote.svelte";
  import StatusBar from "./components/StatusBar.svelte";
  import LangDetail from "./components/LangDetail.svelte";
  import { Changes } from "./lib/changes.svelte";
  import { placeNow, textOf } from "./lib/changeview";
  import type { GraphView } from "./lib/graph";
  import { Relations } from "./lib/relations.svelte";
  import { AuthorController, declRanges, declsIn, OverlayController, stillThere, symbolPath, type Shown } from "./lib/inlays";
  import type { ChatPanelState, Inlays, SearchOptions, ViewSettings } from "./lib/bridge/types";
  import type { LinkAnswer } from "./lib/doclinks";
  import { PeekBox } from "./lib/peek";
  import { folderLang } from "./lib/modgraph";
  import { codeProbe } from "./lib/probe";

  // ---- the app, the folder, the file on screen ----

  const backend = pickBackend();
  const history = new History();

  let info = $state<AppInfo>({ name: "", initialRepo: "", settingsError: "", reopen: "" });
  let typo = $state<TypographyInfo | null>(null);
  let font = $state<FontState | null>(null);
  let fontNoticeHidden = $state(false);

  let repo = $state<RepoInfo | null>(null);
  let recent = $state<string[]>([]);
  let repoError = $state("");

  let listing = $state<Listing | null>(null);
  let listing_loading = $state(false);
  let listError = $state("");
  let prepared: Prepared[] = $state([]);

  let file = $state<FileData | null>(null);
  let fileError = $state("");
  let loadingPath = $state("");
  let langName = $state("");
  let reloadedAt = $state(0);

  let sidebar = $state(true);
  // the title band (real window only): full screen hides the window buttons,
  // and the band's text dims while the window is behind others
  let fullscreen = $state(false);
  let windowActive = $state(document.hasFocus());
  let quick = $state(false);
  let canBack = $state(false);
  let canForward = $state(false);

  let tree = $state<FileTree>();
  let code: CodeView;
  let root: HTMLDivElement;

  // ---- trust and language servers ----

  let trustInfo = $state<TrustInfo | null>(null);
  let trustDismissed = $state(false);
  let langs = $state<Record<string, LangStatus>>({});
  let langDetail = $state(false);

  const fileLang = $derived<Lang>(file?.kind === "text" ? langOf(file.path) : "");
  const curLang = $derived(fileLang ? langs[fileLang] : undefined);
  const settledState = (s?: LangStatus) => s?.state === "ready" || s?.state === "unknown";
  const showTrustBand = $derived(!!repo && !!trustInfo && !trustInfo.trusted && !trustDismissed && !!fileLang);

  async function refreshTrust() {
    try {
      trustInfo = await backend.trust();
    } catch {
      trustInfo = null;
    }
    code?.refreshLinks();
    trustForAuthors();
    changes.trust(trustInfo?.trusted === true);
  }

  function trustForAuthors() {
    if (trustInfo?.trusted) askAuthors();
    else authors.forget();
  }

  async function refreshLangs() {
    const all = await backend.languages().catch(() => [] as LangStatus[]);
    const next: Record<string, LangStatus> = {};
    for (const s of all) if (s.lang) next[s.lang] = s;
    langs = next;
  }

  // Trusting asks in a system dialog first (the core does). One click, one
  // question: a second click before the dialog is up is not a request.
  let trustAsking = false;

  async function setTrust(on: boolean) {
    if (on) {
      if (trustAsking) return;
      trustAsking = true;
    }
    try {
      trustInfo = await backend.setTrust(on);
    } catch (e) {
      say(`신뢰를 바꾸지 못했습니다: ${(e as Error).message ?? e}`);
      return;
    } finally {
      if (on) trustAsking = false;
    }
    if (on && !trustInfo.trusted) return; // cancelled: the band stays as it was
    code?.refreshLinks();
    trustForAuthors();
    changes.trust(trustInfo.trusted);
    notice = "";
    await refreshLangs();
    if (on && file?.kind === "text") backend.watchFile(file.path, file.hash).catch(() => {}); // starts the server for this file
    if (!on) trustDismissed = true;
  }

  function onLangStatus(st: LangStatus) {
    if (!st.lang) {
      // trust changed
      refreshTrust();
      refreshLangs();
      return;
    }
    langs = { ...langs, [st.lang]: st };
    const settled = st.state === "ready" || st.state === "unknown";
    if (st.lang === fileLang) {
      code?.refreshLinks();
      // The core forgot its counts with this change; so does the screen. A
      // server that is not ready any more takes its counts off at once.
      overlays.forget(settled);
      if (settled && fileOutline?.state !== "final") loadFileOutline();
      else refreshOverlays();
    }
    // the answer on screen is asked again once the server is settled
    if (panel && panel.kind !== "definition" && !panel.stale && panel.lang === st.lang && settled && panel.answer) askPanel(false);
    if (settled) relations.settled(st.lang);
    if (picker === "symbols" && settled) pickerRef?.refresh();
    if (picker === "outline" && settled && outlineAnswer?.state !== "final" && file) loadOutline();
  }

  // ---- line-end hints, last authors, reading aids ----

  // line-end hints, semantic marks, and the symbol path after the file path
  let inlays = $state<Inlays>({ useCounts: true, inferredTypes: true, lastAuthor: true });
  let fileOutline = $state<SymbolAnswer | null>(null);
  let outlineHash = ""; // the content fileOutline is for
  // reading aids: wrapping prose files, the minimap, doc comments as prose
  let viewSet = $state<ViewSettings>({ wrap: true, minimap: true, docTypeset: true, hover: true, sameName: true, problems: "auto" });
  let readLine = $state(1);
  let lastShown: Shown = { counts: new Map(), hints: [], marks: [] };
  const overlays = new OverlayController(backend, (s) => {
    lastShown = s;
    code?.paint(s, { counts: inlays.useCounts, types: inlays.inferredTypes });
  });

  // last authors: asked and drawn apart from the rest, so nothing waits for git
  let authorNote = $state("");
  const authors = new AuthorController(backend, (items, note) => {
    authorNote = note;
    code?.paintAuthors(items);
  });

  /** Ask who last changed the declarations of the file on screen, if that is known to be askable. */
  function askAuthors() {
    if (!inlays.lastAuthor || !fileLang || !file || trustInfo?.trusted !== true) return;
    if (fileOutline?.state !== "final" || outlineHash !== file.hash) return; // asked once the outline is here
    authors.ask(declRanges(fileOutline.symbols));
  }

  /** The text on screen is now f's. */
  function authorsFor(f: FileData | null) {
    authors.setText(f?.kind === "text" ? f.path : "", f?.kind === "text" ? f.hash : "");
  }

  const crumbs = $derived(fileOutline?.state === "final" ? symbolPath(fileOutline.symbols, readLine) : []);

  /** Lines first..last are on screen: ask what is missing for them. */
  function onViewport(first: number, last: number) {
    readLine = code.readingLine();
    shownLines = { first, last };
    if (!fileLang || !file || trustInfo?.trusted === false || !settledState(curLang)) return;
    const syms = fileOutline?.state === "final" ? fileOutline.symbols : null;
    overlays.visible(first, last, syms ? declsIn(syms, first, last) : [], {
      counts: inlays.useCounts && !!syms, types: inlays.inferredTypes, marks: true,
    });
  }

  function refreshOverlays() {
    const r = code?.visibleLines();
    if (r) onViewport(r.first, r.last);
  }

  let outlineSeq = 0;
  async function loadFileOutline() {
    if (!file || !fileLang || trustInfo?.trusted === false) return;
    const path = file.path;
    const hash = file.hash;
    const my = ++outlineSeq;
    const a = await backend.outline(path).catch(() => null);
    if (my !== outlineSeq || file?.path !== path) return;
    fileOutline = a;
    outlineHash = hash;
    refreshOverlays();
    askAuthors();
  }

  async function toggleInlay(k: keyof Inlays) {
    inlays = { ...inlays, [k]: !inlays[k] };
    code?.paint(lastShown, { counts: inlays.useCounts, types: inlays.inferredTypes });
    refreshOverlays();
    if (k === "lastAuthor" && !inlays.lastAuthor) authors.forget();
    try {
      inlays = await backend.setInlays(inlays);
      if (k === "lastAuthor") askAuthors(); // after saving: switching off makes the core drop its work
    } catch (e) {
      say(`설정을 저장하지 못했습니다: ${(e as Error).message ?? e}`);
    }
  }

  /** Where a code link in a doc comment goes: only a place inside the folder, and only once the server can answer. */
  async function linkAsk(path: string, line: number, col: number): Promise<LinkAnswer> {
    const lang = langOf(path);
    if (!lang || trustInfo?.trusted !== true || !settledState(langs[lang])) return "later";
    const a = await backend.definition(path, line, col).catch(() => null);
    if (!a || a.state === "counting" || a.state === "unavailable") return "later";
    return a.items.find((l) => l.path) ?? null;
  }

  async function toggleView(k: keyof ViewSettings) {
    viewSet = { ...viewSet, [k]: !viewSet[k] };
    code?.setView(viewSet);
    try {
      viewSet = await backend.setView(viewSet);
    } catch (e) {
      say(`설정을 저장하지 못했습니다: ${(e as Error).message ?? e}`);
    }
  }

  // ---- going to a place: definition, implementation, uses ----

  type PanelKind = "references" | "implementation" | "definition";
  interface Panel {
    kind: PanelKind;
    title: string;
    what: string;
    subject: string;
    path: string;
    at: Spot;
    lang: Lang;
    answer: Answer | null;
    /** the asked place no longer holds the asked word: not asked again */
    stale: boolean;
  }
  let panel = $state<Panel | null>(null);
  let panelSeq = 0;
  let list = $state<LocationList>();

  /** The identifier around a place, for the list's title. */
  function wordAt(at: Spot): string {
    const v = code?.editor();
    if (!v) return "";
    const line = v.state.doc.line(Math.min(at.line, v.state.doc.lines)).text;
    const isWord = (c: string) => /[\p{L}\p{N}_]/u.test(c);
    let s = at.col, e = at.col;
    while (s > 0 && isWord(line[s - 1])) s--;
    while (e < line.length && isWord(line[e])) e++;
    return line.slice(s, e);
  }

  function here(at?: Spot): { path: string; at: Spot } | null {
    if (!file || file.kind !== "text") return null;
    const spot = at ?? code.caret();
    if (!spot) return null;
    if (!langOf(file.path)) {
      say("이 파일에는 언어 서버가 없습니다. 구문 강조와 찾기만 됩니다.");
      return null;
    }
    return { path: file.path, at: spot };
  }

  function explainUnavailable(a: Answer | SymbolAnswer) {
    if (a.server?.state === "untrusted") {
      trustDismissed = false;
      say("이 폴더를 신뢰하지 않아 언어 서버를 띄우지 않았습니다. 위의 띠에서 켤 수 있습니다.");
    } else say(a.reason ?? "답이 없습니다.");
  }

  /** Jump to a location inside the folder, recording it in back/forward
   * (with the relation picture as it is now, when one is open; leaving is
   * what the step being left showed). */
  async function jumpTo(loc: Location, focusCode = true, leaving?: GraphView) {
    if (!loc.path) {
      say(`저장소 밖이라 열지 않습니다: ${loc.outside}`);
      return;
    }
    const top = Math.max(1, loc.start.line - 6);
    const fromLine = file ? code.currentLine() : undefined;
    const place = { path: loc.path, line: top, target: loc.start.line, col: loc.start.col, graph: relations.pic?.view ?? undefined };
    if (!(file && file.path === loc.path && file.kind === "text")) await openFile(loc.path, top, false);
    if (file?.path === loc.path) {
      changes.pane = false;
      history.jump(place, fromLine, leaving);
      syncNav();
      code.revealRange(loc.start, loc.end);
      if (focusCode) code.focus();
    }
  }

  async function goDefinition(at?: Spot, viaClick = false) {
    const h = here(at);
    if (!h) return;
    const a = await backend.definition(h.path, h.at.line, h.at.col);
    const inside = a.items.filter((l) => l.path);
    if (a.state === "unavailable") return explainUnavailable(a);
    if (!a.items.length) {
      say(a.state === "counting" ? "언어 서버가 색인 중이라 아직 찾지 못했습니다. 잠시 뒤 다시 해 보세요." : `「${wordAt(h.at)}」의 정의를 찾지 못했습니다.`);
      return;
    }
    // ⌘-click on the definition itself shows its uses (as in PyCharm).
    if (viaClick && a.items.some((l) => isAt(l, h.path, h.at.line, h.at.col))) return showList("references", h.at);
    if (a.items.length === 1 && inside.length === 1) return jumpTo(inside[0]);
    if (!inside.length && a.items.length === 1) return say(`정의가 저장소 밖에 있어 열지 않습니다: ${a.items[0].outside}`);
    panel = { kind: "definition", title: "정의", what: "정의", subject: wordAt(h.at), path: h.path, at: h.at, lang: langOf(h.path), answer: a, stale: false };
  }

  async function askPanel(fresh: boolean) {
    if (!panel) return;
    const my = ++panelSeq;
    const p = panel;
    if (fresh) p.answer = null;
    const f = p.kind === "references" ? backend.references : backend.implementation;
    const a = await f(p.path, p.at.line, p.at.col);
    if (my !== panelSeq || !panel) return;
    panel.answer = a;
    if (p.kind === "implementation" && fresh && a.state === "final" && a.items.length === 1 && a.items[0].path) {
      const only = a.items[0];
      panel = null;
      jumpTo(only);
    }
  }

  async function showList(kind: "references" | "implementation", at?: Spot) {
    const h = here(at);
    if (!h) return;
    searchOpen = false;
    relations.hide();
    panel = {
      kind, title: kind === "references" ? "사용처" : "구현", what: kind === "references" ? "사용처" : "구현",
      subject: wordAt(h.at), path: h.path, at: h.at, lang: langOf(h.path), answer: null, stale: false,
    };
    await askPanel(true);
    if (panel?.answer?.state === "unavailable" && panel.answer.server?.state === "untrusted") trustDismissed = false;
  }

  function closePanel() {
    panel = null;
    code.focus();
  }

  // ---- open answers follow the disk ----

  // Disk changes given to a server: open answers follow them. Changes that
  // keep coming are gathered and asked about once.
  let changeTimer: ReturnType<typeof setTimeout> | undefined;
  const changedPaths = new Set<string>();
  let changedLangs = new Set<string>();
  function onLangChanged(ch: LangChanged) {
    for (const p of ch.paths) changedPaths.add(p);
    changedLangs.add(ch.lang);
    clearTimeout(changeTimer);
    changeTimer = setTimeout(followChanges, 300);
  }

  async function followChanges() {
    const paths = new Set(changedPaths);
    const langsNow = changedLangs;
    changedPaths.clear();
    changedLangs = new Set();
    const p = panel;
    if (p && p.kind !== "definition" && !p.stale && langsNow.has(p.lang)) {
      let same = true;
      if (paths.has(p.path)) {
        const f = await backend.readFile(p.path).catch(() => null);
        same = f?.kind === "text" && wordAtText(f.content, p.at.line, p.at.col) === p.subject;
      }
      if (panel === p) {
        if (same) askPanel(false);
        else p.stale = true;
      }
    }
    relations.changed(langsNow);
    if (picker === "outline" && file && paths.has(file.path)) loadOutline();
    peek?.changed(paths);
    if (fileLang && langsNow.has(fileLang)) {
      code?.refreshLinks();
      overlays.forget(true);
      if (file && paths.has(file.path)) loadFileOutline();
      else refreshOverlays();
    }
  }

  // ---- peek (⌥Space definition, ⇧⌥Space uses): one at a time, under the caret's line ----

  let peek: PeekBox | null = null;
  let peekSeq = 0;

  function closePeek(focusCode = true) {
    if (!peek) return;
    peekSeq++;
    code?.closePeek();
    peek.destroy();
    peek = null;
    if (focusCode) code?.focus();
  }

  async function openPeek(kind: "definition" | "references", at?: Spot) {
    if (!file || file.kind !== "text") return;
    const spot = at ?? code.caret();
    if (!spot) return;
    closePeek(false);
    const path = file.path;
    const box = new PeekBox({
      kind, subject: wordAt(spot), lineHeight: code.editor()?.defaultLineHeight ?? 23,
      read: (p) => backend.readFile(p).catch(() => null),
      onopen: (loc) => {
        closePeek(false);
        jumpTo(loc);
      },
      onclose: () => closePeek(),
    });
    peek = box;
    const my = ++peekSeq;
    code.openPeek(spot.line, box);
    tick().then(() => box.dom.focus({ preventScroll: true }));
    if (!langOf(path)) return box.say("이 파일에는 언어 서버가 없어 엿볼 수 없습니다.");
    if (trustInfo?.trusted === false) {
      trustDismissed = false;
      return box.say("이 폴더를 신뢰하면 엿볼 수 있습니다. 위의 띠에서 켤 수 있습니다.");
    }
    const ask = kind === "definition" ? backend.definition : backend.references;
    const a = await ask(path, spot.line, spot.col).catch((e) => ({ state: "unavailable", reason: String(e), items: [] }) as unknown as Answer);
    if (my !== peekSeq) return;
    if (a.state === "unavailable") {
      return box.say(a.server?.state === "untrusted" ? "이 폴더를 신뢰하면 엿볼 수 있습니다. 위의 띠에서 켤 수 있습니다." : a.reason ?? "답이 없습니다.");
    }
    if (a.state === "counting" && !a.items.length) return box.say("언어 서버가 세는 중입니다. 준비되면 다시 엿보세요.");
    if (!a.items.length) return box.say(kind === "definition" ? `「${box.o.subject}」의 정의를 찾지 못했습니다.` : `「${box.o.subject}」의 사용처를 찾지 못했습니다.`);
    box.setItems(a.items);
  }

  // ---- relation pictures (⌃⌥H calls, ⌃H types, ⌃⌥M modules) ----

  const relations: Relations = new Relations(backend, history, {
    file: () => file,
    files: () => listing?.files ?? [],
    caret: () => code.caret(),
    line: () => code.currentLine(),
    here,
    jumpTo,
    syncNav,
    showFolder,
    clearBottom: () => {
      panel = null;
      searchOpen = false;
    },
    focusCode: () => code.focus(),
    say,
    explainUnavailable,
  });

  /** A folder node: the code stays, the folder is opened in the tree. */
  function showFolder(dir: string) {
    if (dir === ".") return;
    sidebar = true;
    tick().then(() => tree?.reveal(dir, false, true));
  }

  // ---- outline (⌘F12) and symbols (⌥⌘O) ----

  let picker = $state<"outline" | "symbols" | null>(null);
  let pickerRef = $state<SymbolPicker>();
  let outlineAnswer = $state<SymbolAnswer | null>(null);
  let outlineLine = $state(1);

  async function loadOutline() {
    if (!file) return;
    const path = file.path;
    const a = await backend.outline(path);
    if (file?.path === path) outlineAnswer = a;
  }

  function openOutline() {
    if (!here()) return;
    outlineAnswer = null;
    // the caret's line (a click or a jump puts it where one is reading)
    outlineLine = code.caret()?.line ?? code.currentLine();
    picker = "outline";
    loadOutline();
  }

  function openSymbols() {
    if (!repo) return;
    picker = "symbols";
  }

  async function pickSymbol(loc: Location) {
    picker = null;
    await jumpTo(loc);
  }

  // ---- text search (⇧⌘F) ----

  let searchOpen = $state(false);
  let searchInit = $state<SearchOptions>({ query: "", caseSensitive: false, word: false, regexp: false });
  let searchRef = $state<SearchPanel>();

  function openSearch() {
    if (!repo) return;
    const v = code?.editor();
    const sel = v ? v.state.sliceDoc(v.state.selection.main.from, v.state.selection.main.to) : "";
    if (sel && !sel.includes("\n")) searchInit = { ...searchInit, query: sel };
    panel = null;
    relations.hide();
    if (searchOpen) searchRef?.focusField();
    searchOpen = true;
  }

  function closeSearch(last: SearchOptions) {
    searchInit = last;
    searchOpen = false;
    code.focus();
  }

  /** Open a search result; a line that no longer reads the same is marked and searched again. */
  async function openFound(loc: Location) {
    if (!loc.path) return;
    const now = await backend.readFile(loc.path).catch(() => null);
    await jumpTo(loc, false);
    if (now?.kind !== "text" || !stillThere(loc, now.content)) {
      searchRef?.markStale(loc);
      say("이 결과는 낡았습니다. 그 줄이 찾은 뒤에 바뀌어 다시 찾습니다.");
    }
  }

  // ---- change inbox (⌘0): it takes the tree's place, its pane the code's ----

  const changes = new Changes(backend, { say, unsay: (msg) => notice === msg && say("") });
  let inboxRef = $state<ChangeInbox>();
  let paneRef = $state<ChangePane>();
  let sidebarBefore = true; // the side panel as it was when the inbox opened
  const pane = $derived(changes.open && changes.pane && !!repo ? changes.current : null);

  async function showInbox() {
    if (!repo) return;
    if (!changes.open) {
      sidebarBefore = sidebar;
      changes.show();
    }
    sidebar = true;
    await tick();
    inboxRef?.focus();
  }

  /** The menu of commits, from wherever the keys are. */
  async function commitMenu() {
    if (!changes.menu) await showInbox();
    await inboxRef?.toggleMenu();
  }

  function hideInbox() {
    changes.hide();
    sidebar = sidebarBefore;
    code.focus();
  }

  /** The tab with the tree. */
  async function showTree() {
    changes.hide();
    sidebar = true;
    await tick();
    tree?.focus();
  }

  function hidePane() {
    changes.pane = false;
    code.focus();
  }

  /** ⏎: the code of the change on screen. Its pane goes away; ⌘⏎ brings it back. */
  async function openChange() {
    if (changes.range) return openNow();
    const it = pane;
    if (it?.t !== "row") return;
    const { path, sides, file: f } = it.entry;
    if (!sides) return;
    if (!sides.new) return say(f.kind === "removed" ? "지운 파일이라 코드에서 열 것이 없습니다" : "지금은 없는 파일입니다");
    const line = paneRef?.place() ?? 1;
    if (sides.new.kind !== "text") await openFile(path);
    else await jumpTo({ path, start: { line, col: 0 }, end: { line, col: 0 } }, false);
    changes.pane = false;
    code.focus();
  }

  /** ⏎ on a change of a commit: the file as it is now, where the declaration is in it. */
  async function openNow() {
    const it = pane;
    if (it?.t !== "row" || !it.entry.sides) return;
    const { path, sides } = it.entry;
    const line = paneRef?.place() ?? 1;
    let f: FileData;
    try {
      f = await backend.readFile(path);
    } catch (e) {
      return say(`열지 못했습니다: ${(e as Error).message ?? e}`);
    }
    if (pane?.id !== it.id) return; // went on meanwhile
    if (f.kind === "missing") return say("지금은 없는 파일이라 열지 않았습니다");
    let words = "";
    if (f.kind !== "text") await openFile(path);
    else {
      const to = placeNow(path, it.shown.row.change, line, textOf(sides, "new"), f.content);
      await jumpTo({ path, start: { line: to.line, col: 0 }, end: { line: to.line, col: 0 } }, false);
      if (to.differs) words = "지금 파일은 이 커밋과 다릅니다";
      if (!to.found) words += ". 바뀐 곳을 지금 파일에서 찾지 못해 파일 처음을 엽니다";
    }
    changes.pane = false;
    code.focus();
    if (words) say(words);
  }

  /** Next, previous, mark: the change is on screen, so the keys its pane names go to it, wherever they were. */
  async function thenKeys(done: Promise<unknown>) {
    await done;
    await tick();
    if (!pane || document.activeElement?.closest(".inbox .list, .change .body, .chat, input, textarea")) return;
    if (sidebar) inboxRef?.focus();
    else paneRef?.focus();
  }

  /** The inbox's keys. None is heard in the conversation or in a field. */
  function inboxKey(e: KeyboardEvent): boolean {
    if (!repo || e.ctrlKey || quick || picker !== null || menu !== null || treeMenu !== null) return false;
    const a = document.activeElement as HTMLElement | null;
    if (a?.closest("input, textarea, [contenteditable=true], .chat")) return false;
    const mods = `${e.shiftKey ? "S" : ""}${e.altKey ? "A" : ""}${e.metaKey ? "M" : ""}`;
    // by the place of the key: with ⇧ or a Korean layout its letter is another one
    if (mods === "SM" && e.code === "Digit0") {
      if (!e.repeat) commitMenu();
      return true;
    }
    if (changes.menu) return false;
    if (mods === "M" && e.code === "Digit0") {
      if (changes.open && a?.closest(".side, .change")) hideInbox();
      else showInbox();
      return true;
    }
    if (!changes.open) return false;
    if (mods === "AM" && e.code === "Digit0") {
      if (!e.repeat) changes.turn();
    } else if ((mods === "AM" && e.key === "ArrowDown") || (mods === "" && e.key === "F7")) thenKeys(changes.step(1));
    else if ((mods === "AM" && e.key === "ArrowUp") || (mods === "S" && e.key === "F7")) thenKeys(changes.step(-1));
    else if (mods === "M" && e.key === "Enter") {
      if (!e.repeat) thenKeys(changes.markCurrent()); // a key held down reads nothing
    } else if (mods === "SM" && e.key === "Enter") {
      if (!e.repeat) changes.undo();
    } else return false;
    return true;
  }

  /** Keys that speak of the caret or the text of the code surface: under the change pane nobody sees where that is. */
  function codeKey(e: KeyboardEvent): boolean {
    if (e.ctrlKey) return e.code === "KeyH" || (e.altKey && e.code === "KeyM");
    if (e.altKey && !e.metaKey) return e.code === "Space" || e.key === "F7" || e.key === "Enter";
    return e.metaKey && (e.code === "KeyB" || (!e.altKey && (e.key === "F12" || (e.code === "KeyF" && !e.shiftKey))));
  }

  // ---- conversation (⌃⌥C) ----

  const chat = new Conversation(backend, (p) => {
    // a place an answer names, checked just now: its lines get the jump's mark
    jumpTo({ path: p.rel, start: { line: p.from, col: 0 }, end: { line: p.to, col: Number.MAX_SAFE_INTEGER } });
  });
  let chatSet = $state<ChatPanelState>({ open: false, width: 400, noticed: false });
  let chatRef = $state<ChatPanel>();
  let shownLines = $state<{ first: number; last: number } | null>(null);
  let selected = $state<ChatContext["selection"]>(null);

  const chatOpen = $derived(chatSet.open && !!repo);
  // Under the change pane no code is on screen, so none goes along; the pane's
  // old text never does.
  const chatContext = $derived<ChatContext>(pane ? { path: "", hash: "", visible: null, selection: null } : {
    path: file?.path ?? "", hash: file?.hash ?? "",
    visible: file?.kind === "text" && shownLines ? { from: shownLines.first, to: shownLines.last } : null,
    selection: file?.kind === "text" ? selected : null,
  });

  function keepChat(to: Partial<ChatPanelState>, save = true) {
    chatSet = { ...chatSet, ...to };
    if (save) backend.setChatPanel({ ...chatSet }).catch((e) => say(`설정을 저장하지 못했습니다: ${(e as Error).message ?? e}`));
  }

  function toggleChat(open = !chatSet.open) {
    if (!repo) return;
    if (open !== chatSet.open) keepChat({ open });
    if (open) tick().then(() => chatRef?.focus());
    else code.focus();
  }

  /** ⌥⏎ and the menu: ask about the selection, from the menu about the clicked line when nothing is selected. */
  function askAbout(at?: Spot) {
    if (at) code.selectLineAt(at);
    toggleChat(true);
  }

  // ---- right-click menus and the notice ----

  let menu = $state<{ x: number; y: number; at: Spot } | null>(null);
  let treeMenu = $state<{ x: number; y: number; path: string; dir: boolean } | null>(null);
  let notice = $state("");
  let noticeTimer: ReturnType<typeof setTimeout> | undefined;

  function say(msg: string) {
    notice = msg;
    clearTimeout(noticeTimer);
    noticeTimer = setTimeout(() => (notice = ""), 6000);
  }

  /** The file tree's right-click menu (the values are copied: the menu closes before its action runs). */
  function treeItems(m: { path: string; dir: boolean }): MenuItem[] {
    const { path, dir } = m;
    const ok = !!(dir ? folderLang(listing?.files ?? [], path, langOf) : langOf(path));
    return [{ label: dir ? "모듈 관계 (폴더로 묶어)" : "모듈 관계", keys: dir ? "" : "⌃⌥M", action: () => relations.openModules(path, dir), disabled: !ok }];
  }

  function menuItems(at: Spot): MenuItem[] {
    const ok = !!fileLang;
    return [
      { label: "정의로 가기", keys: "⌘B", action: () => goDefinition(at), disabled: !ok },
      { label: "구현으로 가기", keys: "⌥⌘B", action: () => showList("implementation", at), disabled: !ok },
      { label: "사용처 찾기", keys: "⌥F7", action: () => showList("references", at), disabled: !ok },
      { label: "정의 엿보기", keys: "⌥Space", action: () => openPeek("definition", at), disabled: !ok },
      { label: "사용처 엿보기", keys: "⇧⌥Space", action: () => openPeek("references", at), disabled: !ok },
      { label: "호출 관계 그림", keys: "⌃⌥H", action: () => relations.open("calls", at), disabled: !ok },
      { label: "타입 관계 그림", keys: "⌃H", action: () => relations.open("types", at), disabled: !ok },
      { label: "모듈 관계 그림", keys: "⌃⌥M", action: () => relations.openModules(), disabled: !ok },
      { label: "개요", keys: "⌘F12", action: openOutline, disabled: !ok },
      { label: "심볼 찾기", keys: "⌥⌘O", action: openSymbols },
      { label: "이 코드에 대해 묻기", keys: "⌥⏎", action: () => askAbout(at) },
      { label: "변경함", keys: "⌘0", action: showInbox },
    ];
  }

  // ---- opening a folder and a file, back and forward ----

  function setTitle() {
    const t = repo ? (file ? `${repo.name} — ${file.path}` : repo.name) : info.name;
    document.title = t;
    backend.setTitle(t).catch(() => {});
  }

  async function openRepo(path: string) {
    repoError = "";
    try {
      const r = await backend.openRepo(path);
      repo = r;
      file = null;
      fileError = "";
      code?.clear();
      history.clear();
      syncNav();
      listing = null;
      prepared = [];
      panel = null;
      picker = null;
      searchOpen = false;
      relations.reset();
      overlays.setFile("");
      authorsFor(null);
      fileOutline = null;
      trustDismissed = false;
      langs = {};
      shownLines = null;
      selected = null;
      chat.reset();
      changes.hide();
      changes.drop();
      setTitle();
      refreshTrust();
      refreshLangs();
      await refreshList();
    } catch (e) {
      repoError = `열지 못했습니다: ${path} (${(e as Error).message ?? e})`;
      recent = await backend.recentRepos();
    }
  }

  async function pickRepo() {
    const p = await backend.pickRepo();
    if (p) await openRepo(p);
  }

  let listSeq = 0;
  async function refreshList() {
    if (!repo) return;
    const my = ++listSeq;
    listing_loading = true;
    listError = "";
    try {
      const l = await backend.listFiles();
      if (my !== listSeq) return;
      listing = l;
      prepared = l.files.map(prepare);
    } catch (e) {
      if (my === listSeq) listError = String((e as Error).message ?? e);
    } finally {
      if (my === listSeq) listing_loading = false;
    }
  }

  let openSeq = 0;
  /** Open a file. record=false when moving through history. */
  async function openFile(path: string, line = 1, record = true) {
    if (!repo) return;
    const my = ++openSeq;
    const fromLine = file ? code.currentLine() : undefined;
    loadingPath = path;
    let f: FileData;
    try {
      f = await backend.readFile(path);
    } catch (e) {
      if (my !== openSeq) return;
      loadingPath = "";
      fileError = String((e as Error).message ?? e);
      file = null;
      return;
    }
    if (my !== openSeq) return;
    changes.pane = false; // what was asked for is the code
    loadingPath = "";
    fileError = "";
    if (record) history.visit({ path, line }, fromLine);
    syncNav();
    const prev = file;
    const newFile = prev?.path !== f.path;
    file = f;
    authorsFor(f);
    if (newFile) {
      closePeek(false);
      overlays.setFile(f.kind === "text" ? path : "");
      fileOutline = null;
      readLine = line;
    }
    if (!newFile && prev?.kind === "text" && f.kind === "text") {
      // The file on screen (back/forward, a jump inside it): only the line
      // moves, so counts, types, marks and folds stay as they are. Text that
      // changed takes the disk-change way: forget and reload, then move.
      if (f.content !== prev.content) {
        reloadedAt = Date.now();
        overlays.forget(true);
        code.reload(f);
        loadFileOutline();
      }
      code.moveTo(line);
    } else {
      if (f.kind === "text") code.show(f, line);
      else code.clear();
      if (newFile) loadFileOutline();
    }
    backend.watchFile(path, f.hash).catch(() => {});
    setTitle();
    tree?.reveal(path);
  }

  async function onDiskChange(path: string) {
    if (!file || path !== file.path) return;
    const f = await backend.readFile(path);
    if (!file || f.path !== file.path) return;
    peek?.changed(new Set([path]));
    const wasText = file.kind === "text";
    file = f;
    authorsFor(f);
    reloadedAt = Date.now();
    // the hints were for the old text; the server hears of the change through
    // lsp:changed, and the outline is asked again
    overlays.forget(true);
    if (f.kind === "text") {
      if (wasText) code.reload(f);
      else code.show(f, history.current?.line ?? 1);
    } else code.clear();
    loadFileOutline();
  }

  function syncNav() {
    canBack = history.canBack;
    canForward = history.canForward;
  }

  async function goBack() {
    const p = history.back(file ? code.currentLine() : undefined);
    if (p) await openFile(p.path, p.line, false);
    if (p?.target !== undefined && file?.path === p.path) code.placeCaret({ line: p.target, col: p.col ?? 0 });
    if (p?.graph) relations.restore(p.graph);
    syncNav();
  }

  async function goForward() {
    const p = history.forward(file ? code.currentLine() : undefined);
    if (p) await openFile(p.path, p.line, false);
    if (p?.target !== undefined && file?.path === p.path) code.placeCaret({ line: p.target, col: p.col ?? 0 });
    if (p?.graph) relations.restore(p.graph);
    syncNav();
  }

  // ---- keys ----

  function onkey(e: KeyboardEvent) {
    if (inboxKey(e)) {
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    // the menu of commits has ⏎, ⌥⏎, arrows and esc for itself
    if (changes.menu && !e.metaKey && !e.ctrlKey && document.activeElement?.closest(".inbox .menu")) return;
    if (pane && codeKey(e) && !(document.activeElement as HTMLElement | null)?.closest("input, textarea, .chat")) {
      say("변경을 보는 중입니다. ⏎로 코드를 연 뒤에 쓰세요.");
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    if (!quick && picker === null && menu === null && treeMenu === null && relations.key(e)) {
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    const overlay = quick || picker !== null || menu !== null;
    const inChat = !!(document.activeElement as HTMLElement | null)?.closest(".chat");
    if (repo && !overlay && e.altKey && !e.metaKey && !e.shiftKey && ((e.ctrlKey && e.code === "KeyC") || (!e.ctrlKey && e.key === "Enter" && !inChat))) {
      // ⌃⌥C opens and closes the conversation, ⌥⏎ opens it with the selection
      if (e.ctrlKey) toggleChat();
      else askAbout();
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    if (e.ctrlKey) return;
    if (inChat && e.altKey && !e.metaKey) return; // letters typed with ⌥
    // Esc closes the peek first, wherever the focus is; the next Esc the relation picture
    if (peek && e.key === "Escape" && !e.metaKey && !e.altKey && !e.shiftKey && !overlay) {
      closePeek();
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    if (e.key === "Escape" && !e.metaKey && !e.altKey && !e.shiftKey && relations.pic && !overlay) {
      relations.close();
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    if (pane && e.key === "Escape" && !e.metaKey && !e.altKey && !e.shiftKey && !overlay && !changes.menu
      && !(document.activeElement as HTMLElement | null)?.closest(".bottom, .chat, input, textarea")) {
      hidePane();
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    // PyCharm macOS keymap. With ⌥ held, e.key is a symbol, so use e.code.
    if (e.altKey && !e.metaKey && e.code === "Space") {
      // ⌥Space peeks at the definition, ⇧⌥Space at the uses; never from inside a peek
      if (!overlay && !(document.activeElement as HTMLElement | null)?.closest(".cm-peek")) openPeek(e.shiftKey ? "references" : "definition");
    } else if (e.altKey && !e.metaKey && !e.shiftKey && e.key === "F7") {
      if (!overlay) showList("references");
    } else if (e.altKey && e.metaKey && !e.shiftKey && e.code === "KeyB") {
      if (!overlay) showList("implementation");
    } else if (e.altKey && e.metaKey && !e.shiftKey && e.code === "KeyO") {
      if (!overlay) openSymbols();
    } else if (e.metaKey && !e.altKey && e.key === "F12") {
      if (!overlay) openOutline();
    } else if (e.metaKey && e.shiftKey && !e.altKey && (e.code === "KeyF" || e.key.toLowerCase() === "f")) {
      if (!overlay) openSearch();
    } else if (e.metaKey && e.shiftKey && !e.altKey && (e.code === "KeyO" || e.key.toLowerCase() === "o")) {
      if (repo && !overlay) quick = true;
    } else if (e.metaKey && !e.altKey && !e.shiftKey && (e.code === "KeyB" || e.key.toLowerCase() === "b")) {
      if (!overlay) goDefinition();
    } else if (!e.metaKey || e.altKey) {
      return;
    } else if (e.key.toLowerCase() === "p" && !e.shiftKey) {
      if (repo) quick = true;
    } else if (e.key === "[" || e.code === "BracketLeft") {
      goBack();
    } else if (e.key === "]" || e.code === "BracketRight") {
      goForward();
    } else if (e.key.toLowerCase() === "f" && !e.shiftKey) {
      if (quick) return;
      if (file?.kind === "text") code.find();
    } else if ((e.code === "KeyO" || e.key.toLowerCase() === "o") && !e.shiftKey) {
      pickRepo();
    } else if (e.key === "1") {
      // ⌘1 shows the tree and moves there; pressed in the tree it hides it
      // (⌘B now goes to the definition, as in PyCharm).
      if (changes.open) showTree();
      else if (sidebar && document.activeElement?.closest(".side")) {
        sidebar = false;
        code.focus();
      } else {
        sidebar = true;
        tick().then(() => tree?.focus());
      }
    } else return;
    e.preventDefault();
    e.stopPropagation();
  }

  async function pickFromQuick(path: string) {
    quick = false;
    await openFile(path);
    code.focus();
  }

  // ---- what the end-to-end and typography tests read (window.__cr) ----

  function probe() {
    return {
      state: () => ({
        repo: repo?.name ?? null,
        listing: listing ? listing.files.length : null,
        listSource: listing?.source ?? null,
        listCandidates: listing?.candidates ?? null,
        listConfirmMs: listing?.confirmMs ?? null,
        loadingList: listing_loading,
        path: file?.path ?? null,
        kind: file?.kind ?? null,
        line: file?.kind === "text" ? code.currentLine() : null,
        firstLine: code.editor()?.state.doc.line(1).text ?? null,
        docLines: code.editor()?.state.doc.lines ?? 0,
        title: document.title,
        font: font,
        lang: langName,
        canBack,
        canForward,
        quick,
        reloadedAt,
      }),
      ...codeProbe(() => code),
      setSidebar: (b: boolean) => (sidebar = b),
      openRepo: (p: string) => openRepo(p),
      open: (p: string) => openFile(p),
      lsp: () => ({
        trusted: trustInfo?.trusted ?? null,
        band: showTrustBand,
        langs: Object.fromEntries(Object.entries(langs).map(([k, v]) => [k, v.state])),
        statusText: document.querySelector("[data-testid=lang-status]")?.textContent?.trim() ?? null,
        panel: panel ? { kind: panel.kind, state: panel.answer?.state ?? null, n: panel.answer?.items.length ?? 0, subject: panel.subject, stale: panel.stale } : null,
        picker,
        notice,
        caret: code.caret(),
        selection: (() => {
          const v = code.editor();
          if (!v) return null;
          const s = v.state.selection.main;
          return v.state.sliceDoc(s.from, s.to);
        })(),
      }),
      overlays: () => {
        const v = code.editor();
        const texts = (sel: string) => [...(v?.dom.querySelectorAll(sel) ?? [])].map((e) => e.textContent ?? "");
        return {
          inlays: { ...inlays },
          view: { ...viewSet },
          counts: [...lastShown.counts.entries()],
          hints: lastShown.hints.length,
          marks: lastShown.marks.length,
          asked: { ...overlays.asked },
          outline: fileOutline?.state ?? null,
          readLine,
          crumbs: crumbs.map((c) => c.name),
          statusPath: document.querySelector("[data-testid=status-path]")?.textContent ?? null,
          // what is drawn
          uses: [...(v?.dom.querySelectorAll<HTMLElement>(".cm-inlay-uses") ?? [])].map((e) => ({ line: Number(e.dataset.line), text: e.textContent })),
          types: texts(".cm-inlay-type"),
          authors: [...(v?.dom.querySelectorAll<HTMLElement>(".cm-inlay-author") ?? [])].map((e) => ({ line: Number(e.dataset.line), text: e.textContent, title: e.title, whole: e.parentElement?.textContent ?? "" })),
          authorNote,
          authorsAsked: authors.asked,
          mutable: texts(".cm-sem-mutable"),
          self: texts(".cm-sem-self"),
          sticky: [...(v?.dom.querySelectorAll<HTMLElement>(".cm-sticky-row") ?? [])].map((e) => ({ line: Number(e.dataset.line), text: e.querySelector(".cm-sticky-code")?.textContent ?? "" })),
        };
      },
      search: () => (searchOpen ? searchRef?.probe() ?? null : null),
      peek: () => (peek ? peek.probe() : null),
      setView: async (v: Partial<ViewSettings>) => {
        for (const k of Object.keys(v) as (keyof ViewSettings)[]) if (viewSet[k] !== v[k]) await toggleView(k);
        return { ...viewSet };
      },
      chat: () => ({
        open: chatOpen, set: { ...chatSet }, state: { ...chat.state }, draft: chat.draft, error: chat.error, busy: chat.busy,
        turns: chat.turns.map((t) => ({
          id: t.id, text: t.text, phase: t.phase, stopped: t.stopped, problem: t.problem?.code ?? null, attached: $state.snapshot(t.attached),
          items: t.items.map((i) => (i.kind === "text" ? { text: i.view.text, drawn: i.view.dom.textContent } : { ...i.call })),
        })),
      }),
      changes: () => ({
        open: changes.open, range: changes.range ? [changes.range.first.hash, changes.range.last.hash, changes.range.n] : null, pane: pane ? paneRef?.probe() ?? null : null, state: changes.set?.state ?? null, base: changes.set?.base ?? null,
        scanning: changes.scanning, counts: { ...changes.counts }, allRead: changes.allRead, error: changes.error, cursor: changes.cursor,
        items: changes.items.map((i) => i.t === "row" ? `${i.shown.state} ${i.entry.path} › ${[...i.shown.row.container, i.shown.row.label].join(" › ")}`
          : i.t === "file" ? `file ${i.entry.path} ${i.entry.status}` : i.t),
      }),
      links: () => code.linkStats(),
      /** Ask the core directly (tests: what the language server answers at a place). */
      ask: (kind: "definition" | "references", path: string, line: number, col: number) =>
        (kind === "definition" ? backend.definition : backend.references)(path, line, col),
      relation: () => relations.probe(),
      relPanel: () => relations.panel,
      /** back/forward entries (tests): index and places, without the pictures */
      history: () => ({ index: (history as any).index, entries: (history as any).entries.map((e: any) => ({ path: e.path, line: e.line, target: e.target, col: e.col, graph: e.graph?.root?.name ?? null })) }),
      relSelectPath: (path: string) => { const v = relations.panel?.probe().nodes.find((n: any) => n.path === path); return v; },
    };
  }

  // ---- start ----

  onMount(() => {
    const off = backend.onFileChanged(onDiskChange);
    const offLang = backend.onLangStatus(onLangStatus);
    const offChanged = backend.onLangChanged(onLangChanged);
    const offGit = backend.onGitChanged(askAuthors);
    const offModules = backend.onModules((p) => relations.progress(p));
    const offChat = backend.onChat((e) => chat.take(e));
    const offMoved = backend.onChangesMoved(() => changes.moved());
    const onFocus = () => {
      if (repo) refreshList();
    };
    const onVis = () => {
      if (document.visibilityState === "visible") onFocus();
    };
    window.addEventListener("focus", onFocus);
    document.addEventListener("visibilitychange", onVis);
    const onActive = () => (windowActive = true);
    const onInactive = () => (windowActive = false);
    let fsSeq = 0;
    const onResize = () => {
      const my = ++fsSeq;
      backend.isFullscreen().then((v) => { if (my === fsSeq) fullscreen = v; }).catch(() => {});
    };
    if (backend.titleBar) {
      window.addEventListener("focus", onActive);
      window.addEventListener("blur", onInactive);
      window.addEventListener("resize", onResize);
      onResize();
    }
    (async () => {
      info = await backend.info();
      document.title = info.name;
      typo = await backend.typography();
      applyVars(root, profileVars(typo.profile, typo.font, false));
      font = await loadCodeFont(typo.font);
      applyVars(root, profileVars(typo.profile, typo.font, font.faceLoaded));
      recent = await backend.recentRepos();
      inlays = await backend.inlays().catch(() => inlays);
      viewSet = await backend.view().catch(() => viewSet);
      code.setView(viewSet);
      chatSet = await backend.chatPanel().catch(() => chatSet);
      if (info.initialRepo) await openRepo(info.initialRepo);
      else {
        const cur = await backend.currentRepo();
        if (cur) await openRepo(cur.path);
      }
      document.body.dataset.ready = "1";
    })();
    if (backend.kind === "harness") (window as any).__cr = probe();
    return () => {
      off();
      offLang();
      offChanged();
      offModules();
      offChat();
      offMoved();
      offGit();
      window.removeEventListener("focus", onFocus);
      document.removeEventListener("visibilitychange", onVis);
      window.removeEventListener("focus", onActive);
      window.removeEventListener("blur", onInactive);
      window.removeEventListener("resize", onResize);
    };
  });
</script>

<svelte:window onkeydowncapture={onkey} />

<div class={["app", { "no-sidebar": !sidebar || !repo, "with-titlebar": backend.titleBar, "with-chat": chatOpen }]} bind:this={root}
  style:--chat-width={`${chatSet.width}px`}>
  <!-- the title band (real window only) -->
  {#if backend.titleBar}
    <div class="titlebar-row">
      <TitleBar repo={repo?.name ?? ""} path={file?.path ?? ""} {fullscreen} active={windowActive}
        onzoom={() => backend.toggleMaximise()} ondrag={() => backend.dragWindow()} />
    </div>
  {/if}

  <!-- the side panel: the tree, or the inbox over it -->
  {#if repo}
    <aside class="side" aria-hidden={!sidebar}>
      <header>
        {#if changes.open}
          <span class="tabs" role="tablist" title={repo.path}>
            <button class="tab" role="tab" aria-selected="false" title="파일 트리 (⌘1)" onclick={showTree}>파일</button>
            <button class="tab on" role="tab" aria-selected="true" title={changes.range ? "커밋이 바꾼 것 (⌘0)" : "변경함 (⌘0)"} onclick={() => inboxRef?.focus()} data-testid="change-tab">{changes.range ? "커밋" : "변경"}{changes.counts.unread ? ` ${changes.counts.unread}` : ""}</button>
          </span>
        {:else}
          <span class="repo" title={repo.path}>{repo.name}</span>
        {/if}
        <button class="icon" title="폴더 열기 (⌘O)" onclick={pickRepo}>열기</button>
      </header>
      <div class={["tree-wrap", { "with-inbox": changes.open }]}>
        {#if changes.open}
          <!-- over the tree, which keeps its open folders and its place -->
          <div class="over-tree">
            <ChangeInbox bind:this={inboxRef} {changes} trusted={trustInfo?.trusted === true}
              ontrust={() => setTrust(true).then(() => inboxRef?.focus())}
              onopen={openChange} onpage={(d) => paneRef?.page(d)} />
          </div>
        {/if}
        {#if listing}
          {#if listing.files.length === 0}
            <p class="note">파일이 없습니다.</p>
          {:else}
            <FileTree bind:this={tree} files={listing.files} current={file?.path ?? null} onopen={(p) => openFile(p)}
              oncontext={(path, dir, x, y) => (treeMenu = { x, y, path, dir })} />
          {/if}
        {:else if listError}
          <p class="note error">목록을 얻지 못했습니다: {listError}</p>
        {:else}
          <p class="note"><span class="spin"></span> 목록을 얻는 중…</p>
        {/if}
      </div>
    </aside>
  {/if}

  <!-- the code, what covers it, and what opens under it -->
  <main class="main">
    <div class={["code", { hidden: !file || file.kind !== "text", "with-panel": !!panel || searchOpen || !!relations.pic, covered: !!pane }]}
      style={relations.ownHeight ? `bottom: ${relations.ownHeight}px` : ""}>
      {#if showTrustBand && trustInfo}
        <TrustBand info={trustInfo} ontrust={() => setTrust(true)} ondismiss={() => (trustDismissed = true)} />
      {/if}
      {#if file?.invalidUtf8}
        <div class="banner warn">UTF-8이 아닌 바이트 {file.invalidBytes}개를 대체 문자(�)로 바꿔 보여 줍니다.</div>
      {/if}
      <div class="editor">
        <CodeView bind:this={code} onlanguage={(n) => (langName = n)}
          onviewport={onViewport} onuses={(at) => showList("references", at)}
          {linkAsk} onlink={(to) => jumpTo(to)}
          onnavclick={(at) => goDefinition(at, true)}
          onselect={(s) => (selected = s)}
          oncontext={(at, x, y) => (menu = { x, y, at })} />
      </div>
    </div>
    {#if pane}
      <div class={["change-pane", { "with-panel": !!panel || searchOpen || !!relations.pic }]} style={relations.ownHeight ? `bottom: ${relations.ownHeight}px` : ""}>
        <ChangePane bind:this={paneRef} entry={pane.entry} shown={pane.t === "row" ? pane.shown : null} lineHeight={typo?.profile.lineHeight ?? 23}
          since={changes.since} fromBase={changes.fromBase} commits={!!changes.range} onturn={() => changes.turn()}
          onmark={() => changes.markCurrent()} onopen={openChange} onclose={hidePane} />
      </div>
    {/if}
    {#if relations.pic}
      <div class={["bottom", { max: relations.max }]} style={relations.ownHeight ? `height: ${relations.ownHeight}px` : ""}>
        {#if relations.pic.view}
          <RelationPanel bind:this={relations.panel} view={relations.pic.view} answers={relations.answers} version={relations.version} stale={relations.pic.stale} rootNote={relations.pic.rootNote}
            footprints={relations.foot} maximised={relations.max} onkind={(k) => relations.turnTo(k)} ongroup={() => relations.group()}
            kinds={{ calls: !!fileLang, types: !!fileLang, modules: !!fileLang }} onselect={(v) => relations.select(v)} onfocusnode={(v) => relations.choose(v)}
            onrecentre={(v) => relations.recentre(v)} onedge={(v) => relations.edge(v)} ontoggle={(v) => relations.toggle(v)} onmore={(v) => relations.more(v)}
            onhome={() => relations.home()} onclose={() => relations.close()} onmaximise={() => relations.toggleMax()}
            onresize={(dy) => relations.resize(dy, (document.querySelector(".main") as HTMLElement).clientHeight)} />
        {:else}
          <div class="rel-pending" data-testid="relation-pending">
            <b>{relations.pic.kind === "calls" ? "호출 관계" : relations.pic.kind === "types" ? "타입 관계" : "모듈 관계"}</b>
            <span class="dim">{relations.pic.pending?.note}</span>
            {#if relations.pic.pending?.note.startsWith("색인")}<span class="spin"></span>{/if}
            <span class="grow"></span>
            <button class="icon" onclick={() => relations.close()}>닫기</button>
          </div>
        {/if}
      </div>
    {:else if panel}
      <div class="bottom">
        <LocationList bind:this={list} title={panel.title} what={panel.what} subject={panel.subject} answer={panel.answer} stale={panel.stale}
          showLimit={panel.kind !== "definition"} onopen={async (l) => { await jumpTo(l, false); list?.focus(); }} onclose={closePanel} />
      </div>
    {:else if searchOpen && repo}
      <div class="bottom">
        <SearchPanel bind:this={searchRef} {backend} initial={searchInit} onopen={openFound} onclose={closeSearch} />
      </div>
    {/if}

    <FileNote appName={info.name} repo={!!repo} {repoError} {recent} {file} {fileError} {loadingPath} onpickrepo={pickRepo} onopenrepo={openRepo} />
  </main>

  <!-- the conversation -->
  {#if chatOpen}
    <aside class="talk">
      <ChatPanel bind:this={chatRef} {backend} {chat} context={chatContext} noticed={chatSet.noticed}
        onnoticed={() => keepChat({ noticed: true })} onclose={() => toggleChat(false)}
        onresize={(dx, done) => keepChat({ width: Math.round(Math.min(Math.max(280, chatSet.width + dx), Math.max(280, root.clientWidth * 0.6))) }, done)} />
    </aside>
  {/if}

  <StatusBar {canBack} {canForward} onback={goBack} onforward={goForward}
    {file} {crumbs} onjump={(to) => jumpTo(to)} {langName}
    view={viewSet} onview={toggleView} {inlays} oninlay={toggleInlay} {authorNote}
    repo={!!repo} lang={fileLang} server={curLang} trust={trustInfo} onlang={() => (langDetail = !langDetail)}
    {listing} listingLoading={listing_loading} {font} fontFile={typo?.font.file ?? ""} />

  <!-- notices -->
  {#if font?.fallback && !fontNoticeHidden}
    <div class="toast warn" role="alert">
      기준 글꼴 「{typo?.font.wanted}」을 찾지 못해 {font.label}로 대신 보여 줍니다. 글자 수치가 PyCharm과 다릅니다.
      <button class="icon" onclick={() => (fontNoticeHidden = true)}>닫기</button>
    </div>
  {/if}
  {#if info.settingsError}
    <div class="toast warn bottom2" role="alert">설정 파일 문제로 기본값을 씁니다: {info.settingsError}</div>
  {/if}

  {#if langDetail && repo}
    <LangDetail lang={fileLang} server={curLang} trusted={!!trustInfo?.trusted} ontrust={setTrust} onclose={() => (langDetail = false)} />
  {/if}
  {#if notice}
    <div class="toast notice" role="status" data-testid="notice">{notice}</div>
  {/if}

  <!-- over everything: pickers and menus -->
  {#if picker && repo}
    <SymbolPicker bind:this={pickerRef} mode={picker} outline={outlineAnswer} line={outlineLine} search={(q) => backend.symbols(q)}
      onpick={pickSymbol} onclose={() => { picker = null; code.focus(); }} />
  {/if}
  {#if menu}
    <ContextMenu x={menu.x} y={menu.y} items={menuItems(menu.at)} onclose={() => (menu = null)} />
  {/if}
  {#if treeMenu}
    <ContextMenu x={treeMenu.x} y={treeMenu.y} onclose={() => (treeMenu = null)} items={treeItems(treeMenu)} />
  {/if}

  {#if quick}
    <QuickOpen items={prepared} onpick={pickFromQuick} onclose={() => { quick = false; code.focus(); }} />
  {/if}
</div>

<style>
  /* ---- the grid ---- */
  .app {
    display: grid;
    grid-template-columns: 260px 1fr;
    grid-template-rows: 1fr 24px;
    height: 100%;
  }
  .app.no-sidebar {
    grid-template-columns: 0 1fr;
  }
  /* StatusBar.svelte draws it; where it stands is said here. */
  .app > :global(.status) {
    grid-row: 2;
    grid-column: 1 / 3;
  }
  /* The conversation is a third column only while it is open. */
  .app.with-chat {
    grid-template-columns: 260px minmax(0, 1fr) min(var(--chat-width), 60vw);
  }
  .app.with-chat.no-sidebar {
    grid-template-columns: 0 minmax(0, 1fr) min(var(--chat-width), 60vw);
  }
  .with-chat .titlebar-row,
  .with-chat > :global(.status) {
    grid-column: 1 / 4;
  }
  .talk {
    grid-row: 1;
    grid-column: 3;
    min-width: 0;
    min-height: 0;
  }
  .with-titlebar .talk {
    grid-row: 2;
  }
  /* The real window: the app's title band on top, everything else below it. */
  .app.with-titlebar {
    grid-template-rows: 32px 1fr 24px;
  }
  .titlebar-row {
    grid-row: 1;
    grid-column: 1 / 3;
    min-width: 0;
  }
  .with-titlebar .side,
  .with-titlebar .main {
    grid-row: 2;
  }
  .with-titlebar > :global(.status) {
    grid-row: 3;
  }
  .with-titlebar .toast.notice {
    top: 48px;
  }
  /* ---- the side panel ---- */
  .side {
    grid-row: 1;
    grid-column: 1;
    display: flex;
    flex-direction: column;
    background: var(--panel);
    border-right: 1px solid var(--panel-border);
    overflow: hidden;
    min-width: 0;
  }
  .no-sidebar .side {
    visibility: hidden;
  }
  .side header {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 8px 6px 12px;
    border-bottom: 1px solid var(--panel-border);
  }
  .repo {
    flex: 1;
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tabs {
    display: flex;
    flex: 1;
    gap: 2px;
    margin-left: -6px;
  }
  .tab {
    padding: 0 6px;
    line-height: 18px;
    color: var(--muted);
    background: none;
    border-color: transparent;
  }
  .tab.on {
    color: var(--fg);
    font-weight: 600;
    background: var(--row-active);
  }
  .tree-wrap {
    flex: 1;
    min-height: 0;
  }
  .with-inbox {
    position: relative;
    visibility: hidden;
  }
  .over-tree {
    position: absolute;
    inset: 0;
    visibility: visible;
  }
  .no-sidebar .over-tree {
    visibility: hidden;
  }
  /* ---- the code, what covers it, and what opens under it ---- */
  .main {
    grid-row: 1;
    grid-column: 2;
    position: relative;
    min-width: 0;
    min-height: 0;
  }
  .code {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
  }
  .code.hidden {
    visibility: hidden;
  }
  /* the minimap has a layer of its own, which would show over the change pane */
  .code.covered {
    isolation: isolate;
  }
  .code.with-panel {
    bottom: 36%;
  }
  .change-pane {
    position: absolute;
    inset: 0;
    z-index: 1;
  }
  .change-pane.with-panel {
    bottom: 36%;
  }
  .bottom {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    height: 36%;
    z-index: 2;
  }
  .bottom.max {
    top: 0;
    height: auto;
  }
  .rel-pending {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 100%;
    padding: 6px 12px;
    background: var(--panel);
    border-top: 1px solid #44475a;
    align-content: flex-start;
    flex-wrap: wrap;
  }
  /* ---- notices and shared words ---- */
  .toast.notice {
    bottom: auto;
    top: 16px;
    right: 50%;
    transform: translateX(50%);
    background: #2b2d3a;
    border-color: #44475a;
  }
  .editor {
    flex: 1;
    min-height: 0;
  }
  .banner {
    padding: 4px 12px;
    font-size: 12px;
  }
  .warn {
    color: var(--warn);
  }
  .banner.warn {
    background: #3b3226;
  }
  .error {
    color: var(--error);
  }
  .dim {
    color: var(--dim);
  }
  .note {
    padding: 12px;
    color: var(--muted);
  }
  .grow {
    flex: 1;
  }
  .icon {
    padding: 0 6px;
    font-size: 12px;
    line-height: 18px;
    background: none;
    border-color: transparent;
  }
  .toast {
    position: fixed;
    right: 16px;
    bottom: 36px;
    max-width: 460px;
    padding: 10px 12px;
    background: #3b3226;
    border: 1px solid #6b5432;
    border-radius: 6px;
    font-size: 12px;
    line-height: 1.5;
    z-index: 5;
  }
  .toast.bottom2 {
    bottom: 110px;
  }
  .spin {
    display: inline-block;
    width: 10px;
    height: 10px;
    border: 2px solid var(--dim);
    border-top-color: var(--accent);
    border-radius: 50%;
    animation: spin 0.8s linear infinite;
    vertical-align: -1px;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>

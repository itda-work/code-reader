<script lang="ts">
  import { onMount, tick } from "svelte";
  import {
    pickBackend, type Answer, type AppInfo, type FileData, type LangChanged, type LangStatus, type Listing, type Location, type RepoInfo,
    type SymbolAnswer, type TrustInfo, type TypographyInfo,
  } from "./lib/bridge";
  import { applyVars, loadCodeFont, profileVars, type FontState } from "./lib/profile";
  import { History } from "./lib/history";
  import { prepare, type Prepared } from "./lib/fuzzy";
  import { isAt, langOf, stateWord, wordAtText, type Lang, type MenuItem, type Spot } from "./lib/nav";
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
  import { Changes } from "./lib/changes.svelte";
  import { placeNow, textOf } from "./lib/changeview";
  import {
    answerKey, centre, needed, ROOT, select as selectNode, showMore, toggle as toggleNode, type GraphView, type RelKind, type VNode,
  } from "./lib/graph";
  import { scrollToLine } from "./lib/cm/editor";
  import { foldable, foldEffect, foldedRanges } from "@codemirror/language";
  import { AuthorController, declRanges, declsIn, OverlayController, stillThere, symbolPath, type Shown } from "./lib/inlays";
  import type { ChatPanelState, Inlays, ModProgress, RelAnswer, RelNode, RelSide, SearchOptions, ViewSettings } from "./lib/bridge/types";
  import { hasLineOver, isProseFile, WRAP_MAX } from "./lib/prose";
  import type { LinkAnswer } from "./lib/doclinks";
  import { PeekBox } from "./lib/peek";
  import { blocksOf, docStats, toggleRaw } from "./lib/cm/docTypeset";
  import { minimapStats } from "./lib/cm/minimap";
  import { dirOf, fileNode, folderLang, folderNode, isFolder, toRel } from "./lib/modgraph";

  const backend = pickBackend();
  const history = new History();

  let info = $state<AppInfo>({ name: "", initialRepo: "", settingsError: "" });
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

  // language servers
  let trustInfo = $state<TrustInfo | null>(null);
  let trustDismissed = $state(false);
  let langs = $state<Record<string, LangStatus>>({});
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
  let picker = $state<"outline" | "symbols" | null>(null);
  let pickerRef = $state<SymbolPicker>();
  let outlineAnswer = $state<SymbolAnswer | null>(null);
  let outlineLine = $state(1);
  let menu = $state<{ x: number; y: number; at: Spot } | null>(null);
  let treeMenu = $state<{ x: number; y: number; path: string; dir: boolean } | null>(null);
  let notice = $state("");
  let noticeTimer: ReturnType<typeof setTimeout> | undefined;
  let langDetail = $state(false);

  // line-end hints, semantic marks, and the symbol path after the file path
  let inlays = $state<Inlays>({ useCounts: true, inferredTypes: true, lastAuthor: true });
  let fileOutline = $state<SymbolAnswer | null>(null);
  let outlineHash = ""; // the content fileOutline is for
  // reading aids: wrapping prose files, the minimap, doc comments as prose
  let viewSet = $state<ViewSettings>({ wrap: true, minimap: true, docTypeset: true });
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

  // relation pictures (⌃⌥H calls, ⌃H types)
  interface RelStart {
    view: GraphView;
    loc: Location | null; // the code place where the picture was opened (none: no file was open)
  }
  interface Rel {
    kind: RelKind;
    lang: Lang;
    /** null while the server indexes (or the first answer is on its way) */
    view: GraphView | null;
    pending?: { path: string; at: Spot; note: string; node?: RelNode; group?: boolean };
    start: RelStart | null;
    stale: boolean;
    rootNote: string;
  }
  let rel = $state<Rel | null>(null);
  let relStart: RelStart | null = null; // kept after closing, for back/forward
  const relAnswers = new Map<string, RelAnswer>();
  let relVersion = $state(0);
  let relFoot = $state(new Set<string>());
  let relHeight = $state(0); // px; 0 = the list's height
  let relMax = $state(false);
  let relPanel = $state<RelationPanel>();
  let relGen = 0; // answers asked before a new picture or a disk change are dropped
  const relSite = new Map<string, number>(); // which call site an edge goes to next

  // text search (⇧⌘F)
  let searchOpen = $state(false);
  let searchInit = $state<SearchOptions>({ query: "", caseSensitive: false, word: false, regexp: false });
  let searchRef = $state<SearchPanel>();

  // the conversation (⌃⌥C)
  const chat = new Conversation(backend, (p) => {
    // a place an answer names, checked just now: its lines get the jump's mark
    jumpTo({ path: p.rel, start: { line: p.from, col: 0 }, end: { line: p.to, col: Number.MAX_SAFE_INTEGER } });
  });
  let chatSet = $state<ChatPanelState>({ open: false, width: 400, noticed: false });
  let chatRef = $state<ChatPanel>();
  let shownLines = $state<{ first: number; last: number } | null>(null);
  let selected = $state<ChatContext["selection"]>(null);

  // the change inbox (⌘0): it takes the tree's place, its pane the code's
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

  const fileLang = $derived<Lang>(file?.kind === "text" ? langOf(file.path) : "");
  const curLang = $derived(fileLang ? langs[fileLang] : undefined);
  const crumbs = $derived(fileOutline?.state === "final" ? symbolPath(fileOutline.symbols, readLine) : []);

  const settledState = (s?: LangStatus) => s?.state === "ready" || s?.state === "unknown";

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

  // the peek (⌥Space definition, ⇧⌥Space uses): one at a time, under the caret's line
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

  async function toggleView(k: keyof ViewSettings) {
    viewSet = { ...viewSet, [k]: !viewSet[k] };
    code?.setView(viewSet);
    try {
      viewSet = await backend.setView(viewSet);
    } catch (e) {
      say(`설정을 저장하지 못했습니다: ${(e as Error).message ?? e}`);
    }
  }

  function openSearch() {
    if (!repo) return;
    const v = code?.editor();
    const sel = v ? v.state.sliceDoc(v.state.selection.main.from, v.state.selection.main.to) : "";
    if (sel && !sel.includes("\n")) searchInit = { ...searchInit, query: sel };
    panel = null;
    rel = null;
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
  const showTrustBand = $derived(!!repo && !!trustInfo && !trustInfo.trusted && !trustDismissed && !!fileLang);

  function say(msg: string) {
    notice = msg;
    clearTimeout(noticeTimer);
    noticeTimer = setTimeout(() => (notice = ""), 6000);
  }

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
    if (rel && rel.lang === st.lang && settled) {
      if (!rel.view && rel.pending) {
        const p = rel.pending;
        if (rel.kind === "modules" && p.node) startModules(p.node, rel.lang, !!p.group, rel.start?.loc ?? null);
        else startRelation(rel.kind, p.path, p.at, rel.start?.loc ?? { path: p.path, start: p.at, end: p.at });
      } else if ([...relAnswers.values()].some((a) => a.state === "counting") || rel.stale) relRefresh();
    }
    if (picker === "symbols" && settled) pickerRef?.refresh();
    if (picker === "outline" && settled && outlineAnswer?.state !== "final" && file) loadOutline();
  }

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
    const place = { path: loc.path, line: top, target: loc.start.line, col: loc.start.col, graph: rel?.view ?? undefined };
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
    if (rel?.view && langsNow.has(rel.lang)) relRefresh();
    if (picker === "outline" && file && paths.has(file.path)) loadOutline();
    peek?.changed(paths);
    if (fileLang && langsNow.has(fileLang)) {
      code?.refreshLinks();
      overlays.forget(true);
      if (file && paths.has(file.path)) loadFileOutline();
      else refreshOverlays();
    }
  }

  async function showList(kind: "references" | "implementation", at?: Spot) {
    const h = here(at);
    if (!h) return;
    searchOpen = false;
    rel = null;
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


  // ---- relation pictures ----

  const relAsk = (kind: RelKind) => (kind === "calls" ? backend.calls : backend.types);
  const relNodeAsk = (kind: RelKind, side: RelSide, n: RelNode): Promise<RelAnswer> =>
    kind === "modules"
      ? backend.modules(rel?.lang ?? "", n.location.path!, side).then((a) => toRel(a, side, n))
      : relAsk(kind)(n.location.path!, n.location.start.line, n.location.start.col, n.name, side);

  /** The file tree's right-click menu (the values are copied: the menu closes before its action runs). */
  function treeItems(m: { path: string; dir: boolean }): MenuItem[] {
    const { path, dir } = m;
    const ok = !!(dir ? folderLang(listing?.files ?? [], path, langOf) : langOf(path));
    return [{ label: dir ? "모듈 관계 (폴더로 묶어)" : "모듈 관계", keys: dir ? "" : "⌃⌥M", action: () => openModules(path, dir), disabled: !ok }];
  }

  /** Open the module picture of a file (the open one by default) or a folder (grouped by folder). */
  async function openModules(path?: string, dir = false) {
    const p = path ?? (file?.kind === "text" ? file.path : "");
    if (!p) return say("모듈 그림은 파일에서 엽니다. 파일을 열거나 트리에서 오른쪽 클릭으로 고르세요.");
    const lang = (dir ? folderLang(listing?.files ?? [], p, langOf) : langOf(p)) as Lang;
    if (!lang) return say(dir ? "이 폴더에는 Rust나 Python 파일이 없습니다." : "이 파일에는 언어 서버가 없어 모듈 그림을 그리지 않습니다.");
    panel = null;
    searchOpen = false;
    const caret = file?.kind === "text" ? (code.caret() ?? { line: code.currentLine(), col: 0 }) : null;
    const startLoc: Location | null = caret && file ? { path: file.path, start: caret, end: caret } : null;
    await startModules(dir ? folderNode(p) : fileNode(p), lang, dir, startLoc);
  }

  async function startModules(node: RelNode, lang: Lang, group: boolean, startLoc: Location | null) {
    const my = ++relGen;
    const path = node.location.path!;
    rel = { kind: "modules", lang, view: null, pending: { path, at: { line: 1, col: 0 }, note: "묻는 중…", node, group }, start: startLoc ? { view: centre("modules", node, { group, lang }), loc: startLoc } : null, stale: false, rootNote: "" };
    relProf("ask");
    const [ain, aout] = await Promise.all((["in", "out"] as RelSide[]).map((side) => backend.modules(lang, path, side).then((a) => toRel(a, side, node))));
    relProf("answers");
    if (my !== relGen || !rel) return;
    if (ain.state === "counting" || aout.state === "counting") {
      rel.pending = { path, at: { line: 1, col: 0 }, note: "색인 중 — 언어 서버가 준비되면 그립니다", node, group };
      return;
    }
    if (aout.state === "unavailable") {
      rel = null;
      return explainUnavailable({ ...aout, items: [] } as unknown as Answer);
    }
    if (aout.gone) {
      rel = null;
      return say(`${isFolder(node) ? "폴더" : "파일"}이 없습니다: ${path}`);
    }
    relAnswers.clear();
    relSite.clear();
    relAnswers.set(answerKey("in", node), ain);
    relAnswers.set(answerKey("out", node), aout);
    const view = centre("modules", node, { group, lang });
    relStart = { view, loc: startLoc };
    rel = { kind: "modules", lang, view, start: relStart, stale: false, rootNote: "" };
    relFoot = new Set();
    relVersion++;
    history.setGraph(view, startLoc?.start);
    tick().then(() => relPanel?.focus());
  }

  /** A step that leaves the code where it is (a folder node, folders grouped or not): back/forward keeps the picture. */
  function relStepHere(next: GraphView) {
    if (!rel?.view) return;
    const before = rel.view;
    rel.view = next;
    relVersion++;
    relFill();
    if (file?.kind === "text") {
      const line = code.currentLine();
      const caret = code.caret() ?? { line, col: 0 };
      history.jump({ path: file.path, line, target: caret.line, col: caret.col, graph: next }, line, before);
      syncNav();
    }
    relPanel?.focus();
  }

  /** A folder node: the code stays, the folder is opened in the tree. */
  function showFolder(dir: string) {
    if (dir === ".") return;
    sidebar = true;
    tick().then(() => tree?.reveal(dir, false, true));
  }

  /** Folders grouped or not: the middle becomes the folder of the file, or a file of the folder. */
  function relGroup() {
    const v = rel?.view;
    if (!v || v.kind !== "modules") return;
    let node: RelNode;
    if (v.group) {
      const dir = v.root.location.path!;
      const mine = (f: string) => dirOf(f) === dir && langOf(f) === v.lang;
      const cand = file?.kind === "text" && mine(file.path) ? file.path : (listing?.files ?? []).filter(mine).sort()[0];
      if (!cand) return say("이 폴더에 바로 든 파일이 없어 파일로 펼 수 없습니다.");
      node = fileNode(cand);
    } else node = folderNode(dirOf(v.root.location.path!));
    relStepHere(centre("modules", node, { group: !v.group, lang: v.lang ?? rel!.lang }));
  }

  /** The head of the picture switches relation: calls and types from the caret, modules from the file. */
  function relKind(k: RelKind) {
    if (k === "modules") openModules();
    else openRelation(k);
  }

  /** How far the module index is: the counts on the picture, and the picture once every file was seen. */
  function onModules(p: ModProgress) {
    if (rel?.view?.kind !== "modules" || rel.lang !== p.lang) return;
    const collecting = [...relAnswers.values()].some((a) => a.state === "collecting");
    if (p.dropped || (p.done && collecting)) return void relRefresh();
    if (!collecting) return;
    for (const [k, a] of relAnswers) if (a.state === "collecting") relAnswers.set(k, { ...a, seen: p.seen, total: p.total });
    relVersion++;
  }

  /** Open a picture from a place in the code (the caret by default). */
  async function openRelation(kind: RelKind, at?: Spot) {
    const h = here(at);
    if (!h) return;
    panel = null;
    searchOpen = false;
    const startLoc: Location = { path: h.path, start: h.at, end: h.at };
    await startRelation(kind, h.path, h.at, startLoc);
  }

  /** Marks for the size test's breakdown of the first picture (window.__relProf = []). */
  const relProf = (name: string) => {
    const a = (globalThis as any).__relProf;
    if (Array.isArray(a)) a.push([name, performance.now()]);
  };

  async function startRelation(kind: RelKind, path: string, at: Spot, startLoc: Location) {
    const my = ++relGen;
    const lang = langOf(path);
    rel = { kind, lang, view: null, pending: { path, at, note: "묻는 중…" }, start: null, stale: false, rootNote: "" };
    relProf("ask");
    const [ain, aout] = await Promise.all([relAsk(kind)(path, at.line, at.col, "", "in"), relAsk(kind)(path, at.line, at.col, "", "out")]);
    relProf("answers");
    if (my !== relGen || !rel) return;
    if (ain.state === "counting" || aout.state === "counting") {
      // nothing is drawn before the server is ready; asked again then
      rel.pending = { path, at, note: "색인 중 — 언어 서버가 준비되면 그립니다" };
      return;
    }
    const root = ain.root ?? aout.root;
    if (!root) {
      rel = null;
      if (ain.state === "unavailable") return explainUnavailable({ ...ain, items: [] } as unknown as Answer);
      say(ain.reason || aout.reason || (kind === "calls" ? "여기에는 언어 서버가 아는 함수가 없습니다." : "여기에는 언어 서버가 아는 타입이 없습니다."));
      return;
    }
    relAnswers.clear();
    relSite.clear();
    relAnswers.set(answerKey("in", root), ain);
    relAnswers.set(answerKey("out", root), aout);
    const view = centre(kind, root);
    relStart = { view, loc: startLoc };
    rel = { kind, lang, view, start: relStart, stale: false, rootNote: "" };
    relFoot = new Set();
    relVersion++;
    // the place where the picture was opened is the first step
    history.setGraph(view, startLoc.start);
    tick().then(() => relPanel?.focus());
  }

  /** Ask what the drawn picture still needs. */
  async function relFill() {
    const my = relGen;
    for (let round = 0; round < 50 && rel?.view && my === relGen; round++) {
      const want = needed(rel.view, relAnswers);
      if (!want.length) return;
      const kind = rel.view.kind;
      await Promise.all(want.map(async ([side, n]) => {
        const a = await relNodeAsk(kind, side, n).catch((e) => ({ state: "unavailable", reason: String(e), edges: [], outside: 0, asked: 0 } as unknown as RelAnswer));
        if (my !== relGen) return;
        relAnswers.set(answerKey(side, n), a);
      }));
      relVersion++;
    }
  }

  /** A step: the picture changes and the code goes to loc; back/forward keeps both. */
  async function relStep(next: GraphView, loc: Location | null) {
    if (!rel?.view) return;
    const before = rel.view;
    rel.view = next;
    relFill();
    if (loc?.path) await jumpTo(loc, false, before);
    else if (loc) say(`저장소 밖이라 열지 않습니다: ${loc.outside}`);
    relPanel?.focus();
  }

  function relSelect(v: VNode) {
    if (!rel?.view || !v.node) return;
    if (v.key) relFoot = new Set([...relFoot, v.key]);
    const next = selectNode(rel.view, v.path);
    if (isFolder(v.node)) {
      showFolder(v.node.location.path!);
      return relStepHere(next);
    }
    if (!v.node.location.path) {
      rel.view = next;
      say(`저장소 밖이라 열지 않습니다: ${v.node.location.outside}`);
      return;
    }
    relStep(next, v.node.location);
  }

  function relRecentre(v: VNode) {
    if (!rel?.view || !v.node?.location.path) return;
    if (v.key) relFoot = new Set([...relFoot, v.key]);
    const g = rel.view;
    const next = centre(g.kind, v.node, g.kind === "modules" ? { group: !!g.group, lang: g.lang ?? rel.lang } : undefined);
    if (isFolder(v.node)) {
      showFolder(v.node.location.path);
      return relStepHere(next);
    }
    relStep(next, v.node.location);
  }

  /** An edge of the call picture: the calling line; several call sites take turns. */
  function relEdge(v: VNode) {
    if (!rel?.view || !v.sites?.length) return;
    const i = relSite.get(v.path) ?? 0;
    relSite.set(v.path, i + 1);
    const site = v.sites[i % v.sites.length];
    relStep(selectNode(rel.view, v.path), site);
    const what = v.type === "elsewhere" ? "함수 밖 자리" : rel.view.kind === "modules" ? "가져오는 자리" : "부르는 자리";
    if (v.sites.length > 1) say(`${what} ${(i % v.sites.length) + 1}/${v.sites.length}`);
  }

  function relToggle(v: VNode) {
    if (!rel?.view) return;
    rel.view = toggleNode(rel.view, v.path);
    relVersion++;
    relFill();
  }

  function relMore(v: VNode) {
    if (!rel?.view || v.parent === null) return;
    rel.view = showMore(rel.view, v.parent);
    relVersion++;
  }

  function relHome() {
    const st = rel?.start ?? relStart;
    if (!st || !rel) return;
    if (st.loc) relStep(st.view, st.loc);
    else relStepHere(st.view);
  }

  function closeRelation() {
    rel = null;
    relMax = false;
    relGen++;
    code.focus();
  }

  /** Back/forward came to a step that had a picture: show it as it was. */
  function relRestore(g: GraphView) {
    if (!rel || !rel.view) {
      rel = { kind: g.kind, lang: (g.kind === "modules" ? g.lang ?? "" : langOf(g.root.location.path ?? "")) as Lang, view: g, start: relStart, stale: false, rootNote: "" };
    } else rel.view = g;
    relVersion++;
    relFill();
  }

  /** Disk changed: ask everything again keeping what is unfolded; the old picture stays, marked stale. */
  async function relRefresh() {
    if (!rel?.view) return;
    const my = ++relGen;
    rel.stale = true;
    const kind = rel.view.kind;
    const fresh = new Map<string, RelAnswer>();
    let view = rel.view;
    const [ain, aout] = await Promise.all((["in", "out"] as RelSide[]).map((side) => relNodeAsk(kind, side, view.root)));
    if (my !== relGen || !rel?.view) return;
    if (ain.state === "counting" || aout.state === "counting") return; // asked again when the server is ready
    const root = ain.root ?? aout.root;
    if (!root) {
      rel.stale = false;
      const what = kind !== "modules" ? "심볼" : isFolder(view.root) ? "폴더" : "파일";
      rel.rootNote = ain.gone || aout.gone ? `시작한 ${what} 「${view.root.name}」이(가) 사라졌습니다` : ain.reason || `시작한 ${what}을(를) 찾지 못했습니다`;
      relVersion++;
      return;
    }
    rel.rootNote = "";
    view = { ...rel.view, root };
    fresh.set(answerKey("in", root), ain);
    fresh.set(answerKey("out", root), aout);
    for (let round = 0; round < 50; round++) {
      const want = needed(view, fresh);
      if (!want.length) break;
      await Promise.all(want.map(async ([side, n]) => fresh.set(answerKey(side, n), await relNodeAsk(kind, side, n))));
      if (my !== relGen || !rel?.view) return;
    }
    // nobody touched the picture: if all of it was in view, it stays so
    relPanel?.unattended();
    relAnswers.clear();
    for (const [k, v] of fresh) relAnswers.set(k, v);
    rel.view = { ...rel.view, root };
    rel.stale = false;
    relVersion++;
  }

  function relKeyOpen(e: KeyboardEvent): boolean {
    // ⌃⌥H calls, ⌃H types (as in PyCharm). ⌃H while typing in a field is the
    // field's own (delete the character before).
    if (!e.ctrlKey || e.metaKey || e.shiftKey) return false;
    if (quick || picker !== null || menu !== null || treeMenu !== null) return false;
    if (e.altKey && e.code === "KeyM") {
      // ⌃⌥M: the module picture of the open file
      openModules();
      return true;
    }
    if (e.code !== "KeyH") return false;
    const a = document.activeElement as HTMLElement | null;
    const typing = !!a && (a.tagName === "INPUT" || a.tagName === "TEXTAREA" || a.isContentEditable);
    if (typing && !e.altKey) return false;
    openRelation(e.altKey ? "calls" : "types");
    return true;
  }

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

  function menuItems(at: Spot): MenuItem[] {
    const ok = !!fileLang;
    return [
      { label: "정의로 가기", keys: "⌘B", action: () => goDefinition(at), disabled: !ok },
      { label: "구현으로 가기", keys: "⌥⌘B", action: () => showList("implementation", at), disabled: !ok },
      { label: "사용처 찾기", keys: "⌥F7", action: () => showList("references", at), disabled: !ok },
      { label: "정의 엿보기", keys: "⌥Space", action: () => openPeek("definition", at), disabled: !ok },
      { label: "사용처 엿보기", keys: "⇧⌥Space", action: () => openPeek("references", at), disabled: !ok },
      { label: "호출 관계 그림", keys: "⌃⌥H", action: () => openRelation("calls", at), disabled: !ok },
      { label: "타입 관계 그림", keys: "⌃H", action: () => openRelation("types", at), disabled: !ok },
      { label: "모듈 관계 그림", keys: "⌃⌥M", action: () => openModules(), disabled: !ok },
      { label: "개요", keys: "⌘F12", action: openOutline, disabled: !ok },
      { label: "심볼 찾기", keys: "⌥⌘O", action: openSymbols },
      { label: "이 코드에 대해 묻기", keys: "⌥⏎", action: () => askAbout(at) },
      { label: "변경함", keys: "⌘0", action: showInbox },
    ];
  }

  const fmtSize = (n: number) =>
    n < 1024 ? `${n} B` : n < 1 << 20 ? `${(n / 1024).toFixed(1)} KB` : `${(n / (1 << 20)).toFixed(1)} MB`;

  function syncNav() {
    canBack = history.canBack;
    canForward = history.canForward;
  }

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
      rel = null;
      relStart = null;
      relAnswers.clear();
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

  async function goBack() {
    const p = history.back(file ? code.currentLine() : undefined);
    if (p) await openFile(p.path, p.line, false);
    if (p?.target !== undefined && file?.path === p.path) code.placeCaret({ line: p.target, col: p.col ?? 0 });
    if (p?.graph) relRestore(p.graph);
    syncNav();
  }

  async function goForward() {
    const p = history.forward(file ? code.currentLine() : undefined);
    if (p) await openFile(p.path, p.line, false);
    if (p?.target !== undefined && file?.path === p.path) code.placeCaret({ line: p.target, col: p.col ?? 0 });
    if (p?.graph) relRestore(p.graph);
    syncNav();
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
    if (relKeyOpen(e)) {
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
    if (e.key === "Escape" && !e.metaKey && !e.altKey && !e.shiftKey && rel && !overlay) {
      closeRelation();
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

  onMount(() => {
    const off = backend.onFileChanged(onDiskChange);
    const offLang = backend.onLangStatus(onLangStatus);
    const offChanged = backend.onLangChanged(onLangChanged);
    const offGit = backend.onGitChanged(askAuthors);
    const offModules = backend.onModules(onModules);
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
    // Read-only probe for the end-to-end and typography tests.
    if (backend.kind === "harness") {
      (window as any).__cr = {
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
        geometry: () => {
          const v = code.editor();
          if (!v) return null;
          const line = v.contentDOM.querySelector(".cm-line") as HTMLElement;
          const r = line.getBoundingClientRect();
          const pad = parseFloat(getComputedStyle(line).paddingLeft);
          // Each line's CSS y on the page; code: false for a line drawn as a typeset doc block
          const bo = blocksOf(v.state);
          const shut = bo ? bo.blocks.filter((b) => !bo.raw(b)).map((b) => ({ first: b.firstLine, last: b.lastLine })) : [];
          const rows = [];
          for (let n = 1; n <= v.state.doc.lines; n++) {
            const inBlock = shut.some((b) => n >= b.first && n <= b.last);
            rows.push({ code: !inBlock, top: inBlock ? null : v.lineBlockAt(v.state.doc.line(n).from).top + v.documentTop });
          }
          const first = rows.find((x) => x.code);
          return { x0: r.left + pad, top: first?.top ?? r.top, lineHeight: v.defaultLineHeight, charWidth: v.defaultCharacterWidth, lines: v.state.doc.lines, rows };
        },
        /**
         * Every line number shown on screen against the line it numbers: the
         * difference of their tops in CSS px (drawn lines of the code only; a
         * typeset block's number is checked against the block's top). `below`
         * says the line is under the open peek.
         */
        gutterAlign: () => {
          const v = code.editor();
          if (!v) return null;
          const sc = v.scrollDOM.getBoundingClientRect();
          const peekBox = v.contentDOM.querySelector<HTMLElement>(".cm-peek");
          const peekBottom = peekBox ? peekBox.getBoundingClientRect().bottom : null;
          const rows: { n: number; num: number; line: number; d: number; below: boolean; block: boolean }[] = [];
          for (const g of v.dom.querySelectorAll<HTMLElement>(".cm-lineNumbers .cm-gutterElement")) {
            if (g.style.visibility === "hidden" || g.closest(".cm-editor") !== v.dom) continue; // not the peek's own numbers
            const n = Number((g.textContent ?? "").replace(/\D/g, ""));
            if (!n || n > v.state.doc.lines) continue;
            const gr = g.getBoundingClientRect();
            if (gr.bottom <= sc.top || gr.top >= sc.bottom) continue;
            const from = v.state.doc.line(n).from;
            let el: HTMLElement | null = null;
            const block = v.contentDOM.querySelector<HTMLElement>(`:scope > .cm-doc-block[data-line="${n}"]`);
            if (block) el = block;
            else {
              const at = v.domAtPos(from);
              const node = at.node.nodeType === 1 ? (at.node as HTMLElement) : at.node.parentElement;
              const line = node?.closest<HTMLElement>(".cm-line") ?? null;
              if (line && line.parentElement === v.contentDOM) el = line;
            }
            if (!el) continue;
            const top = el.getBoundingClientRect().top;
            rows.push({ n, num: gr.top, line: top, d: gr.top - top, below: peekBottom !== null && top >= peekBottom - 1, block: !!block });
          }
          const worst = rows.reduce((m, r) => Math.max(m, Math.abs(r.d)), 0);
          return { rows: rows.length, below: rows.filter((r) => r.below).length, worst, bad: rows.filter((r) => Math.abs(r.d) > 1).map((r) => [r.n, Math.round(r.d * 10) / 10]) };
        },
        scrollTo: (n: number) => {
          const v = code.editor();
          if (v) scrollToLine(v, n);
        },
        /** Fold the block that starts on 1-based line n (as the fold gutter does). */
        fold: (n: number) => {
          const v = code.editor();
          if (!v) return false;
          const l = v.state.doc.line(n);
          const r = foldable(v.state, l.from, l.to);
          if (r) v.dispatch({ effects: foldEffect.of(r) });
          return !!r;
        },
        /** The lines where folded blocks start. */
        folded: () => {
          const v = code.editor();
          const out: number[] = [];
          v && foldedRanges(v.state).between(0, v.state.doc.length, (from) => { out.push(v.state.doc.lineAt(from).number); });
          return out;
        },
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
        lineText: (n: number) => code.editor()?.state.doc.line(n).text ?? null,
        minimap: () => ({ ...minimapStats, box: (() => { const b = document.querySelector<HTMLElement>(".cm-minimap-box"); return b ? { first: Number(b.dataset.first), last: Number(b.dataset.last), top: parseFloat(b.style.top), height: parseFloat(b.style.height) } : null; })(), scrollTop: code.editor()?.scrollDOM.scrollTop ?? 0 }),
        docStats: () => ({ ...docStats }),
        /** Doc comment blocks: first line, last line, and whether each is shown raw. */
        docBlocks: () => {
          const v = code.editor();
          const b = v ? blocksOf(v.state) : null;
          return b ? b.blocks.map((x) => ({ first: x.firstLine, last: x.lastLine, raw: b.raw(x) })) : [];
        },
        /** Open or close by hand the block whose first line is n (as its mark next to the number does). */
        toggleDoc: (n: number) => {
          const v = code.editor();
          const b = v ? blocksOf(v.state)?.blocks.find((x) => x.firstLine === n) : null;
          if (v && b) v.dispatch({ effects: toggleRaw.of(b.from) });
          return !!b;
        },
        /** Select from the n-th occurrence of a to the end of the m-th occurrence of b. */
        selectRange: (a: string, b: string) => {
          const v = code.editor();
          if (!v) return null;
          const doc = v.state.doc.toString();
          const from = doc.indexOf(a), to = doc.indexOf(b, from) + b.length;
          if (from < 0 || to < from) return null;
          v.dispatch({ selection: { anchor: from, head: to } });
          return v.state.sliceDoc(from, to).length;
        },
        /** Ask the core directly (tests: what the language server answers at a place). */
        ask: (kind: "definition" | "references", path: string, line: number, col: number) =>
          (kind === "definition" ? backend.definition : backend.references)(path, line, col),
        relation: () => (rel ? {
          kind: rel.kind, pending: rel.pending?.note ?? null, stale: rel.stale, rootNote: rel.rootNote, maximised: relMax, height: relHeight,
          view: rel.view ? { root: rel.view.root.name, rootPath: rel.view.root.location.path ?? null, selected: rel.view.selected, expanded: rel.view.expanded.length, group: !!rel.view.group } : null,
          ...(rel.view ? relPanel?.probe() ?? {} : {}),
        } : null),
        relPanel: () => relPanel,
        /** back/forward entries (tests): index and places, without the pictures */
        history: () => ({ index: (history as any).index, entries: (history as any).entries.map((e: any) => ({ path: e.path, line: e.line, target: e.target, col: e.col, graph: e.graph?.root?.name ?? null })) }),
        relSelectPath: (path: string) => { const v = relPanel?.probe().nodes.find((n: any) => n.path === path); return v; },
        /** Coordinates of a drawn element, for real clicks. */
        coordsOfSel: (sel: string, n = 0) => {
          const e = document.querySelectorAll(sel)[n] as HTMLElement | undefined;
          if (!e) return null;
          const r = e.getBoundingClientRect();
          return { x: r.left + r.width / 2, y: r.top + r.height / 2, top: r.top, bottom: r.bottom, left: r.left, right: r.right };
        },
        /** Screen top of the line holding the n-th occurrence of text. */
        lineTop: (text: string, n = 0) => {
          const v = code.editor();
          if (!v) return null;
          const doc = v.state.doc.toString();
          let at = -1;
          for (let i = 0; i <= n; i++) at = doc.indexOf(text, at + 1);
          if (at < 0) return null;
          const c = v.coordsAtPos(at);
          return c ? { top: c.top, bottom: c.bottom, left: c.left } : null;
        },
        /** Put the selection on the n-th occurrence of text in the shown file (as a click would). */
        place: (text: string, n = 0) => {
          const v = code.editor();
          if (!v) return null;
          const doc = v.state.doc.toString();
          let at = -1;
          for (let i = 0; i <= n; i++) at = doc.indexOf(text, at + 1);
          if (at < 0) return null;
          v.dispatch({ selection: { anchor: at } });
          return code.caret();
        },
        /** Coordinates of the n-th occurrence of text, for real mouse-like events. */
        coordsOf: (text: string, n = 0) => {
          const v = code.editor();
          if (!v) return null;
          const doc = v.state.doc.toString();
          let at = -1;
          for (let i = 0; i <= n; i++) at = doc.indexOf(text, at + 1);
          const c = at < 0 ? null : v.coordsAtPos(at + 1);
          return c ? { x: c.left + 1, y: (c.top + c.bottom) / 2 } : null;
        },
      };
    }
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
  {#if backend.titleBar}
    <div class="titlebar-row">
      <TitleBar repo={repo?.name ?? ""} path={file?.path ?? ""} {fullscreen} active={windowActive}
        onzoom={() => backend.toggleMaximise()} ondrag={() => backend.dragWindow()} />
    </div>
  {/if}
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

  <main class="main">
    <div class={["code", { hidden: !file || file.kind !== "text", "with-panel": !!panel || searchOpen || !!rel, covered: !!pane }]}
      style={rel && relHeight && !relMax ? `bottom: ${relHeight}px` : ""}>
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
      <div class={["change-pane", { "with-panel": !!panel || searchOpen || !!rel }]} style={rel && relHeight && !relMax ? `bottom: ${relHeight}px` : ""}>
        <ChangePane bind:this={paneRef} entry={pane.entry} shown={pane.t === "row" ? pane.shown : null} lineHeight={typo?.profile.lineHeight ?? 23}
          since={changes.since} fromBase={changes.fromBase} commits={!!changes.range} onturn={() => changes.turn()}
          onmark={() => changes.markCurrent()} onopen={openChange} onclose={hidePane} />
      </div>
    {/if}
    {#if rel}
      <div class={["bottom", { max: relMax }]} style={relHeight && !relMax ? `height: ${relHeight}px` : ""}>
        {#if rel.view}
          <RelationPanel bind:this={relPanel} view={rel.view} answers={relAnswers} version={relVersion} stale={rel.stale} rootNote={rel.rootNote}
            footprints={relFoot} maximised={relMax} onkind={relKind} ongroup={relGroup}
            kinds={{ calls: !!fileLang, types: !!fileLang, modules: !!fileLang }} onselect={relSelect} onfocusnode={(v) => { if (rel?.view) rel.view = selectNode(rel.view, v.path); }}
            onrecentre={relRecentre} onedge={relEdge} ontoggle={relToggle} onmore={relMore} onhome={relHome} onclose={closeRelation}
            onmaximise={() => { relMax = !relMax; tick().then(() => relPanel?.fit()); }}
            onresize={(dy) => {
              const h = (document.querySelector(".main") as HTMLElement).clientHeight;
              relHeight = Math.min(h - 60, Math.max(120, (relHeight || h * 0.36) + dy));
            }} />
        {:else}
          <div class="rel-pending" data-testid="relation-pending">
            <b>{rel.kind === "calls" ? "호출 관계" : rel.kind === "types" ? "타입 관계" : "모듈 관계"}</b>
            <span class="dim">{rel.pending?.note}</span>
            {#if rel.pending?.note.startsWith("색인")}<span class="spin"></span>{/if}
            <span class="grow"></span>
            <button class="icon" onclick={closeRelation}>닫기</button>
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

    {#if !repo}
      <section class="panel">
        <h1>{info.name}</h1>
        <p>읽을 폴더를 여세요. 앱은 폴더 안의 어떤 파일도 바꾸지 않습니다.</p>
        <p><button onclick={pickRepo}>폴더 열기…</button> <kbd>⌘O</kbd></p>
        {#if repoError}<p class="error">{repoError}</p>{/if}
        {#if recent.length}
          <h2>최근 연 폴더</h2>
          <ul class="recent">
            {#each recent as r}
              <li><button class="link" onclick={() => openRepo(r)} title={r}>{r.split("/").pop()}<span>{r}</span></button></li>
            {/each}
          </ul>
        {/if}
      </section>
    {:else if fileError}
      <section class="panel"><h2>열 수 없습니다</h2><p class="error">{fileError}</p></section>
    {:else if !file}
      <section class="panel">
        {#if loadingPath}
          <p><span class="spin"></span> {loadingPath}</p>
        {:else}
          <h2>파일을 고르세요</h2>
          <p class="keys">
            <span><kbd>⌘P</kbd> <kbd>⇧⌘O</kbd> 파일 빠른 열기</span>
            <span><kbd>⌥⌘O</kbd> 심볼 빠른 열기</span>
            <span><kbd>⌘1</kbd> 파일 트리 (트리에서 다시 누르면 접기)</span>
            <span><kbd>⌘0</kbd> 변경함: 바뀐 것을 선언 단위로 읽기 · <kbd>⇧⌘0</kbd> 기준이나 커밋 고르기</span>
            <span><kbd>⌘[</kbd> <kbd>⌘]</kbd> 뒤로·앞으로</span>
            <span><kbd>⌘F</kbd> 파일 안 찾기 · <kbd>⇧⌘F</kbd> 폴더 본문 검색</span>
            <span><kbd>⌘B</kbd> 또는 <kbd>⌘</kbd>클릭 정의로 · <kbd>⌥⌘B</kbd> 구현 · <kbd>⌥F7</kbd> 사용처 · <kbd>⌘F12</kbd> 개요</span>
          </p>
        {/if}
      </section>
    {:else if file.kind === "binary"}
      <section class="panel"><h2>바이너리 파일</h2><p>{file.path} · {fmtSize(file.size)}</p><p class="dim">글이 아니라 보여 주지 않습니다.</p></section>
    {:else if file.kind === "tooLarge"}
      <section class="panel"><h2>너무 큰 파일</h2><p>{file.path} · {fmtSize(file.size)}</p><p class="dim">4 MB를 넘는 파일은 보여 주지 않습니다.</p></section>
    {:else if file.kind === "missing"}
      <section class="panel"><h2>디스크에 없는 파일</h2><p>{file.path}</p><p class="dim">지워졌거나 옮겨졌습니다. 다시 생기면 자동으로 보여 줍니다.</p></section>
    {:else if file.kind === "notFile"}
      <section class="panel"><h2>보통 파일이 아닙니다</h2><p>{file.path}</p><p class="dim">폴더, 파이프, 장치 파일은 열지 않습니다.</p></section>
    {/if}
  </main>

  {#if chatOpen}
    <aside class="talk">
      <ChatPanel bind:this={chatRef} {backend} {chat} context={chatContext} noticed={chatSet.noticed}
        onnoticed={() => keepChat({ noticed: true })} onclose={() => toggleChat(false)}
        onresize={(dx, done) => keepChat({ width: Math.round(Math.min(Math.max(280, chatSet.width + dx), Math.max(280, root.clientWidth * 0.6))) }, done)} />
    </aside>
  {/if}

  <footer class="status">
    <span class="nav">
      <button class="icon" disabled={!canBack} title="뒤로 (⌘[)" onclick={goBack}>←</button>
      <button class="icon" disabled={!canForward} title="앞으로 (⌘])" onclick={goForward}>→</button>
    </span>
    {#if file}
      <span class="path" data-testid="status-path">{file.path}{#each crumbs as c}<span class="sep">{" › "}</span><button class="crumb" title="{c.name}의 선언으로"
            onclick={() => jumpTo({ ...c.location, end: c.location.start })}>{c.name}</button>{/each}</span>
      {#if file.kind === "text"}
        <span>{langName || "일반 글"}</span>
        {#if file.lineEnding === "crlf" || file.lineEnding === "mixed"}<span>{file.lineEnding.toUpperCase()}</span>{/if}
        <span class={{ warn: file.invalidUtf8 }}>{file.invalidUtf8 ? "UTF-8 아님" : "UTF-8"}</span>
      {/if}
    {/if}
    <span class="grow"></span>
    {#if file?.kind === "text"}
      <span class="switches">
        {#if isProseFile(file.path)}
          {#if hasLineOver(file.content)}
            <span class="switch off" data-testid="toggle-wrap" data-blocked="1"
              title={`한 줄이 ${WRAP_MAX.toLocaleString()}자를 넘어 접지 않습니다 (줄 번호가 어긋나지 않도록)`}>줄 접기 없음</span>
          {:else}
            <button class={["icon", "switch", { off: !viewSet.wrap }]} aria-pressed={viewSet.wrap} data-testid="toggle-wrap"
              title="긴 줄을 창 너비에서 접어 보이기 (글 파일)" onclick={() => toggleView("wrap")}>줄 접기</button>
          {/if}
        {/if}
        {#if fileLang}
          <button class={["icon", "switch", { off: !viewSet.docTypeset }]} aria-pressed={viewSet.docTypeset} data-testid="toggle-doc"
            title="문서 주석을 산문으로 조판해 보이기 (끄면 원문)" onclick={() => toggleView("docTypeset")}>주석 조판</button>
        {/if}
        <button class={["icon", "switch", { off: !viewSet.minimap }]} aria-pressed={viewSet.minimap} data-testid="toggle-minimap"
          title="코드 오른쪽의 미니맵 보이기/감추기" onclick={() => toggleView("minimap")}>미니맵</button>
      </span>
    {/if}
    {#if fileLang}
      <span class="switches">
        <button class={["icon", "switch", { off: !inlays.useCounts }]} aria-pressed={inlays.useCounts} data-testid="toggle-counts"
          title="선언 줄 끝의 사용처 수 보이기/감추기" onclick={() => toggleInlay("useCounts")}>사용처 수</button>
        <button class={["icon", "switch", { off: !inlays.inferredTypes }]} aria-pressed={inlays.inferredTypes} data-testid="toggle-types"
          title="타입을 적지 않은 변수의 추론된 타입 보이기/감추기" onclick={() => toggleInlay("inferredTypes")}>추론 타입</button>
        <button class={["icon", "switch", { off: !inlays.lastAuthor }]} aria-pressed={inlays.lastAuthor} data-testid="toggle-author"
          title="선언 줄 끝의 마지막 작성자 보이기/감추기 (신뢰한 폴더의 git 이력)" onclick={() => toggleInlay("lastAuthor")}>마지막 작성자</button>
        {#if authorNote}<span class="warn author-note" data-testid="author-note" title={authorNote}>⚠ {authorNote}</span>{/if}
      </span>
    {/if}
    {#if repo && (fileLang || trustInfo?.trusted)}
      <button class={["icon", "lang", curLang?.state, { warn: !!curLang?.message }]} data-testid="lang-status"
        title="언어 서버 상태" onclick={() => (langDetail = !langDetail)}>
        {#if !fileLang}신뢰함{:else if curLang}{curLang.server || (fileLang === "rust" ? "Rust" : "Python")}: {stateWord(curLang)}{curLang.message ? " ⚠" : ""}{:else if trustInfo && !trustInfo.trusted}언어 서버: 신뢰 안 함{:else}언어 서버: 꺼짐{/if}
        {#if curLang?.state === "indexing" || curLang?.state === "starting"}<span class="spin"></span>{/if}
      </button>
    {/if}
    {#if listing}<span class="dim">{listing.files.length.toLocaleString()} 파일 · {listing.source === "git" ? "git" : "폴더"}{listing.truncated ? " (잘림)" : ""}</span>{/if}
    {#if listing_loading && listing}<span class="spin"></span>{/if}
    {#if font}
      <span class={["font", { warn: font.fallback }]} data-testid="font-name" title={typo?.font.file ?? ""}>
        {font.fallback ? "⚠ " : ""}{font.label}
      </span>
    {/if}
  </footer>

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
    <div class="toast detail" role="dialog" aria-label="언어 서버" data-testid="lang-detail">
      {#if curLang}
        <p><b>{curLang.server || fileLang}</b> · {stateWord(curLang)}{curLang.readiness ? ` (준비 신호: ${curLang.readiness})` : ""}</p>
        {#if curLang.command}<p class="dim">{curLang.command}</p>{/if}
        {#if curLang.message}<p class="warn">{curLang.message}</p>{/if}
        {#if curLang.fix}<p>직접 돌릴 명령(앱은 돌리지 않습니다): <code class="sel">{curLang.fix}</code></p>{/if}
        {#if curLang.install}<p>설치: <code class="sel">{curLang.install}</code></p>{/if}
        {#if curLang.restarts}<p class="dim">다시 띄운 횟수 {curLang.restarts}</p>{/if}
      {/if}
      <p>
        {#if trustInfo?.trusted}
          이 폴더를 신뢰합니다. <button onclick={() => setTrust(false)} data-testid="trust-off">신뢰 거두기</button>
        {:else}
          이 폴더를 신뢰하지 않습니다. <button onclick={() => setTrust(true)}>신뢰하고 켜기</button>
        {/if}
        <button class="icon" onclick={() => (langDetail = false)}>닫기</button>
      </p>
    </div>
  {/if}
  {#if notice}
    <div class="toast notice" role="status" data-testid="notice">{notice}</div>
  {/if}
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
  .app {
    display: grid;
    grid-template-columns: 260px 1fr;
    grid-template-rows: 1fr 24px;
    height: 100%;
  }
  .app.no-sidebar {
    grid-template-columns: 0 1fr;
  }
  /* The conversation is a third column only while it is open. */
  .app.with-chat {
    grid-template-columns: 260px minmax(0, 1fr) min(var(--chat-width), 60vw);
  }
  .app.with-chat.no-sidebar {
    grid-template-columns: 0 minmax(0, 1fr) min(var(--chat-width), 60vw);
  }
  .with-chat .titlebar-row,
  .with-chat .status {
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
  .with-titlebar .status {
    grid-row: 3;
  }
  .with-titlebar .toast.notice {
    top: 48px;
  }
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
  .lang.ready {
    color: var(--muted);
  }
  .lang.warn,
  .lang.failed,
  .lang.restarting,
  .lang.missing {
    color: var(--warn);
  }
  .toast.detail {
    bottom: 36px;
    max-width: 560px;
    -webkit-user-select: text;
    user-select: text;
    background: #2b2d3a;
    border-color: #44475a;
  }
  .toast.detail p {
    margin: 4px 0;
  }
  .toast.detail code {
    font: 12px ui-monospace, Menlo, monospace;
    background: #191a21;
    padding: 1px 4px;
    border-radius: 3px;
  }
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
  .panel {
    position: absolute;
    inset: 0;
    padding: 48px 56px;
    background: var(--bg);
    color: var(--muted);
    overflow: auto;
    -webkit-user-select: text;
    user-select: text;
  }
  .panel h1 {
    color: var(--fg);
    font-size: 22px;
    font-weight: 600;
  }
  .panel h2 {
    color: var(--fg);
    font-size: 16px;
    font-weight: 600;
  }
  .keys {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .recent {
    list-style: none;
    padding: 0;
  }
  .link {
    background: none;
    border: none;
    color: var(--accent);
    padding: 3px 0;
    text-align: left;
  }
  .link span {
    color: var(--dim);
    margin-left: 10px;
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
  .status {
    grid-row: 2;
    grid-column: 1 / 3;
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 0 8px;
    font-size: 12px;
    color: var(--muted);
    background: var(--panel);
    border-top: 1px solid var(--panel-border);
    white-space: nowrap;
    overflow: hidden;
  }
  .status .path {
    color: var(--fg);
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .sep {
    color: var(--dim);
  }
  .crumb {
    padding: 0;
    font: inherit;
    color: var(--muted);
    background: none;
    border: none;
  }
  .crumb:hover {
    color: var(--fg);
    text-decoration: underline;
  }
  .switches {
    display: flex;
    gap: 2px;
  }
  .switch {
    color: var(--fg);
  }
  .author-note {
    max-width: 260px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .switch.off {
    color: var(--dim);
    text-decoration: line-through;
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
  .icon:disabled {
    color: var(--dim);
  }
  .font.warn {
    font-weight: 600;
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

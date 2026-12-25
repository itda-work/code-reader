<script lang="ts">
  import { onMount, tick, untrack } from "svelte";
  import {
    pickBackend, type Answer, type AppInfo, type FileData, type LangChanged, type LangStatus, type Listing, type Location, type RepoInfo,
    type SymbolAnswer, type TrustInfo, type TypographyInfo,
  } from "./lib/bridge";
  import { applyVars, fontStack, loadCodeFont, profileVars, type FontState } from "./lib/profile";
  import { faceMetrics, sized, stepSize, type FaceMetrics } from "./lib/codesize";
  import { History } from "./lib/history";
  import { prepare, type Prepared } from "./lib/fuzzy";
  import { shellCommand, type ShellCommand } from "./lib/keys";
  import { canOpen, isAt, isOutside, langOf, nameAt, placeOf, wordAtText, type Lang, type MenuItem, type Spot } from "./lib/nav";
  import { dotted } from "./lib/paint";
  import { placesOf, Recent } from "./lib/place";
  import { ProblemController, stepProblem, verdict } from "./lib/problems";
  import { Tabs, type Via } from "./lib/tabs.svelte";
  import FileTree from "./components/FileTree.svelte";
  import TabStrip from "./components/TabStrip.svelte";
  import CodeView from "./components/CodeView.svelte";
  import SidePane from "./components/SidePane.svelte";
  import ImageView from "./components/ImageView.svelte";
  import QuickOpen from "./components/QuickOpen.svelte";
  import LocationList from "./components/LocationList.svelte";
  import SymbolPicker from "./components/SymbolPicker.svelte";
  import TrustBand from "./components/TrustBand.svelte";
  import ContextMenu from "./components/ContextMenu.svelte";
  import TitleBar from "./components/TitleBar.svelte";
  import SearchPanel from "./components/SearchPanel.svelte";
  import ProblemList from "./components/ProblemList.svelte";
  import SettingsSheet from "./components/SettingsSheet.svelte";
  import RelationPanel from "./components/RelationPanel.svelte";
  import ChatPanel, { type Context as ChatContext } from "./components/ChatPanel.svelte";
  import { Conversation } from "./lib/chat.svelte";
  import type { Asked, Landed, Landing } from "./lib/tour.svelte";
  import type { Picked } from "./lib/cm/target";
  import ChangeInbox from "./components/ChangeInbox.svelte";
  import { Asker } from "./lib/asked.svelte";
  import { Reasons } from "./lib/reasons.svelte";
  import ChangePane from "./components/ChangePane.svelte";
  import FileNote from "./components/FileNote.svelte";
  import StatusBar from "./components/StatusBar.svelte";
  import LangDetail from "./components/LangDetail.svelte";
  import { Changes } from "./lib/changes.svelte";
  import { placeNow, textOf } from "./lib/changeview";
  import type { GraphView } from "./lib/graph";
  import { Relations } from "./lib/relations.svelte";
  import { AuthorController, declRanges, declsIn, OverlayController, stillThere, symbolPath, type Shown } from "./lib/inlays";
  import type {
    ChatPanelState, Inlays, LineRange, OutsideSource, ProblemAnswer, Question, ScreenSettings, SearchOptions, TypographyProfile, ViewSettings,
  } from "./lib/bridge/types";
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
  /** the other places of the name at the cursor, in words (CodeView) */
  let names = $state("");
  let reloadedAt = $state(0);

  let sidebar = $state(true);
  // the title band (real window only): full screen hides the window buttons,
  // and the band's text dims while the window is behind others
  let fullscreen = $state(false);
  let windowActive = $state(document.hasFocus());
  let canBack = $state(false);
  let canForward = $state(false);

  let tree = $state<FileTree>();
  let code: CodeView;
  let picture = $state<ImageView>();
  let root: HTMLDivElement;

  // the tabs over the main pane, and the files seen lately, each with the
  // place where it was being read (tabs, ⌘E and the next start share it)
  const tabs = new Tabs();
  const seen = new Recent();
  /** files of tabs that are not on the disk any more, as far as it is known */
  let gone = $state.raw<ReadonlySet<string>>(new Set());
  /** the libraries of the files read from outside the folder */
  const sources = new Map<string, OutsideSource>();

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
    trustTold();
  }

  /** Whether the folder is trusted is known, or it changed: what stands on it follows. */
  function trustTold() {
    const on = trustInfo?.trusted === true;
    refreshLinks();
    trustForAuthors();
    changes.trust(on);
    if (!on) asker.reset();
    problems.ask();
    if (!on) leaveOutside();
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
    notice = "";
    trustTold();
    await refreshLangs();
    if (on && file?.kind === "text" && !file.outside) backend.watchFile(file.path, file.hash).catch(() => {}); // starts the server for this file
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
    refreshLinks(st.lang);
    if (st.lang === fileLang) {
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
  let lastShown: Shown = { counts: new Map(), short: new Map(), hints: [], marks: [] };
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

  /** The lines on screen, where a const can hold a function (counted in inlays.ts); undefined in the other languages. */
  function lineTexts(): ((line: number) => string) | undefined {
    const doc = fileLang === "typescript" || fileLang === "svelte" ? code?.editor()?.state.doc : undefined;
    return doc && ((n) => (n >= 1 && n <= doc.lines ? doc.line(n).text : ""));
  }

  /** Ask who last changed the declarations of the file on screen, if that is known to be askable. */
  function askAuthors() {
    if (!inlays.lastAuthor || !fileLang || !file || file.outside || trustInfo?.trusted !== true) return;
    if (fileOutline?.state !== "final" || outlineHash !== file.hash) return; // asked once the outline is here
    authors.ask(declRanges(fileOutline.symbols, lineTexts()));
  }

  /** The text on screen is now f's. */
  function authorsFor(f: FileData | null) {
    const mine = f?.kind === "text" && !f.outside;
    authors.setText(mine ? f.path : "", mine ? f.hash : "");
  }

  const crumbs = $derived(fileOutline?.state === "final" ? symbolPath(fileOutline.symbols, readLine) : []);

  /** Lines first..last are on screen: ask what is missing for them. */
  function onViewport(first: number, last: number, stuck: number[]) {
    readLine = code.readingLine();
    shownLines = { first, last, stuck };
    placesLater();
    if (!fileLang || !file || file.outside || trustInfo?.trusted === false || !settledState(curLang)) return;
    const syms = fileOutline?.state === "final" ? fileOutline.symbols : null;
    overlays.visible(first, last, syms ? declsIn(syms, first, last, lineTexts()) : [], {
      counts: inlays.useCounts && !!syms, types: inlays.inferredTypes, marks: true,
    });
  }

  function refreshOverlays() {
    const r = code?.visibleLines();
    if (r) onViewport(r.first, r.last, code.stuckLines());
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

  /** What was switched holds on screen all the same, until the app ends. */
  const notSaved = (e: unknown) => say(`저장하지 못해 이번 실행에만 적용됩니다: ${(e as Error).message ?? e}`);

  async function toggleInlay(k: keyof Inlays) {
    inlays = { ...inlays, [k]: !inlays[k] };
    code?.paint(lastShown, { counts: inlays.useCounts, types: inlays.inferredTypes });
    refreshOverlays();
    if (k === "lastAuthor" && !inlays.lastAuthor) authors.forget();
    try {
      inlays = await backend.setInlays(inlays);
    } catch (e) {
      notSaved(e);
    }
    if (k === "lastAuthor") askAuthors(); // after saving: switching off makes the core drop its work
  }

  /** Where a code link in a doc comment goes: only a place that can be opened, and only once the server can answer. */
  async function linkAsk(path: string, line: number, col: number): Promise<LinkAnswer> {
    const lang = langOf(path);
    if (!lang || trustInfo?.trusted !== true || !settledState(langs[lang])) return "later";
    const a = await backend.definition(path, line, col).catch(() => null);
    if (!a || a.state === "counting" || a.state === "unavailable") return "later";
    return a.items.find(canOpen) ?? null;
  }

  /** Ask again where links go and where else a name is; lang: only where a file of it is on screen. */
  function refreshLinks(lang?: Lang) {
    if (!lang || lang === fileLang) code?.refreshLinks();
    if (sideFile && (!lang || lang === langOf(sideFile.path))) sideRef?.surface().refreshLinks();
  }

  async function setView(v: ViewSettings) {
    const looked = v.problems !== viewSet.problems;
    viewSet = v;
    try {
      viewSet = await backend.setView(v);
    } catch (e) {
      notSaved(e);
    }
    if (looked) {
      problems.ask();
      problemsVersion++;
    }
  }

  // ---- the size of the letters, the settings (⌘,) ----

  let screenSet = $state<ScreenSettings>({ codeSize: 0, reopen: true });
  /** the typography as drawn: the profile, at the size chosen */
  let drawn = $state<TypographyProfile | null>(null);
  let metrics: FaceMetrics | null = null;
  let sizeTimer: ReturnType<typeof setTimeout> | undefined;
  let settingsOpen = $state(false);

  function drawSize() {
    if (!typo || !font) return;
    metrics ??= faceMetrics(fontStack(typo.profile, typo.font, font.faceLoaded));
    drawn = sized(typo.profile, screenSet.codeSize, metrics);
    applyVars(root, profileVars(drawn, typo.font, font.faceLoaded));
  }

  /** px: 0 or the profile's own size for that size. */
  function setSize(px: number) {
    if (!typo) return;
    const codeSize = px === typo.profile.fontSize ? 0 : px;
    if (codeSize === screenSet.codeSize) return;
    closePeek(!!document.activeElement?.closest(".cm-peek")); // its height was measured in the old lines
    screenSet = { ...screenSet, codeSize };
    drawSize();
    code.remeasure();
    sideRef?.surface().remeasure();
    clearTimeout(sizeTimer); // a key held down is one change
    sizeTimer = setTimeout(() => {
      backend.setCodeSize(screenSet.codeSize).catch(notSaved);
    }, 300);
  }

  /** ⌘+ ⌘- ⌃0: the letters, or the picture on screen. */
  function resize(by: 1 | -1 | 0) {
    const image = surface() === "side" ? sideRef?.image() : pane ? undefined : picture;
    if (image) return by > 0 ? image.bigger() : by < 0 ? image.smaller() : image.fit();
    if (drawn) setSize(by ? stepSize(drawn.fontSize, by) : 0);
  }

  async function setReopen(on: boolean) {
    screenSet = { ...screenSet, reopen: on };
    try {
      screenSet = { ...screenSet, reopen: (await backend.setReopen(on)).reopen };
    } catch (e) {
      screenSet = { ...screenSet, reopen: !on };
      say(`설정을 저장하지 못했습니다: ${(e as Error).message ?? e}`);
    }
  }

  function closeSettings() {
    settingsOpen = false;
    focusMain();
  }

  // ---- errors of the file on screen (⌘6, F2, ⇧F2) ----

  let problemAnswer = $state.raw<ProblemAnswer | null>(null);
  const said = $derived(verdict(problemAnswer));
  let problemsVersion = $state(0);
  let problemsOpen = $state(false);
  let problemsRef = $state<ProblemList>();
  const problems = new ProblemController(backend, (a) => {
    problemAnswer = a;
    code?.setProblems(a);
  });

  /** The text on screen is now f's. */
  function problemsFor(f: FileData | null) {
    const mine = f?.kind === "text" && !f.outside && !!langOf(f.path);
    problems.setText(mine ? f.path : "", mine ? f.hash : "");
  }

  function showProblems() {
    if (problemsOpen && document.activeElement?.closest(".bottom")) return closeProblems();
    panel = null;
    searchOpen = false;
    relations.hide();
    problemsOpen = true;
    tick().then(() => problemsRef?.focus());
  }

  function closeProblems() {
    problemsOpen = false;
    focusMain();
  }

  async function goProblem(dir: 1 | -1) {
    const from = file?.kind === "text" ? code.selectionStart() : null;
    if (!file || !from) return;
    const whose = surface() === "side" ? "본문: " : ""; // the side pane's file has none on screen
    if (file.outside) return say(`${whose}저장소 밖 원문의 오류는 찾지 않습니다.`);
    const { to, say: words } = stepProblem(problemAnswer, file.hash, from, dir);
    if (to) {
      await jumpTo({ path: file.path, start: to.start, end: to.end });
      code.hoverHere();
    }
    if (words) say(whose + words);
  }

  // ---- the side pane (⌘\): a file kept in sight (SidePane.svelte) ----

  type Pane = "main" | "side";
  const NARROW = 720;
  let sideOpen = $state(false);
  let sideRef = $state<SidePane>();
  let sideFile = $state<FileData | null>(null);
  let sideAt = $state.raw<{ visible: LineRange | null; stuck: number[]; selection: Picked | null }>({ visible: null, stuck: [], selection: null });
  let sideShare = $state(0.45);
  let mainWidth = $state(0);
  const sideShown = $derived(sideOpen && mainWidth >= NARROW);
  const sideWidth = $derived(sideShown ? Math.round(Math.min(Math.max(320, mainWidth * sideShare), mainWidth - 400)) : 0);
  /** the pane the keys were in last */
  let lastPane = $state<Pane>("main");
  /** the pane a menu was opened on, while its item runs */
  let asking: Pane | null = null;

  const codeOf = (p: Pane): CodeView => (p === "side" && sideRef ? sideRef.surface() : code);
  const fileOf = (p: Pane) => (p === "side" ? sideFile : file);

  /** The pane that a key speaks of: the side one while the focus is in it, else the main one. */
  function surface(): Pane {
    if (asking) return asking;
    return sideShown && document.activeElement?.closest(".side-view") ? "side" : "main";
  }

  /** One reads where the keys are, or were last. While they are in the side pane, nothing else makes the main one it (toMain). */
  function onfocusin(e: FocusEvent) {
    const at = e.target as HTMLElement | null;
    if (at?.closest?.(".side-view")) lastPane = "side";
    else if (at?.closest?.(".primary")) lastPane = "main";
  }

  /** Say that the side pane is hidden, and what makes it fit: only what is there to be folded, and is enough. */
  function sayNarrow() {
    const need = NARROW - mainWidth;
    const by = [["트리(⌘1)", sidebar ? 260 : 0], ["대화(⌃⌥C)", chatOpen ? Math.min(chatSet.width, innerWidth * 0.6) : 0]] as const;
    const one = by.filter(([, w]) => w >= need).map(([name]) => name);
    const fold = one.length ? one.join("나 ") : by[0][1] + by[1][1] >= need ? by.map(([name]) => name).join("와 ") : "";
    saidNarrow = `창이 좁아 옆 면을 감췄습니다. ${fold ? `${fold}를 접으면` : "창을 넓히면"} 보이고, ⌘\\ 를 누르면 닫힙니다.`;
    say(saidNarrow);
  }
  let saidNarrow = "";

  // hidden with the focus in it, it would still get the keys
  $effect(() => {
    const shown = sideShown;
    if (!sideOpen || mainWidth === 0) return;
    untrack(() => {
      if (shown) {
        if (notice === saidNarrow) say(""); // it is there again
        return;
      }
      sayNarrow();
      if (document.activeElement?.closest(".side-view")) focusMain();
    });
  });

  // Beside the side pane the main one can be too narrow for the minimap.
  const paneView = $derived<ViewSettings>({ ...viewSet, minimap: viewSet.minimap && !(sideShown && mainWidth - sideWidth < NARROW) });
  const paneViewKey = $derived(JSON.stringify(paneView));
  $effect(() => {
    paneViewKey;
    untrack(() => code?.setView(paneView));
  });

  /** The main pane is asked for something: it is what one reads from now on, unless the keys are at the side. Said when it is asked, not when it comes. */
  function toMain() {
    if (surface() === "main") lastPane = "main";
  }

  function focusMain() {
    if (pane) paneRef?.focus();
    else if (file?.image) picture?.focus();
    else code.focus();
    if (surface() === "side") (document.activeElement as HTMLElement | null)?.blur(); // a file without text takes no keys
    toMain();
  }

  function focusSide() {
    if (sideShown) sideRef?.focus();
    else if (sideOpen) sayNarrow();
    else say("옆 면이 닫혀 있습니다. ⌘\\ 로 지금 파일을 놓습니다.");
  }

  /** Have the side pane open something, opening it first. */
  async function beside(open: (p: SidePane) => Promise<boolean>) {
    sideOpen = true;
    await tick();
    const ok = sideRef ? await open(sideRef) : false;
    if (!ok && !sideFile) sideOpen = false;
    else if (!sideShown) sayNarrow();
  }

  /** ⌘\: put the file on screen aside, or put the side pane away. */
  function toggleSide() {
    if (sideOpen) {
      if (!sideShown) say("감춰 둔 옆 면을 닫았습니다."); // nobody sees it go
      return closeSide();
    }
    if (!file) return say("옆 면에 놓을 파일이 없습니다. 파일을 먼저 여세요.");
    keepPlace();
    const { path } = file;
    beside((p) => p.open(path, undefined, seen.get(path)));
  }

  function closeSide() {
    const inside = !!document.activeElement?.closest(".side-view");
    keepPlace();
    if (peekIn === "side") closePeek(false);
    sideOpen = false;
    sideFile = null;
    sideAt = { visible: null, stuck: [], selection: null };
    lastPane = "main";
    if (inside) focusMain();
    placesLater();
  }

  function onSideFile(f: FileData) {
    sideFile = f;
    if (f.outside) sources.set(f.path, f.outside);
    seen.aside(f.path);
    placesLater();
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
    /** what is chosen opens in the side pane */
    side?: boolean;
  }
  let panel = $state<Panel | null>(null);
  let panelSeq = 0;
  let list = $state<LocationList>();

  /** The identifier around a place, for the list's title. */
  function wordAt(at: Spot, from: Pane = "main"): string {
    const v = codeOf(from)?.editor();
    if (!v) return "";
    return nameAt(v.state.doc.line(Math.min(at.line, v.state.doc.lines)).text, at.col, langOf(fileOf(from)?.path ?? ""));
  }

  function here(at?: Spot, from: Pane = surface()): { path: string; at: Spot; from: Pane } | null {
    const f = fileOf(from);
    if (!f || f.kind !== "text") return null;
    const spot = at ?? codeOf(from).caret();
    if (!spot) return null;
    if (!langOf(f.path)) {
      say("이 파일에는 언어 서버가 없습니다. 구문 강조와 찾기만 됩니다.");
      return null;
    }
    return { path: f.path, at: spot, from };
  }

  function explainUnavailable(a: Answer | SymbolAnswer) {
    if (a.server?.state === "untrusted") {
      trustDismissed = false;
      say("이 폴더를 신뢰하지 않아 언어 서버를 띄우지 않았습니다. 위의 띠에서 켤 수 있습니다.");
    } else say(a.reason ?? "답이 없습니다.");
  }

  /** Jump to a location that can be opened, recording it in back/forward
   * (with the relation picture as it is now, when one is open; leaving is
   * what the step being left showed). side: in the side pane, whose back and
   * forward are its own. */
  async function jumpTo(loc: Location, focusCode = true, leaving?: GraphView, o: { via?: Via; side?: boolean } = {}) {
    if (!canOpen(loc)) {
      say(`저장소 밖이라 열지 않습니다: ${loc.outside}`);
      return;
    }
    if (o.side) return beside((p) => p.jump(loc, focusCode));
    toMain();
    const path = placeOf(loc);
    const top = Math.max(1, loc.start.line - 6);
    const fromLine = file ? code.currentLine() : undefined;
    const place = { path, line: top, target: loc.start.line, col: loc.start.col, graph: relations.pic?.view ?? undefined };
    if (!(file && file.path === path && file.kind === "text")) {
      if (!(await openFile(path, { via: o.via, line: top, record: false }))) return;
    } else if (o.via === "name") tabs.keep(path);
    if (file?.path === path) {
      changes.pane = false;
      history.jump(place, fromLine, leaving);
      syncNav();
      code.revealRange(loc.start, loc.end);
      if (focusCode) code.focus();
    }
  }

  /** From either pane to the main one; side: to the side pane. */
  async function goDefinition(at?: Spot, viaClick = false, from: Pane = surface(), side = false) {
    const h = here(at, from);
    if (!h) return;
    const subject = wordAt(h.at, from);
    const a = await backend.definition(h.path, h.at.line, h.at.col);
    if (a.state === "unavailable") return explainUnavailable(a);
    if (!a.items.length) {
      say(a.state === "counting" ? "언어 서버가 색인 중이라 아직 찾지 못했습니다. 잠시 뒤 다시 해 보세요." : `「${subject}」의 정의를 찾지 못했습니다.`);
      return;
    }
    // ⌘-click on the definition itself shows its uses (as in PyCharm).
    if (viaClick && !side && a.items.some((l) => isAt(l, h.path, h.at.line, h.at.col))) return showList("references", h.at, from);
    if (a.items.length === 1 && canOpen(a.items[0])) return jumpTo(a.items[0], true, undefined, { side });
    if (a.items.length === 1) return say(`정의가 저장소 밖에 있어 열지 않습니다: ${a.items[0].outside}`);
    searchOpen = problemsOpen = false;
    relations.hide();
    panel = { kind: "definition", title: "정의", what: "정의", subject, path: h.path, at: h.at, lang: langOf(h.path), answer: a, stale: false, side };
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
    if (p.kind === "implementation" && fresh && a.state === "final" && a.items.length === 1 && canOpen(a.items[0])) {
      const only = a.items[0];
      panel = null;
      jumpTo(only);
    }
  }

  async function showList(kind: "references" | "implementation", at?: Spot, from: Pane = surface()) {
    const h = here(at, from);
    if (!h) return;
    searchOpen = problemsOpen = false;
    relations.hide();
    panel = {
      kind, title: kind === "references" ? "사용처" : "구현", what: kind === "references" ? "사용처" : "구현",
      subject: wordAt(h.at, from), path: h.path, at: h.at, lang: langOf(h.path), answer: null, stale: false,
    };
    await askPanel(true);
    if (panel?.answer?.state === "unavailable" && panel.answer.server?.state === "untrusted") trustDismissed = false;
  }

  function closePanel() {
    panel = null;
    focusMain();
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
        const f = await readAny(p.path).catch(() => null);
        same = f?.kind === "text" && wordAtText(f.content, p.at.line, p.at.col, p.lang) === p.subject;
      }
      if (panel === p) {
        if (same) askPanel(false);
        else p.stale = true;
      }
    }
    relations.changed(langsNow);
    if (picker === "outline" && file && paths.has(file.path)) loadOutline();
    peek?.changed(paths);
    for (const l of langsNow) refreshLinks(l as Lang);
    if (fileLang && langsNow.has(fileLang)) {
      problems.ask();
      overlays.forget(true);
      if (file && paths.has(file.path)) loadFileOutline();
      else refreshOverlays();
    }
  }

  // ---- peek (⌥Space definition, ⇧⌥Space uses): one at a time, under the caret's line ----

  let peek: PeekBox | null = null;
  let peekIn: Pane = "main";
  let peekSeq = 0;

  function closePeek(focusCode = true) {
    if (!peek) return;
    peekSeq++;
    codeOf(peekIn)?.closePeek();
    peek.destroy();
    peek = null;
    if (focusCode) codeOf(peekIn)?.focus();
  }

  async function openPeek(kind: "definition" | "references", at?: Spot, from: Pane = surface()) {
    const f = fileOf(from), its = codeOf(from);
    if (!f || f.kind !== "text") return;
    const spot = at ?? its.caret();
    if (!spot) return;
    closePeek(false);
    peekIn = from;
    const path = f.path;
    const box = new PeekBox({
      kind, subject: wordAt(spot, from), lineHeight: its.editor()?.defaultLineHeight ?? 23,
      read: (p) => readAny(p).catch(() => null),
      onopen: (loc) => {
        closePeek(false);
        jumpTo(loc);
      },
      onclose: () => closePeek(),
    });
    peek = box;
    const my = ++peekSeq;
    its.openPeek(spot.line, box);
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
      searchOpen = problemsOpen = false;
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
    if (!here(undefined, "main")) return;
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
    const v = codeOf(surface())?.editor();
    const sel = v ? v.state.sliceDoc(v.state.selection.main.from, v.state.selection.main.to) : "";
    if (sel && !sel.includes("\n")) searchInit = { ...searchInit, query: sel };
    panel = null;
    problemsOpen = false;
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
  const reasons = new Reasons(backend, { set: () => changes.set, rescan: () => changes.rescan() });
  const asker = new Asker(backend, changes, {
    say, show: () => (reasons.on = true), noticed: () => chatSet.reasonsNoticed,
    agree: async () => {
      chatSet = { ...chatSet, reasonsNoticed: true };
      await backend.setChatPanel({ ...chatSet }).catch(notSaved);
    },
  });
  $effect(() => {
    changes.open, changes.set, changes.range; // another list ends what is asked of the one before
    untrack(() => asker.moved());
  });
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
    focusMain();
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

  /** ⌥⌘Y: what was written along with the change, under its lines. */
  function toggleReasons() {
    if (changes.since?.state === "ok" && !changes.fromBase) say("기준부터(⌥⌘0)에서 볼 수 있습니다");
    else reasons.on = !reasons.on;
  }

  /** A test that came with the change: beside it, and the keys stay with the change. */
  function openTest(t: { path: string; line: number }) {
    if (mainWidth < NARROW) return say(`창이 좁아 옆 면에서 열지 않았습니다: ${dotted(t.path)}:${t.line}`);
    const at = { line: t.line, col: 0 };
    jumpTo({ path: t.path, start: at, end: at }, false, undefined, { side: true });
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
    if (mods === "AM" && e.code === "KeyY") {
      if (!pane) return false;
      if (!e.repeat) toggleReasons();
    } else if (mods === "A" && e.key === "Enter") {
      // beside the change, in the side pane, it is about what is selected there
      if (!pane || a?.closest(".side-view")) return false;
      if (!e.repeat) asker.press();
    } else if (mods === "AM" && e.code === "Digit0") {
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

  const chat = new Conversation(backend, { asked, land, say, watch: () => { const at = openSeq; return () => at === openSeq; } });
  let chatSet = $state<ChatPanelState>({ open: false, width: 400, noticed: false, reasonsNoticed: false });
  let chatRef = $state<ChatPanel>();
  let shownLines = $state<{ first: number; last: number; stuck: number[] } | null>(null);
  let selected = $state.raw<Picked | null>(null);

  const chatOpen = $derived(chatSet.open && !!repo);
  // What goes along is of the pane the keys were in last. Under the change pane
  // no code is on screen, so none goes along; the pane's old text never does.
  // Nor does a file outside the folder (the core would refuse it, too).
  const chatFrom = $derived<Pane>(sideShown && lastPane === "side" ? "side" : "main");
  const chatFile = $derived(chatFrom === "side" ? sideFile : pane ? null : file);
  const NOT_TOLD = "저장소 밖 원문은 대화에 붙이지 않습니다";
  /**
   * What goes along with a question, decided here only. What the reader selected does wherever it is; what only points
   * (what a jump came to, a found word), while some of it is in sight or in the rows of the scopes one is in.
   */
  function goesAlong({ hand, ...s }: Picked, seen: LineRange | null, stuck: number[]): ChatContext["selection"] {
    return hand || (seen && s.from <= seen.to && s.to >= seen.from) || stuck.includes(s.from) ? s : null;
  }
  const chatContext = $derived.by<ChatContext>(() => {
    const f = chatFile;
    if (!f || f.outside) return { path: "", hash: "", visible: null, selection: null };
    if (f.kind !== "text") return { path: f.path, hash: f.hash, visible: null, selection: null };
    const at = chatFrom === "side" ? sideAt : { visible: shownLines && { from: shownLines.first, to: shownLines.last }, stuck: shownLines?.stuck ?? [], selection: selected };
    return { path: f.path, hash: f.hash, visible: at.visible, selection: at.selection && goesAlong(at.selection, at.visible, at.stuck) };
  });

  // ---- the places of an answer (lib/tour.svelte.ts) ----

  const selectionKey = () => JSON.stringify(selected);

  function asked(q: Question): Asked {
    return {
      main: chatFrom === "main" && !pane, path: file?.path ?? "", top: code.currentLine(),
      selection: selectionKey(), told: !!q.selection && !!selected?.hand,
    };
  }

  /** Something is over the code, beside it or under it, and is what one looks at, wherever the keys are. */
  const covered = () =>
    !!(pane || quick || picker || menu || treeMenu || changes.menu || settingsOpen || langDetail || peek || relations.pic || panel || searchOpen || problemsOpen || code.busyOver());

  /** The keys are nowhere, in the conversation or in the code of the main pane: not in the tree, a field, the side pane or whatever else there will be. */
  function idle(): boolean {
    const at = document.activeElement;
    return !at || at === document.body || !!at.closest(".chat") || at.matches(".primary .cm-content");
  }

  /** Whether a place may come on screen by itself: the reader is where the question was asked, and does nothing else. */
  const undisturbed = (a: Asked) =>
    chatOpen && !chat.draft && a.main && !a.told && chatFrom === "main" && idle() && !covered()
    && (file?.path ?? "") === a.path && code.currentLine() === a.top && selectionKey() === a.selection;

  /**
   * Bring lines on screen and paint them. This is the one way for a place of an
   * answer, whoever asks. Nothing is selected, and what is selected stays: it
   * would go along with the next question. The focus stays, too, and so does the
   * pane that a question is about, but for a press.
   */
  async function land(l: Landing): Promise<Landed> {
    const { path, from, to, how } = l;
    const shown = () => file?.kind === "text" && file.path === path && file.hash === l.now;
    const done = (scroll: boolean): Landed => {
      const same = file!.hash === l.hash;
      code.goToLines(from, to, { paint: same, scroll, still: how === "auto" && !scroll });
      if (how === "press") code.focus();
      return same ? "here" : "changed";
    };
    if (shown() && !pane && !relations.max && !loadingPath && code.linesInSight(from, to)) return done(false);
    if (how === "auto" && (loadingPath || !undisturbed(l.asked))) return "no";
    if (shown() && loadingPath) {
      // a file still on its way was asked for before this
      openSeq++;
      loadingPath = "";
    }
    const top = Math.max(1, from - 6);
    const fromLine = file ? code.currentLine() : undefined;
    const had = document.activeElement !== document.body;
    if (!shown()) {
      // looked at again when the file is read, just before it takes the place of the one on screen
      const ready = (f: FileData) => f.kind === "text" && l.still() && (how !== "auto" || undisturbed(l.asked));
      if (!(await openFile(path, { line: top, record: false, ready })) || file?.path !== path) return "no";
    }
    changes.pane = false;
    if (relations.max) relations.toggleMax();
    if (how === "press") lastPane = "main";
    history.jump({ path, line: top, target: from, col: 0, graph: relations.pic?.view ?? undefined }, fromLine);
    syncNav();
    const got = done(true);
    // the change pane or the picture that had the focus is gone
    if (had) tick().then(() => document.activeElement === document.body && code.focus());
    return got;
  }

  function keepChat(to: Partial<ChatPanelState>, save = true) {
    chatSet = { ...chatSet, ...to };
    if (save) backend.setChatPanel({ ...chatSet }).catch(notSaved);
  }

  function toggleChat(open = !chatSet.open) {
    if (!repo) return;
    if (open !== chatSet.open) keepChat({ open });
    if (open) tick().then(() => chatRef?.focus());
    else focusMain();
  }

  /** ⌥⏎ and the menu: ask about the selection, from the menu about the clicked line when nothing is selected. */
  function askAbout(at?: Spot, from: Pane = surface()) {
    if (fileOf(from)?.outside) return say(`${NOT_TOLD}.`);
    if (at) codeOf(from).selectLineAt(at);
    lastPane = from;
    toggleChat(true);
  }

  // ---- right-click menus and the notice ----

  let menu = $state<{ x: number; y: number; at: Spot; from: Pane } | null>(null);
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

  function menuItems(at: Spot, from: Pane): MenuItem[] {
    const ok = !!langOf(fileOf(from)?.path ?? "");
    const items: MenuItem[] = [
      { label: "정의로 가기", keys: "⌘B", action: () => goDefinition(at), disabled: !ok },
      { label: "정의를 옆 면에서 열기", keys: "⌃⌥B", action: () => goDefinition(at, false, from, true), disabled: !ok },
      { label: "구현으로 가기", keys: "⌥⌘B", action: () => showList("implementation", at), disabled: !ok },
      { label: "사용처 찾기", keys: "⌥F7", action: () => showList("references", at), disabled: !ok },
      { label: "정의 엿보기", keys: "⌥Space", action: () => openPeek("definition", at), disabled: !ok },
      { label: "사용처 엿보기", keys: "⇧⌥Space", action: () => openPeek("references", at), disabled: !ok },
      { label: "호출 관계 그림", keys: "⌃⌥H", action: () => relations.open("calls", at), disabled: !ok },
      { label: "타입 관계 그림", keys: "⌃H", action: () => relations.open("types", at), disabled: !ok },
      { label: "모듈 관계 그림", keys: "⌃⌥M", action: () => relations.openModules(fileOf(from)?.path), disabled: !ok },
      // the outline is of the main pane's file
      { label: "개요", keys: "⌘F12", action: openOutline, disabled: !ok || from === "side" },
      { label: "심볼 찾기", keys: "⌥⌘O", action: openSymbols },
      { label: "이 코드에 대해 묻기", keys: "⌥⏎", action: () => askAbout(at) },
      { label: "변경함", keys: "⌘0", action: showInbox },
    ];
    // the menu had the focus, so what it asks is told which pane it was on
    return items.map((it) => ({
      ...it,
      action: () => {
        asking = from;
        try {
          it.action();
        } finally {
          asking = null;
        }
      },
    }));
  }

  // ---- opening a folder and a file, back and forward ----

  /** How the file on screen is named to people; the place of a library on this disk is nobody's business. */
  const nameOf = (f: FileData | null) => (f?.outside ? `저장소 밖 · ${f.outside.label} · ${f.outside.rel}` : f?.path ?? "");

  function setTitle() {
    const t = dotted(repo ? (file ? `${repo.name} — ${nameOf(file)}` : repo.name) : info.name);
    document.title = t;
    backend.setTitle(t).catch(() => {});
  }

  /** The folder of the last time, while it is opened by itself at the start. */
  let reopening = $state("");
  /** the folder of the last time, when it is not there any more */
  let lastGone = $state("");
  /** The folders on their way, in the order they were asked for: the last one is waited for, and when it cannot be opened the one before it. */
  let coming = $state.raw<{ path: string }[]>([]);
  let repoSeq = 0;
  /** what the core says of a folder that is not there (ErrGone) */
  const GONE = "폴더가 없습니다";

  async function openRepo(path: string) {
    repoError = lastGone = "";
    const my = ++repoSeq, me = { path };
    coming = [...coming, me];
    try {
      await savePlaces(); // of the folder that is left
      if (my !== repoSeq) return; // the core opens the one it is asked for last
      const r = await backend.openRepo(path);
      // another one was asked for meanwhile: the screen shows the one the core has
      if (my !== repoSeq && (await backend.currentRepo())?.path !== r.path) return;
      coming = coming.slice(Math.max(0, coming.indexOf(me))); // nobody waits for those before it
      repo = r;
      keeping = false;
      openSeq++;
      tabs.clear();
      seen.forget(() => true);
      gone = new Set();
      sources.clear();
      sideOpen = false;
      sideFile = null;
      quick = null;
      problemsOpen = false;
      closePeek(false);
      history.clear();
      closeFile();
      listing = null;
      prepared = [];
      panel = null;
      picker = null;
      searchOpen = false;
      relations.reset();
      trustDismissed = false;
      langs = {};
      chat.reset();
      changes.hide();
      changes.drop();
      asker.reset();
      setTitle();
      refreshTrust();
      refreshLangs();
      await Promise.all([refreshList(), takeUpPlaces(r.path)]);
      await tick();
      if (file && !file.outside) tree?.reveal(file.path); // the tree came after the file
    } catch (e) {
      if (coming.at(-1) !== me) return; // another one was picked: nobody waits for this one
      const why = String((e as Error).message ?? e);
      if (why === GONE && path === reopening) lastGone = path;
      else repoError = `열지 못했습니다: ${path} (${why})`;
      loadRecent();
    } finally {
      coming = coming.filter((c) => c !== me);
    }
  }

  /** Never waited for: the core looks for each of the folders on its disk. */
  function loadRecent() {
    backend.recentRepos().then((r) => (recent = r), () => {});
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
      lookForTabs(new Set(l.files));
    } catch (e) {
      if (my === listSeq) listError = String((e as Error).message ?? e);
    } finally {
      if (my === listSeq) listing_loading = false;
    }
  }

  function setGone(path: string, is: boolean) {
    if (is === gone.has(path)) return;
    const next = new Set(gone);
    if (is) next.add(path);
    else next.delete(path);
    gone = next;
  }

  /** Only the files on screen are watched. A tab whose file is not in the list is looked for: it can also be one that git ignores. */
  async function lookForTabs(listed: Set<string>) {
    const root = repo?.path;
    for (const { path } of [...tabs.list]) {
      if (isOutside(path) || path === file?.path) continue;
      const there = listed.has(path) || (await backend.readFile(path).then((f) => f.kind !== "missing", () => true));
      if (repo?.path !== root) return;
      setGone(path, !there);
    }
  }

  /** Any file that may be on screen. One outside the folder is read only when a language server named it (the core decides). */
  async function readAny(path: string): Promise<FileData> {
    if (!isOutside(path)) return backend.readFile(path);
    const f = await backend.readOutside(path);
    if (trustInfo?.trusted !== true) throw new Error("이 폴더를 신뢰하지 않습니다"); // taken back while it was read
    return f;
  }

  interface Opening {
    /** how it is asked for, which decides about its tab */
    via?: Via;
    /** the line to put at the top; without one, where the file was being read (one with a tab, or `again`), else its start */
    line?: number;
    again?: boolean;
    /** going among what was open already (tabs, back and forward): the tab that is left stays as passing as it was */
    step?: boolean;
    /** false: the caller puts it in back/forward */
    record?: boolean;
    /** the change pane stays over it */
    under?: boolean;
    /**
     * For a place of an answer. Asked when the file is read: false, and what is on screen stays, as it does when it
     * cannot be read. What was once selected in the file is not again: out of sight, it would go along with a question.
     */
    ready?: (f: FileData) => boolean;
  }

  let openSeq = 0;
  /** Open a file in the main pane. True when it is on screen. */
  async function openFile(path: string, { via = "jump", line, again = false, step = false, record = true, under = false, ready }: Opening = {}): Promise<boolean> {
    if (!repo) return false;
    const my = ++openSeq;
    const fromLine = file ? code.currentLine() : undefined;
    if (!ready) toMain(); // a place of an answer leaves what one reads as it is (land)
    loadingPath = path;
    let f: FileData;
    try {
      f = await readAny(path);
    } catch (e) {
      if (my !== openSeq) return false;
      loadingPath = "";
      const why = String((e as Error).message ?? e);
      if (ready) {
        say(`열지 못했습니다: ${why}`);
        return false;
      }
      if (isOutside(path)) {
        // what is on screen stays
        say(`저장소 밖 원문을 열지 못했습니다: ${why}`);
        if (step) history.drop((p) => p === path);
        return false;
      }
      closeFile();
      fileError = why;
      tabs.active = "";
      if (step) history.drop((p) => p === path); // the next step goes past it
      syncNav();
      return false;
    }
    if (my !== openSeq) return false;
    if (ready && !ready(f)) {
      loadingPath = "";
      return false;
    }
    keepPlace(); // of the file that is left
    if (!under) changes.pane = false; // what was asked for is the code
    loadingPath = "";
    fileError = "";
    const prev = file;
    const newFile = prev?.path !== f.path;
    let place = again || step || tabs.has(path) ? seen.get(path) : undefined;
    if (place && ready) place = { ...place, anchor: [1, 0], head: [1, 0] };
    // the file on screen, asked for by its name: one is there already
    const stay = !newFile && line === undefined && prev?.kind === "text";
    const top = stay ? fromLine ?? 1 : line ?? place?.line ?? 1;
    if (record) history.visit({ path, line: top }, fromLine);
    if (!step) tabs.leave(via);
    if (f.outside) sources.set(path, f.outside);
    tabs.open(path, via);
    seen.visit(path);
    setGone(path, f.kind === "missing");
    file = f;
    syncNav();
    authorsFor(f);
    if (newFile) {
      closePeek(false);
      overlays.setFile(f.kind === "text" && !f.outside ? path : "");
      fileOutline = null;
      readLine = top;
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
      if (!stay) code.moveTo(top);
    } else {
      if (f.kind === "text") code.show(f, line, place);
      else code.clear();
      if (newFile) loadFileOutline();
    }
    problemsFor(f);
    if (!f.outside) backend.watchFile(path, f.hash).catch(() => {});
    setTitle();
    if (!f.outside) tree?.reveal(path);
    placesLater();
    return true;
  }

  /** No file is on screen any more. */
  function closeFile() {
    openSeq++;
    loadingPath = "";
    fileError = "";
    file = null;
    closePeek(false);
    code?.clear();
    overlays.setFile("");
    authorsFor(null);
    problemsFor(null);
    fileOutline = null;
    shownLines = null;
    selected = null;
    names = "";
    langName = "";
    syncNav();
    setTitle();
  }

  async function onDiskChange(path: string) {
    sideRef?.changed(path);
    if (!file || path !== file.path) return;
    const f = await backend.readFile(path);
    if (!file || f.path !== file.path) return;
    peek?.changed(new Set([path]));
    const wasText = file.kind === "text";
    keepPlace(); // a file that goes has none any more, and can come back
    file = f;
    setGone(path, f.kind === "missing");
    authorsFor(f);
    reloadedAt = Date.now();
    // the hints were for the old text; the server hears of the change through
    // lsp:changed, and the outline is asked again
    overlays.forget(true);
    if (f.kind === "text") {
      if (wasText) code.reload(f);
      else code.show(f, undefined, seen.get(path));
    } else code.clear();
    problemsFor(f);
    loadFileOutline();
    placesLater();
  }

  /** Back is also the way to where one was last, when nothing is on screen (its tab was closed, a file could not be read). */
  const awayFrom = () => (!file && !loadingPath ? history.current : null);

  function syncNav() {
    canBack = history.canBack || !!awayFrom();
    canForward = history.canForward;
  }

  async function goTo(by: 1 | -1) {
    if (surface() === "side") return sideRef?.step(by);
    // pressed again while a file is read, the one on screen is not the one that is left
    const from = file && file.path === history.current?.path ? code.currentLine() : undefined;
    const p = by > 0 ? history.forward(from) : awayFrom() ?? history.back(from);
    if (p && (await openFile(p.path, { line: p.line, step: true, record: false }))) {
      if (p.target !== undefined) code.placeCaret({ line: p.target, col: p.col ?? 0 });
      if (p.graph) relations.restore(p.graph);
    }
    syncNav();
  }

  /** What stood outside the folder may not be read any more: it goes, and the last place inside comes back. */
  async function leaveOutside() {
    seen.forget(isOutside);
    history.drop(isOutside);
    const was = !!file?.outside;
    for (const t of [...tabs.list]) if (isOutside(t.path) && t.path !== file?.path) tabs.close(t.path);
    if (was || (sideFile?.outside && peekIn === "side")) closePeek(false);
    if (sideRef && !(await sideRef.forget(isOutside))) closeSide();
    if (was && file?.outside) {
      const next = tabs.close(file.path);
      const last = history.current;
      if (last) await openFile(last.path, { line: last.line, step: true, record: false });
      else if (next) await openFile(next, { step: true });
      else closeFile();
    }
    syncNav();
  }

  // ---- tabs ----

  /** Go to a tab: the file is where it was left. */
  async function showTab(path: string) {
    await openFile(path, { step: true });
    // from a field one goes on writing
    if (!document.activeElement?.closest("input, textarea, .chat")) focusMain();
  }

  function closeTab(path = tabs.active) {
    if (!path && !fileError) return;
    keepPlace();
    const front = path === tabs.active;
    const next = tabs.close(path);
    placesLater();
    if (!front) return;
    if (next && pane) openFile(next, { step: true, under: true }); // the change is what one reads
    else if (next) showTab(next);
    else closeFile();
  }

  function besideTab(by: 1 | -1) {
    const to = tabs.beside(by, tabs.has(loadingPath) ? loadingPath : tabs.active);
    if (to) showTab(to);
  }

  /** ⌘W: what is in front goes. Never the window: with nothing to close nothing happens. */
  function closeFront() {
    if (settingsOpen) closeSettings();
    else if (menu || treeMenu) menu = treeMenu = null;
    else if (quick) closeQuick();
    else if (picker) closePicker();
    else if (surface() === "side") closeSide();
    else if (pane) hidePane();
    else closeTab();
  }

  // ---- where one was reading: kept for each folder, taken up when it is opened again ----

  /** false until the places of the folder were taken up: nothing is written over them */
  let keeping = false;
  let placesTimer: ReturnType<typeof setTimeout> | undefined;
  let placesBy = 0;
  let placesSaid = "";
  let placesFailed = "";

  /** Where the files on screen are being read, now. */
  function keepPlace() {
    for (const [f, its] of [[sideFile, sideRef?.surface()], [file, code]] as const) {
      if (f && its !== code && tabs.has(f.path)) continue; // where the file of a tab was read is the main pane's to say
      const at = f?.kind === "text" ? its?.where() : null;
      if (at && at.path === f?.path) seen.update(at);
    }
  }

  /** Write it down a second after the last move, or every five while one goes on. */
  function placesLater() {
    if (!keeping) return;
    const now = Date.now();
    placesBy ||= now + 5000;
    clearTimeout(placesTimer);
    placesTimer = setTimeout(savePlaces, Math.max(0, Math.min(1000, placesBy - now)));
  }

  async function savePlaces() {
    clearTimeout(placesTimer);
    placesBy = 0;
    if (!keeping || !repo) return;
    keepPlace();
    const root = repo.path;
    const now = placesOf($state.snapshot(tabs.list), tabs.active, sideOpen ? sideFile?.path ?? "" : "", seen);
    const said = JSON.stringify([root, now]);
    if (said === placesSaid) return;
    placesSaid = said;
    try {
      await backend.setPlaces(root, now);
    } catch (e) {
      if (placesFailed !== root) say(`보던 자리를 남기지 못했습니다: ${(e as Error).message ?? e}`);
      placesFailed = root; // once for each folder
    }
  }

  async function takeUpPlaces(root: string) {
    const p = await backend.places().catch(() => null);
    if (repo?.path !== root) return;
    if (p) {
      tabs.restore(p.tabs, p.files.map((f) => f.path));
      seen.restore(p.files);
      // the one in front may be gone: then the one seen last
      const front = p.active || seen.files.find((f) => tabs.has(f.path))?.path || "";
      if (front && !file && !loadingPath) await openFile(front, { step: true });
      if (repo?.path !== root) return;
      if (p.side && !sideOpen) await beside((s) => s.open(p.side, undefined, seen.get(p.side)));
      if (repo?.path !== root) return;
    }
    keeping = true;
    placesSaid = ""; // one is sent in any case: it tells that the folder was opened in good order
    savePlaces();
  }

  // ---- quick open (⌘P), recent files (⌘E), go to a line (⌘L) ----

  interface Quick {
    kind: "open" | "recent" | "goto";
    items: Prepared[];
    start: number;
    /** the pane whose text a line without a file is of, and its lines */
    from: Pane;
    lines: number;
  }
  let quick = $state.raw<Quick | null>(null);

  function openQuick(kind: Quick["kind"]) {
    if (!repo || quick?.kind === kind) return;
    const from = surface();
    const lines = fileOf(from)?.kind === "text" ? codeOf(from).editor()?.state.doc.lines ?? 0 : 0;
    let items = prepared, start = 0;
    if (kind === "recent") {
      items = seen.files.map(({ path }) => {
        const lib = sources.get(path);
        return lib ? { ...prepare(`저장소 밖 · ${lib.label} · ${lib.rel}`), path } : prepare(path);
      });
      if (items.length > 1 && items[0].path === file?.path) start = 1; // the file before: ⌘E ⏎ goes between two
    }
    menu = treeMenu = null;
    picker = null;
    quick = { kind, items, start, from, lines };
  }

  function closeQuick() {
    const from = quick?.from;
    quick = null;
    if (from === "side" && sideShown) focusSide();
    else focusMain();
  }

  function closePicker() {
    picker = null;
    focusMain();
  }

  async function pickFromQuick(path: string, at: Spot | null) {
    const again = quick?.kind === "recent";
    quick = null;
    if (at) return goToLine(path, at);
    await openFile(path, { via: "name", again });
    focusMain();
  }

  /** Go to a line typed by its number; past the end that is the last one. */
  async function goToLine(path: string, at: Spot, into: Pane = "main", via: Via = "name") {
    const shown = fileOf(into);
    const f = shown?.path === path ? shown : await readAny(path).catch(() => null);
    if (f?.kind !== "text") {
      await openFile(path, { via });
      return;
    }
    const lines = f.content.split(/\r\n?|\n/).length;
    const to = at.line > lines ? { line: lines, col: 0 } : at;
    await jumpTo({ path, start: to, end: to }, true, undefined, { via, side: into === "side" });
    if (at.line > lines) say(`${lines.toLocaleString()}줄까지 있습니다. 마지막 줄로 갔습니다.`);
  }

  function lineFromQuick(at: Spot) {
    const from = quick?.from ?? "main";
    const f = fileOf(from);
    quick = null;
    if (f) goToLine(f.path, at, from, "jump");
  }

  // ---- keys ----

  const PANE_FIRST = "변경을 보는 중입니다. ⏎로 코드를 연 뒤에 쓰세요.";
  /** what speaks of the caret or the text of the main pane: under the change pane nobody sees where that is */
  const UNDER_PANE = new Set<ShellCommand>(["goto", "side", "definitionSide", "hover", "nextProblem", "prevProblem"]);
  /** what goes on while the key is held down; the others are done once */
  const REPEATS = new Set<ShellCommand>(["nextTab", "prevTab", "bigger", "smaller", "nextProblem", "prevProblem"]);
  /** what is heard with the settings open, and with a picker or a menu open */
  const OVER_SETTINGS = new Set<ShellCommand>(["settings", "closeTab", "bigger", "smaller", "resetSize"]);
  const OVER_PICKER = new Set<ShellCommand>([...OVER_SETTINGS, "recent", "goto"]);

  /** Do what a key or an item of the menu 보기 asks. */
  function shell(c: ShellCommand, held = false) {
    if (held && !REPEATS.has(c)) return;
    if (settingsOpen && !OVER_SETTINGS.has(c)) return;
    if ((quick || picker || menu || treeMenu) && !OVER_PICKER.has(c)) return;
    if (c === "nextPlace" || c === "prevPlace") return repo && !changes.menu ? chat.tour.step(c === "nextPlace" ? 1 : -1) : undefined;
    if (c === "settings") {
      if (settingsOpen) return closeSettings();
      quick = picker = menu = treeMenu = null;
      settingsOpen = true;
      return;
    }
    if (c === "bigger" || c === "smaller" || c === "resetSize") return resize(c === "bigger" ? 1 : c === "smaller" ? -1 : 0);
    if (c === "closeTab") return closeFront();
    if (!repo) return;
    // with the side pane open, ⌘\ puts away what is in sight
    if (pane && UNDER_PANE.has(c) && surface() === "main" && !(c === "side" && sideOpen)) return say(PANE_FIRST);
    switch (c) {
      case "nextTab": return besideTab(1);
      case "prevTab": return besideTab(-1);
      case "recent": return openQuick("recent");
      case "goto": return openQuick("goto");
      case "side": return toggleSide();
      case "definitionSide": return void goDefinition(undefined, false, surface(), true);
      case "focusMain": return focusMain();
      case "focusSide": return focusSide();
      case "problems": return showProblems();
      case "nextProblem": return void goProblem(1);
      case "prevProblem": return void goProblem(-1);
      case "hover":
        if (document.activeElement?.closest(".cm-peek")) return say("엿보기 안에서는 타입과 설명을 띄우지 않습니다. ⏎로 연 뒤에 쓰세요.");
        if (fileOf(surface())?.kind === "text") codeOf(surface()).hoverHere();
    }
  }

  function onkey(e: KeyboardEvent) {
    const cmd = shellCommand(e);
    if (cmd) {
      // also when nothing comes of it: the same key of the menu is not to be heard then
      shell(cmd, e.repeat);
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    if (settingsOpen) return; // its own keys, and nothing behind it
    if (inboxKey(e)) {
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    // the menu of commits has ⏎, ⌥⏎, arrows and esc for itself
    if (changes.menu && !e.metaKey && !e.ctrlKey && document.activeElement?.closest(".inbox .menu")) return;
    if (pane && codeKey(e) && surface() === "main" && !(document.activeElement as HTMLElement | null)?.closest("input, textarea, .chat")) {
      say(PANE_FIRST);
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    if (!quick && picker === null && menu === null && treeMenu === null && relations.key(e)) {
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    const overlay = !!quick || picker !== null || menu !== null;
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
    // Esc closes the box with type and docs first, then the peek, wherever the
    // focus is; the next Esc the relation picture
    if (e.key === "Escape" && !e.metaKey && !e.altKey && !e.shiftKey && !overlay && (code.closeHover() || sideRef?.surface().closeHover())) {
      e.preventDefault();
      e.stopPropagation();
      return;
    }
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
      if (asker.notice) asker.decline();
      else hidePane();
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
      if (!overlay) openQuick("open");
    } else if (e.metaKey && !e.altKey && !e.shiftKey && (e.code === "KeyB" || e.key.toLowerCase() === "b")) {
      if (!overlay) goDefinition();
    } else if (!e.metaKey || e.altKey) {
      return;
    } else if ((e.code === "KeyP" || e.key.toLowerCase() === "p") && !e.shiftKey) {
      openQuick("open");
    } else if ((e.key === "[" || e.code === "BracketLeft") && !e.shiftKey) {
      goTo(-1);
    } else if ((e.key === "]" || e.code === "BracketRight") && !e.shiftKey) {
      goTo(1);
    } else if ((e.code === "KeyF" || e.key.toLowerCase() === "f") && !e.shiftKey) {
      if (quick) return;
      if (fileOf(surface())?.kind === "text") codeOf(surface()).find();
    } else if ((e.code === "KeyO" || e.key.toLowerCase() === "o") && !e.shiftKey) {
      pickRepo();
    } else if ((e.code === "Digit1" || e.key === "1") && !e.shiftKey) {
      // ⌘1 shows the tree and moves there; pressed in the tree it hides it
      // (⌘B now goes to the definition, as in PyCharm).
      if (changes.open) showTree();
      else if (sidebar && document.activeElement?.closest(".side")) {
        sidebar = false;
        focusMain();
      } else {
        sidebar = true;
        tick().then(() => tree?.focus());
      }
    } else return;
    e.preventDefault();
    e.stopPropagation();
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
        quick: !!quick,
        reloadedAt,
      }),
      /** tabs ("~" before the passing one), panes, the size, the settings */
      shell: () => ({
        tabs: tabs.list.map((t) => (t.keep ? "" : "~") + t.path), active: tabs.active, gone: [...gone], strip: !!document.querySelector("[data-testid=tabs]"),
        quick: quick?.kind ?? null, settings: settingsOpen, problems: problemsOpen, pane: !!pane,
        side: sideOpen ? sideRef?.probe() ?? null : null, sideWidth, mainWidth, surface: surface(), chatFrom, chat: { path: chatContext.path, visible: chatContext.visible, selection: chatContext.selection },
        size: drawn?.fontSize ?? 0, lineHeight: drawn?.lineHeight ?? 0, minimap: paneView.minimap, names, verdict: said.text,
        recent: seen.files.map((f) => `${f.path}:${f.line}`), keeping, image: !!picture, outside: file?.outside?.label ?? null,
        window: [document.hasFocus(), document.visibilityState],
      }),
      side: codeProbe(() => codeOf("side")),
      where: (p: Pane = "main") => codeOf(p).where(),
      ...codeProbe(() => code),
      setSidebar: (b: boolean) => (sidebar = b),
      openRepo: (p: string) => openRepo(p),
      /** to its first line, as a jump does; by: as from the tree or by its name */
      open: (p: string, by?: Via) => openFile(p, by ? { via: by } : { line: 1 }),
      beside: (p: string, line = 1) => beside((s) => s.open(p, line)),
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
        await setView({ ...viewSet, ...v });
        return { ...viewSet };
      },
      chat: () => ({
        open: chatOpen, set: { ...chatSet }, state: { ...chat.state }, draft: chat.draft, error: chat.error, busy: chat.busy,
        tour: { count: chat.tour.count, index: chat.tour.index, turn: chat.tour.turn ? chat.turns.findIndex((t) => t === chat.tour.turn) : -1 },
        turns: chat.turns.map((t) => ({
          id: t.id, text: t.text, phase: t.phase, stopped: t.stopped, problem: t.problem?.code ?? null, attached: $state.snapshot(t.attached),
          items: t.items.map((i) => (i.kind === "text" ? { text: i.view.text, drawn: i.view.dom.textContent } : { ...$state.snapshot(i.call), fate: i.fate })),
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
    const offMenu = backend.onMenu((c) => shell(c));
    const offProblems = backend.onProblems(({ lang }) => {
      problemsVersion++;
      if (lang === fileLang) problems.ask();
    });
    const onFocus = () => {
      if (repo) refreshList();
    };
    const onVis = () => {
      if (document.visibilityState === "visible") {
        onFocus();
        problems.ask(); // nothing is asked while the window is hidden
      } else savePlaces();
    };
    const onLeave = () => void savePlaces();
    window.addEventListener("blur", onLeave);
    window.addEventListener("pagehide", onLeave);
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
      screenSet = await backend.screen().catch(() => screenSet);
      drawSize();
      loadRecent();
      inlays = await backend.inlays().catch(() => inlays);
      viewSet = await backend.view().catch(() => viewSet);
      chatSet = await backend.chatPanel().catch(() => chatSet);
      const cur = info.initialRepo ? null : await backend.currentRepo();
      // a folder that was picked meanwhile is not pushed out
      if (repoSeq === 0) {
        if (info.initialRepo || cur) await openRepo(cur?.path ?? info.initialRepo);
        else if (info.reopen) {
          reopening = info.reopen;
          await openRepo(info.reopen);
          reopening = "";
        }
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
      offMenu();
      offProblems();
      clearTimeout(placesTimer);
      clearTimeout(sizeTimer);
      window.removeEventListener("blur", onLeave);
      window.removeEventListener("pagehide", onLeave);
      window.removeEventListener("focus", onFocus);
      document.removeEventListener("visibilitychange", onVis);
      window.removeEventListener("focus", onActive);
      window.removeEventListener("blur", onInactive);
      window.removeEventListener("resize", onResize);
    };
  });
</script>

<svelte:window onkeydowncapture={onkey} {onfocusin} />

<div class={["app", { "no-sidebar": !sidebar || !repo, "with-titlebar": backend.titleBar, "with-chat": chatOpen }]} bind:this={root}
  style:--chat-width={`${chatSet.width}px`}>
  <!-- the title band (real window only) -->
  {#if backend.titleBar}
    <div class="titlebar-row">
      <TitleBar repo={repo?.name ?? ""} path={nameOf(file)} {fullscreen} active={windowActive}
        onzoom={() => backend.toggleMaximise()} ondrag={() => backend.dragWindow()} />
    </div>
  {/if}

  <!-- the side panel: the tree, or the inbox over it -->
  {#if repo}
    <aside class="side" aria-hidden={!sidebar}>
      <header>
        {#if changes.open}
          <span class="tabs" role="tablist" title={dotted(repo.path)}>
            <button class="tab" role="tab" aria-selected="false" title="파일 트리 (⌘1)" onclick={showTree}>파일</button>
            <button class="tab on" role="tab" aria-selected="true" title={changes.range ? "커밋이 바꾼 것 (⌘0)" : "변경함 (⌘0)"} onclick={() => inboxRef?.focus()} data-testid="change-tab">{changes.range ? "커밋" : "변경"}{changes.counts.unread ? ` ${changes.counts.unread}` : ""}</button>
          </span>
        {:else}
          <span class="repo" title={dotted(repo.path)}>{dotted(repo.name)}</span>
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
            <FileTree bind:this={tree} files={listing.files} current={file && !file.outside ? file.path : null}
              onopen={(p) => openFile(p, { via: "browse" })} onkeep={(p) => openFile(p, { via: "name" })}
              oncontext={(path, dir, x, y) => (treeMenu = { x, y, path, dir })} />
          {/if}
        {:else if listError}
          <p class="note error">목록을 얻지 못했습니다: {dotted(listError)}</p>
        {:else}
          <p class="note"><span class="spin"></span> 목록을 얻는 중…</p>
        {/if}
      </div>
    </aside>
  {/if}

  <!-- the code, what covers it, and what opens under it -->
  <main class="main" bind:clientWidth={mainWidth} style:--side-w={`${sideWidth}px`}
    style:--bottom={relations.ownHeight ? `${relations.ownHeight}px` : relations.pic || panel || searchOpen || problemsOpen ? "36%" : "0px"}>
    <div class={["primary", { "with-tabs": tabs.list.length > 1 }]}>
      {#if tabs.list.length > 1}
        <!-- under the change pane the file of the tab in front is not in sight -->
        <TabStrip tabs={tabs.list} active={pane ? "" : tabs.active} missing={gone} library={(p) => sources.get(p)?.label ?? ""}
          onpick={showTab} onkeep={(p) => { tabs.keep(p); placesLater(); }} onclose={closeTab} />
      {/if}
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div class={["code", { hidden: !file || file.kind !== "text" }]} onkeyup={placesLater} onmouseup={placesLater}>
        {#if showTrustBand && trustInfo}
          <TrustBand info={trustInfo} ontrust={() => setTrust(true)} ondismiss={() => (trustDismissed = true)} />
        {/if}
        {#if file?.outside}
          <div class="banner" data-testid="outside-band">저장소 밖 · <b>{dotted(file.outside.label)}</b> · {dotted(file.outside.rel)} <span class="dim">읽기만 합니다. 사용처 수, 작성자, 관계 그림, 대화에는 들지 않습니다.</span></div>
        {/if}
        {#if file?.invalidUtf8}
          <div class="banner warn">UTF-8이 아닌 바이트 {file.invalidBytes}개를 대체 문자(�)로 바꿔 보여 줍니다.</div>
        {/if}
        <div class="editor">
          <CodeView bind:this={code} onlanguage={(n) => (langName = n)}
            onviewport={onViewport} onuses={(at) => showList("references", at, "main")}
            {linkAsk} onlink={(to, side) => jumpTo(to, true, undefined, { side })}
            hoverAsk={backend.hover} namesAsk={backend.highlights} onnames={(t) => (names = t)} onsay={say}
            onnavclick={(at, side) => goDefinition(at, true, "main", side)}
            onselect={(s) => { selected = s; placesLater(); }}
            oncontext={(at, x, y) => (menu = { x, y, at, from: "main" })} />
        </div>
      </div>
      <div class="note-wrap">
        {#if file?.image && !fileError}
          <ImageView bind:this={picture} path={file.path} hash={file.hash || String(file.modTime)} read={backend.readImage} />
        {:else}
          <FileNote appName={info.name} repo={!!repo} {repoError} {lastGone} {recent} {file} {fileError} {loadingPath} opening={coming.at(-1)?.path === reopening ? reopening : ""}
            onpickrepo={pickRepo} onopenrepo={openRepo} />
        {/if}
      </div>
      {#if pane}
        <div class="change-pane">
          <ChangePane bind:this={paneRef} entry={pane.entry} shown={pane.t === "row" ? pane.shown : null} lineHeight={drawn?.lineHeight ?? 23}
            since={changes.since} fromBase={changes.fromBase} commits={!!changes.range} {reasons} {asker} set={changes.set} onreasons={toggleReasons} onask={() => asker.press()} ontest={openTest} onturn={() => changes.turn()}
            onmark={() => changes.markCurrent()} onopen={openChange} onclose={hidePane} />
        </div>
      {/if}
    </div>
    {#if sideOpen && repo}
      <div class={["side-view", { away: !sideShown }]}>
        <SidePane bind:this={sideRef} read={readAny} readImage={backend.readImage} watch={backend.watchSide} view={viewSet} shown={sideShown}
          {linkAsk} hoverAsk={backend.hover} namesAsk={backend.highlights} onsay={say}
          onnavclick={(at, side) => goDefinition(at, true, "side", side)} onlink={(to, side) => jumpTo(to, true, undefined, { side })}
          oncontext={(at, x, y) => (menu = { x, y, at, from: "side" })}
          onfile={onSideFile} onmoved={(m) => { sideAt = m; placesLater(); }}
          onresize={(dx) => (sideShare = Math.min(1, Math.max(0, (sideWidth + dx) / mainWidth)))} onclose={closeSide} />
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
            <span class="dim">{dotted(relations.pic.pending?.note ?? "")}</span>
            {#if relations.pic.pending?.note.startsWith("색인")}<span class="spin"></span>{/if}
            <span class="grow"></span>
            <button class="icon" onclick={() => relations.close()}>닫기</button>
          </div>
        {/if}
      </div>
    {:else if panel}
      <div class="bottom">
        <LocationList bind:this={list} title={panel.title} what={panel.what} subject={panel.subject} answer={panel.answer} stale={panel.stale}
          showLimit={panel.kind !== "definition"} lang={panel.lang}
          onopen={async (l) => { await jumpTo(l, false, undefined, { side: panel?.side }); list?.focus(); }} onclose={closePanel} />
      </div>
    {:else if searchOpen && repo}
      <div class="bottom">
        <SearchPanel bind:this={searchRef} {backend} initial={searchInit} onopen={openFound} onclose={closeSearch} />
      </div>
    {:else if problemsOpen && repo}
      <div class="bottom">
        <ProblemList bind:this={problemsRef} path={file?.kind === "text" && !file.outside ? file.path : ""} lang={file?.outside ? "" : fileLang} answer={problemAnswer} version={problemsVersion}
          folder={backend.folderProblems} check={backend.checkNow} onopen={async (l) => { await jumpTo(l, false); problemsRef?.focus(); }} onclose={closeProblems} />
      </div>
    {/if}
  </main>

  <!-- the conversation -->
  {#if chatOpen}
    <aside class="talk">
      <ChatPanel bind:this={chatRef} {backend} {chat} context={chatContext} kept={chatFile?.outside ? NOT_TOLD : ""} noticed={chatSet.noticed}
        onnoticed={() => keepChat({ noticed: true })} onclose={() => toggleChat(false)}
        onresize={(dx, done) => keepChat({ width: Math.round(Math.min(Math.max(280, chatSet.width + dx), Math.max(280, root.clientWidth * 0.6))) }, done)} />
    </aside>
  {/if}

  <StatusBar {canBack} {canForward} onback={() => goTo(-1)} onforward={() => goTo(1)}
    {file} {crumbs} onjump={(to) => jumpTo(to)} {langName} {names} problems={said} beside={sideShown} onproblems={showProblems}
    view={viewSet} onview={(k) => setView({ ...viewSet, [k]: !viewSet[k] })} {inlays} oninlay={toggleInlay} {authorNote}
    repo={!!repo} lang={fileLang} server={curLang} trust={trustInfo} onlang={() => (langDetail = !langDetail)}
    {listing} listingLoading={listing_loading} {font} fontFile={typo?.font.file ?? ""} />

  <!-- notices -->
  {#if font?.fallback && !fontNoticeHidden}
    <div class="toast warn" role="alert">
      기준 글꼴 「{dotted(typo?.font.wanted ?? "")}」을 찾지 못해 {dotted(font.label)}로 대신 보여 줍니다. 글자 수치가 PyCharm과 다릅니다.
      <button class="icon" onclick={() => (fontNoticeHidden = true)}>닫기</button>
    </div>
  {/if}
  {#if info.settingsError}
    <div class="toast warn bottom2" role="alert">설정 파일 문제로 기본값을 씁니다: {dotted(info.settingsError)}</div>
  {/if}

  {#if langDetail && repo}
    <LangDetail lang={fileLang} server={curLang} trusted={!!trustInfo?.trusted} ontrust={setTrust} onclose={() => (langDetail = false)} />
  {/if}
  {#if notice}
    <div class={["toast", "notice", { "over-settings": settingsOpen }]} role="status" data-testid="notice">{dotted(notice)}</div>
  {/if}

  <!-- over everything: pickers and menus -->
  {#if picker && repo}
    <SymbolPicker bind:this={pickerRef} mode={picker} outline={outlineAnswer} line={outlineLine} search={(q) => backend.symbols(q)}
      onpick={pickSymbol} onclose={closePicker} />
  {/if}
  {#if menu}
    <ContextMenu x={menu.x} y={menu.y} items={menuItems(menu.at, menu.from)} onclose={() => (menu = null)} />
  {/if}
  {#if treeMenu}
    <ContextMenu x={treeMenu.x} y={treeMenu.y} onclose={() => (treeMenu = null)} items={treeItems(treeMenu)} />
  {/if}

  {#if quick}
    {#key quick}
      <QuickOpen items={quick.kind === "recent" ? quick.items : prepared} listing={quick.kind === "recent" || listing ? "" : listError ? "파일 목록을 얻지 못했습니다" : "파일 목록을 얻는 중입니다"} start={quick.start} initial={quick.kind === "goto" ? ":" : ""} lines={quick.lines}
        placeholder={quick.kind === "recent" ? "최근에 본 파일" : "파일 이름으로 찾기"} onpick={pickFromQuick} online={lineFromQuick} onclose={closeQuick} />
    {/key}
  {/if}
  {#if settingsOpen && drawn && typo}
    <SettingsSheet size={drawn.fontSize} baseSize={typo.profile.fontSize} onsize={setSize} {inlays} oninlay={toggleInlay} view={viewSet} onview={setView}
      reopen={screenSet.reopen} onreopen={setReopen} {typo} {font} lineHeight={drawn.lineHeight} {langs} info={backend.settingsInfo} oncopy={backend.copySettingsPath}
      onclose={closeSettings} />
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
  /* The main pane and the one beside it. Each is a layer of its own: the
     minimap and the rows on top of the code have high ones within. */
  .primary {
    position: absolute;
    inset: 0 var(--side-w) 0 0;
    isolation: isolate;
  }
  .side-view {
    position: absolute;
    inset: 0 0 var(--bottom) auto;
    width: var(--side-w);
    isolation: isolate;
  }
  .side-view.away {
    width: 320px;
    visibility: hidden;
  }
  .code {
    position: absolute;
    inset: 0 0 var(--bottom);
    display: flex;
    flex-direction: column;
    isolation: isolate;
  }
  .with-tabs > .code,
  .with-tabs > .note-wrap,
  .with-tabs > .change-pane {
    top: 28px;
  }
  .code.hidden {
    visibility: hidden;
  }
  .note-wrap {
    position: absolute;
    inset: 0 0 var(--bottom);
    pointer-events: none;
  }
  .note-wrap > :global(*) {
    pointer-events: auto;
  }
  .change-pane {
    position: absolute;
    inset: 0 0 var(--bottom);
    z-index: 1;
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
  /* What is said of a setting is said over the settings (SettingsSheet.svelte: 10). */
  .toast.notice.over-settings {
    z-index: 11;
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
  .banner {
    background: #2c3040;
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

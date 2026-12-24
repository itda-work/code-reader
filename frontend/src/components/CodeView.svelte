<script lang="ts">
  // Holds one CodeMirror view. The editor stays mounted; the parent shows
  // panels over it for states without text. There can be two of these, side by
  // side: what one keeps belongs to it (the counters of the size tests, which
  // every view adds to, are the only things shared).
  import { onDestroy, onMount } from "svelte";
  import { EditorView } from "@codemirror/view";
  import type {
    FileData, HighlightAnswer, Hint, HoverAnswer, LastAuthor, PlaceFile, ProblemAnswer, ViewSettings,
  } from "../lib/bridge/types";
  import { hasLineOver, isProseFile } from "../lib/prose";
  import { DocLinks, type LinkAsk } from "../lib/doclinks";
  import { setPeek, type PeekHost } from "../lib/cm/peek";
  import { stickyCover } from "../lib/cm/sticky";
  import type { Location } from "../lib/bridge/types";
  import { eagerLanguage, languageFor } from "../lib/cm/langs";
  import {
    finding, foldsOf, goBack, inSight, language, lettersChanged, lineCol, makeState, makeView, offsetOf, openFind, parseShown, replaceDoc, reveal, scrollToLine,
    setAids, showLines, topLine, type Aids,
  } from "../lib/cm/editor";
  import { HoverBox } from "../lib/cm/hover";
  import { setProblems as markProblems } from "../lib/cm/marks";
  import { byHand, type Picked } from "../lib/cm/target";
  import { SameNames } from "../lib/cm/names";
  import { langOf, type Spot } from "../lib/nav";
  import type { Shown } from "../lib/inlays";
  import { lineEnds, setLineEnds, setMarks } from "../lib/cm/overlays";

  interface Props {
    onlanguage?: (name: string) => void;
    /** ⌘-click on the code, at a document position; side: with ⌥ (open it in the side pane). */
    onnavclick?: (at: Spot, side: boolean) => void;
    /** Right-click on the code. */
    oncontext?: (at: Spot, x: number, y: number) => void;
    /** Lines first..last are on screen (after scrolling settles, a new file, new text), and over them the first lines of the scopes one is in. */
    onviewport?: (first: number, last: number, stuck: number[]) => void;
    /** A use count at the end of a line was clicked: the declaration's name is at `at`. */
    onuses?: (at: Spot) => void;
    /** A link in a doc comment or in the hover box was clicked; its place can be opened (canOpen), also outside the folder. side: with ⌥⌘. */
    onlink?: (to: Location, side: boolean) => void;
    /** Asks where a code link in a doc comment goes. */
    linkAsk?: LinkAsk;
    /** The selection changed (null: nothing is selected). */
    onselect?: (s: Picked | null) => void;
    /** Asks what the name at a place is (Backend.hover); null: nobody to ask. */
    hoverAsk?: (path: string, line: number, col: number) => Promise<HoverAnswer | null>;
    /** Asks where else the name at a place is (Backend.highlights). */
    namesAsk?: (path: string, line: number, col: number) => Promise<HighlightAnswer | null>;
    /** What the status bar says of the other places of the name, "" for none. */
    onnames?: (text: string) => void;
    /** Why the hover box asked for by key does not open. */
    onsay?: (msg: string) => void;
  }
  let {
    onlanguage, onnavclick, oncontext, onviewport, onuses, onlink, linkAsk, onselect, hoverAsk, namesAsk, onnames, onsay,
  }: Props = $props();
  const watchSelection = EditorView.updateListener.of((u) => {
    if (u.selectionSet || u.docChanged) tellSelection();
    if (u.heightChanged || u.viewportChanged) viewportMoved();
  });
  let toldSelection = "";
  function tellSelection() {
    if (!view) return;
    const s = view.state.selection.main;
    const a = lineCol(view, s.from), b = lineCol(view, s.to);
    const now = s.empty ? null : { from: a.line, fromCol: a.col, to: b.line, toCol: b.col, hand: view.state.field(byHand) };
    const said = JSON.stringify(now);
    if (said === toldSelection) return;
    toldSelection = said;
    onselect?.(now);
  }
  const names = new SameNames({
    ask: async (at) => (namesAsk ? namesAsk(shownPath, at.line, at.col) : null),
    on: () => aidsOn.sameName && !!shownPath,
    lang: () => langOf(shownPath),
    prose: () => isProseFile(shownPath),
    hash: () => shownHash,
    say: (text) => onnames?.(text),
  });
  const hover = new HoverBox({
    ask: async (at) => (hoverAsk ? hoverAsk(shownPath, at.line, at.col) : null),
    open: (to, side) => onlink?.(to, side),
    on: () => aidsOn.hover && !!shownPath,
    lang: () => langOf(shownPath),
    tool: () => found?.tool ?? "",
  });
  const links = new DocLinks();
  $effect(() => {
    links.ask = linkAsk ?? null;
  });

  let viewTimer: ReturnType<typeof setTimeout> | undefined;
  let toldView = "";
  /** Tell the parent what is on screen, once scrolling pauses. unlessTold: only when it is not what was told last. */
  function viewportLater(ms = 80, unlessTold = false) {
    clearTimeout(viewTimer);
    viewTimer = setTimeout(() => {
      viewTimer = undefined;
      const r = visibleLines();
      if (!r) return;
      const stuck = stuckLines(), now = JSON.stringify([r, stuck]);
      if (unlessTold && now === toldView) return;
      toldView = now;
      onviewport?.(r.first, r.last, stuck);
    }, ms);
  }
  /**
   * Something opened, closed or was laid out, maybe without scrolling. Who is
   * told may ask and draw, which can come back here: so the same is not told
   * twice, and what is to be told already is not put off.
   */
  function viewportMoved() {
    if (viewTimer === undefined) viewportLater(80, true);
  }

  let host: HTMLDivElement;
  /**
   * The line that was just put at the top. Until it is drawn there, the screen
   * would still answer with the line before (a tab left at once kept line 1).
   */
  let aimed: number | null = null;
  function aim(line: number) {
    aimed = Math.max(1, Math.min(line, view!.state.doc.lines));
    const mine = aimed;
    // the first frame scrolls, the second one stands
    requestAnimationFrame(() => requestAnimationFrame(() => aimed === mine && (aimed = null)));
  }
  const topNow = () => (view ? (aimed ?? topLine(view)) : 1);
  /** Which reading aids are on (app settings). */
  let aidsOn: ViewSettings = { wrap: true, minimap: true, docTypeset: true, hover: true, sameName: true, problems: "auto" };
  const docLang = (path: string) => /\.(rs|py|pyi|pyw)$/i.test(path);
  const aidsFor = (path: string, text: string): Aids => ({
    wrap: aidsOn.wrap && isProseFile(path) && !hasLineOver(text), minimap: aidsOn.minimap, doc: aidsOn.docTypeset && docLang(path),
  });
  let view: EditorView | null = null;
  let shownPath = "";
  /** hash of the shown text (FileData.hash) */
  let shownHash = "";
  let seq = 0;
  let found: ProblemAnswer | null = null;

  function spotAt(x: number, y: number): Spot | null {
    if (!view) return null;
    const pos = view.posAtCoords({ x, y });
    return pos == null ? null : lineCol(view, pos);
  }

  onMount(() => {
    view = makeView(host);
    links.view = names.view = view;
    const dom = view.contentDOM;
    view.scrollDOM.addEventListener("scroll", () => viewportLater(), { passive: true });
    const sized = new ResizeObserver(() => viewportLater());
    sized.observe(view.scrollDOM);
    dom.addEventListener("mousedown", (e) => {
      if ((e.target as HTMLElement).closest(".cm-peek-wrap")) return; // the peek handles its own clicks
      if (e.button === 0) {
        const to = DocLinks.target(e.target as HTMLElement);
        if (to) {
          e.preventDefault();
          onlink?.(to, e.metaKey && e.altKey);
          return;
        }
      }
      const uses = (e.target as HTMLElement).closest<HTMLElement>(".cm-inlay-uses");
      if (uses && e.button === 0) {
        e.preventDefault();
        onuses?.({ line: Number(uses.dataset.line), col: Number(uses.dataset.col) });
        return;
      }
      if (e.button !== 0 || !e.metaKey) return;
      const at = spotAt(e.clientX, e.clientY);
      if (!at) return;
      e.preventDefault();
      onnavclick?.(at, e.altKey);
    });
    dom.addEventListener("blur", () => setTimeout(dropStaleSelection, 0));
    dom.addEventListener("contextmenu", (e) => {
      if ((e.target as HTMLElement).closest(".cm-doc-block, .cm-peek-wrap")) return; // prose and the peek: the page's own menu (copy)
      const at = spotAt(e.clientX, e.clientY);
      if (!at || !view) return;
      e.preventDefault();
      // the menu acts on the clicked place, or on the selection it is in
      const off = offsetOf(view, at.line, at.col);
      const sel = view.state.selection.main;
      if (sel.empty || off < sel.from || off > sel.to) view.dispatch({ selection: { anchor: off } });
      oncontext?.(at, e.clientX, e.clientY);
    });
    const command = (e: KeyboardEvent | MouseEvent) => view?.dom.classList.toggle("cm-nav-hover", e.metaKey);
    window.addEventListener("keydown", command);
    window.addEventListener("keyup", command);
    dom.addEventListener("mousemove", command);
    return () => {
      window.removeEventListener("keydown", command);
      window.removeEventListener("keyup", command);
      sized.disconnect();
    };
  });
  onDestroy(() => {
    seq++; // a language still loading finds no view any more
    clearTimeout(viewTimer);
    names.stop();
    links.view = names.view = null;
    const v = view;
    view = null;
    v?.destroy();
  });

  /**
   * The page's selection can stay inside the code after focus went elsewhere
   * (the relation picture takes focus with focus()). The code is read-only,
   * and for such an editor CodeMirror reads any page selection inside it as
   * the reader's own, focused or not. So when the code is redrawn later (a
   * jump's mark, line-end hints, new text), WebKit moves that stale selection
   * (to the end of a line or of the text) and the caret jumps there. Review 1
   * dropped it before drawing a file anew; review 2 found the same with a
   * jump inside the shown file, so it is dropped once focus has left the
   * code, whatever is drawn next. Not when the window itself lost focus: the
   * code keeps focus then.
   */
  function dropStaleSelection() {
    // activeElement, not view.hasFocus: hasFocus is also false while the
    // window is in the background
    if (!view || document.activeElement === view.contentDOM) return;
    const sel = document.getSelection();
    if (sel && sel.rangeCount && view.contentDOM.contains(sel.anchorNode)) sel.removeAllRanges();
  }

  /**
   * Show a text file and put `line` at the top. With `place` (where it was
   * read before) its folds and its selection come back too, unless the text
   * is another one by now.
   */
  export function show(file: FileData, line?: number, place?: PlaceFile) {
    if (!view) return;
    const my = ++seq;
    hover.close(view);
    shownPath = file.path;
    shownHash = file.hash;
    const eager = eagerLanguage(file.path);
    newText();
    names.reset();
    links.reset(file.path, false); // the new state draws its blocks anew
    view.setState(makeState(file.content, eager?.support ?? null, aidsFor(file.path, file.content), links, [watchSelection, names.extension, hover.extension]));
    const top = line ?? place?.line ?? 1;
    if (place && place.hash && place.hash === file.hash) {
      goBack(view, top, place.folds, offsetOf(view, ...place.anchor), offsetOf(view, ...place.head));
    } else scrollToLine(view, top);
    aim(top);
    parseShown(view);
    markFound();
    tellSelection();
    onlanguage?.(eager?.name ?? "");
    if (!eager) {
      languageFor(file.path).then((pick) => {
        if (my !== seq || !view) return;
        onlanguage?.(pick.name);
        if (!pick.support) return;
        view.dispatch({ effects: language.reconfigure(pick.support) });
        parseShown(view);
      });
    }
    viewportLater(0);
  }

  /** Same file, same text: put `line` at the top, keeping everything drawn. */
  export function moveTo(line: number) {
    if (!view || !shownPath) return;
    scrollToLine(view, line);
    aim(line);
    parseShown(view);
    viewportLater(0);
  }

  /** Same file, new content from disk: keep the reading line. */
  export function reload(file: FileData) {
    if (!view || file.path !== shownPath) return show(file);
    if (view.state.doc.toString() !== file.content) newText();
    shownHash = file.hash;
    replaceDoc(view, file.content);
    markFound();
    links.reset();
    viewportLater(0);
  }

  /** Switch reading aids; the line at the top stays where it is. */
  export function setView(v: ViewSettings) {
    const was = aidsOn;
    aidsOn = { ...v };
    if (!view || !shownPath) return;
    if (was.sameName !== v.sameName) names.refresh();
    if (!v.hover) hover.close(view);
    view.dispatch({ effects: setAids(aidsFor(shownPath, view.state.doc.toString())) });
    viewportLater(0);
  }

  let peekHost: PeekHost | null = null;

  /** Open a peek under 1-based line (one at a time); the line and what is above it stay. */
  export function openPeek(line: number, host: PeekHost) {
    if (!view) return;
    const s = view.scrollDOM;
    const gutter = view.dom.querySelector<HTMLElement>(".cm-gutters")?.offsetWidth ?? 0;
    host.dom.style.maxWidth = `${Math.max(240, s.clientWidth - gutter - 28)}px`;
    peekHost = host;
    // The peek opens under the caret line, and that line and those above stay
    // where they are. If the caret line is not on screen (scrolled past
    // since the caret was put there), bring it to the top first, so the
    // peek opens where the reader sees it instead of pushing the screen.
    // (the top is under the sticky rows that would hold that line)
    const b = view.lineBlockAt(view.state.doc.line(line).from);
    const cover = stickyCover(view, line);
    const top = s.scrollTop - view.documentPadding.top;
    const shown = b.top >= top + cover - 1 && b.bottom <= top + s.clientHeight + 1;
    view.dispatch({
      effects: shown ? setPeek.of({ line, host }) : [setPeek.of({ line, host }), EditorView.scrollIntoView(b.from, { y: "start", yMargin: cover })],
    });
  }

  export function closePeek() {
    if (!view || !peekHost) return;
    peekHost = null;
    view.dispatch({ effects: setPeek.of(null) });
  }

  /** Ask again where the code links in doc comments go, and for the same name (trust or the server's state changed). */
  export function refreshLinks() {
    links.reset();
    names.refresh();
  }

  export function linkStats() {
    return { asked: links.asked };
  }

  /** First and last line on screen (1-based). */
  export function visibleLines(): { first: number; last: number } | null {
    if (!view || !shownPath) return null;
    const s = view.scrollDOM.getBoundingClientRect();
    const top = s.top - view.documentTop;
    const doc = view.state.doc;
    // a pixel in, at both ends: a line that ends where the screen begins is not seen
    const first = doc.lineAt(view.lineBlockAtHeight(Math.max(0, top + 1)).from).number;
    const last = doc.lineAt(view.lineBlockAtHeight(Math.max(0, top + s.height - 1)).from).number;
    return { first, last };
  }

  /** The lines that the sticky scope rows show. */
  export function stuckLines(): number[] {
    return view ? [...view.dom.querySelectorAll<HTMLElement>(".cm-sticky-row")].map((e) => Number(e.dataset.line)) : [];
  }

  /** The line one is reading: the first one below the sticky scope rows. */
  export function readingLine(): number {
    if (!view) return 1;
    const rows = view.dom.querySelectorAll(".cm-sticky-row").length;
    const n = topLine(view) + rows;
    return Math.min(n, view.state.doc.lines);
  }

  // What line ends show now. Counts and types come together, authors on their
  // own; whichever comes is drawn with what the other gave for this text.
  const nothing = () => ({ counts: new Map<string, number>(), short: new Map<string, string>(), hints: [] as Hint[], authors: [] as LastAuthor[] });
  let drawn = nothing();
  function newText() {
    drawn = nothing();
  }
  function ends(v: EditorView) {
    const doc = v.state.doc;
    return setLineEnds.of(lineEnds(drawn.counts, drawn.hints, (n) => (n >= 1 && n <= doc.lines ? doc.line(n).text : ""), drawn.authors, drawn.short));
  }

  /** Draw counts, inferred types and marks (each list replaces the one before). */
  export function paint(shown: Shown, on: { counts: boolean; types: boolean }) {
    if (!view) return;
    drawn = { ...drawn, counts: on.counts ? shown.counts : new Map(), short: shown.short, hints: on.types ? shown.hints : [] };
    view.dispatch({ effects: [ends(view), setMarks.of(shown.marks)] });
  }

  /** Draw last authors, leaving everything else as it is. */
  export function paintAuthors(authors: LastAuthor[]) {
    if (!view || (!authors.length && !drawn.authors.length)) return;
    drawn = { ...drawn, authors };
    view.dispatch({ effects: ends(view) });
  }

  export function clear() {
    if (!view) return;
    seq++;
    hover.close(view);
    shownPath = shownHash = "";
    aimed = null;
    peekHost = null;
    newText();
    names.reset();
    links.reset("", false);
    view.setState(makeState("", null));
    tellSelection();
  }

  /** Select the whole line of a place, unless something is selected already. */
  export function selectLineAt(at: Spot) {
    if (!view || !view.state.selection.main.empty) return;
    const l = view.state.doc.lineAt(offsetOf(view, at.line, at.col));
    view.dispatch({ selection: { anchor: l.from, head: l.to }, userEvent: "select" });
  }

  export function currentLine(): number {
    return topNow();
  }

  /** Where the selection's head is (the place ⌘B and friends ask about). */
  export function caret(): Spot | null {
    if (!view) return null;
    return lineCol(view, view.state.selection.main.head);
  }

  /** Mark a range and bring it into view. */
  export function revealRange(start: Spot, end: Spot) {
    if (!view) return;
    const from = offsetOf(view, start.line, start.col);
    const to = Math.max(from, offsetOf(view, end.line, end.col));
    aimed = null;
    reveal(view, from, to);
    parseShown(view);
  }

  /** Whether 1-based lines first..last are on screen from end to end. */
  export function linesInSight(first: number, last: number): boolean {
    return !!view && !!shownPath && inSight(view, first, last);
  }

  /** Go to lines without selecting them (showLines in lib/cm/editor.ts). */
  export function goToLines(first: number, last: number, o: { paint: boolean; scroll: boolean; still?: boolean }) {
    if (!view) return;
    if (o.scroll) aimed = null;
    showLines(view, first, last, o);
    parseShown(view);
  }

  /** Put the caret at a place without scrolling (back/forward to a jump). */
  export function placeCaret(at: Spot) {
    if (!view) return;
    const from = offsetOf(view, at.line, at.col);
    view.dispatch({ selection: { anchor: from } });
  }

  /** Where the file is being read, null when no text is shown. */
  export function where(): PlaceFile | null {
    if (!view || !shownPath) return null;
    // of what only points the place is kept, not that it was selected
    const main = view.state.selection.main, s = view.state.field(byHand) ? main : { anchor: main.from, head: main.from };
    const at = (pos: number): [number, number] => {
      const l = lineCol(view!, pos);
      return [l.line, l.col];
    };
    return { path: shownPath, line: topNow(), anchor: at(s.anchor), head: at(s.head), folds: foldsOf(view.state), hash: shownHash };
  }

  /** The size of the letters changed (CSS variables): measure again, keeping the line at the top. */
  export function remeasure() {
    if (!view) return;
    hover.close(view);
    lettersChanged(view);
    viewportLater();
  }

  /** The answer of the ProblemController; null takes the marks off. */
  export function setProblems(a: ProblemAnswer | null) {
    found = a;
    markFound();
  }
  let marked = false;
  /** Draw them where they were found: not on a text that is another one by now. */
  function markFound() {
    if (!view) return;
    const items = found && shownPath && found.hash === shownHash ? found.items : [];
    if (items.length || marked) view.dispatch({ effects: markProblems.of(items) });
    marked = items.length > 0;
  }

  /** F1: the box for the place where the selection begins; says why when there is nothing to show. */
  export async function hoverHere() {
    if (!view || !shownPath) return;
    const why = await hover.here(view);
    if (why) onsay?.(why);
  }

  /** Close the hover box; true when one was open. */
  export function closeHover(): boolean {
    return !!view && hover.close(view);
  }

  /** The field to find in this file, or the hover box, is open. */
  export function busyOver(): boolean {
    return !!view && (finding(view) || hover.isOpen(view));
  }

  /** Where the selection begins. */
  export function selectionStart(): Spot | null {
    return view ? lineCol(view, view.state.selection.main.from) : null;
  }

  export function find() {
    if (view) openFind(view);
  }

  export function focus() {
    view?.contentDOM.focus();
  }

  export function editor(): EditorView | null {
    return view;
  }
</script>

<div class="host" bind:this={host}></div>

<style>
  .host {
    height: 100%;
    overflow: hidden;
  }
</style>

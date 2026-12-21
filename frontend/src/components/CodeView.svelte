<script lang="ts">
  // Holds the one CodeMirror view. The editor stays mounted; the parent shows
  // panels over it for states without text.
  import { onDestroy, onMount } from "svelte";
  import type { EditorView } from "@codemirror/view";
  import type { FileData } from "../lib/bridge/types";
  import { eagerLanguage, languageFor } from "../lib/cm/langs";
  import {
    clearTarget, language, lineCol, makeState, makeView, offsetOf, openFind, replaceDoc, reveal, scrollToLine, topLine,
  } from "../lib/cm/editor";
  import type { Spot } from "../lib/nav";
  import type { Shown } from "../lib/inlays";
  import { lineEnds, setLineEnds, setMarks } from "../lib/cm/overlays";

  interface Props {
    onlanguage?: (name: string) => void;
    /** ⌘-click on the code, at a document position. */
    onnavclick?: (at: Spot) => void;
    /** Right-click on the code. */
    oncontext?: (at: Spot, x: number, y: number) => void;
    /** Lines first..last are on screen (after scrolling settles, a new file, new text). */
    onviewport?: (first: number, last: number) => void;
    /** A use count at the end of a line was clicked: the declaration's name is at `at`. */
    onuses?: (at: Spot) => void;
  }
  let { onlanguage, onnavclick, oncontext, onviewport, onuses }: Props = $props();

  let viewTimer: ReturnType<typeof setTimeout> | undefined;
  /** Tell the parent what is on screen, once scrolling pauses. */
  function viewportLater(ms = 80) {
    clearTimeout(viewTimer);
    viewTimer = setTimeout(() => {
      const r = visibleLines();
      if (r) onviewport?.(r.first, r.last);
    }, ms);
  }

  let host: HTMLDivElement;
  let view: EditorView | null = null;
  let shownPath = "";
  let seq = 0;

  function spotAt(x: number, y: number): Spot | null {
    if (!view) return null;
    const pos = view.posAtCoords({ x, y });
    return pos == null ? null : lineCol(view, pos);
  }

  onMount(() => {
    view = makeView(host);
    const dom = view.contentDOM;
    view.scrollDOM.addEventListener("scroll", () => viewportLater(), { passive: true });
    new ResizeObserver(() => viewportLater()).observe(view.scrollDOM);
    dom.addEventListener("mousedown", (e) => {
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
      onnavclick?.(at);
    });
    dom.addEventListener("blur", () => setTimeout(dropStaleSelection, 0));
    dom.addEventListener("contextmenu", (e) => {
      const at = spotAt(e.clientX, e.clientY);
      if (!at || !view) return;
      e.preventDefault();
      // the menu acts on the clicked place
      const off = offsetOf(view, at.line, at.col);
      view.dispatch({ selection: { anchor: off } });
      oncontext?.(at, e.clientX, e.clientY);
    });
    const hover = (e: KeyboardEvent | MouseEvent) => view?.dom.classList.toggle("cm-nav-hover", e.metaKey);
    window.addEventListener("keydown", hover);
    window.addEventListener("keyup", hover);
    dom.addEventListener("mousemove", hover);
  });
  onDestroy(() => {
    clearTimeout(viewTimer);
    view?.destroy();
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

  /** Show a text file and put `line` at the top. */
  export function show(file: FileData, line = 1) {
    if (!view) return;
    const my = ++seq;
    shownPath = file.path;
    const eager = eagerLanguage(file.path);
    view.setState(makeState(file.content, eager?.support ?? null));
    scrollToLine(view, line);
    onlanguage?.(eager?.name ?? "");
    if (!eager) {
      languageFor(file.path).then((pick) => {
        if (my !== seq || !view) return;
        onlanguage?.(pick.name);
        if (pick.support) view.dispatch({ effects: language.reconfigure(pick.support) });
      });
    }
    viewportLater(0);
  }

  /** Same file, same text: put `line` at the top, keeping everything drawn. */
  export function moveTo(line: number) {
    if (!view || !shownPath) return;
    scrollToLine(view, line);
    viewportLater(0);
  }

  /** Same file, new content from disk: keep the reading line. */
  export function reload(file: FileData) {
    if (!view || file.path !== shownPath) return show(file);
    replaceDoc(view, file.content);
    viewportLater(0);
  }

  /** First and last line on screen (1-based). */
  export function visibleLines(): { first: number; last: number } | null {
    if (!view || !shownPath) return null;
    const s = view.scrollDOM.getBoundingClientRect();
    const top = s.top - view.documentTop;
    const doc = view.state.doc;
    const first = doc.lineAt(view.lineBlockAtHeight(Math.max(0, top)).from).number;
    const last = doc.lineAt(view.lineBlockAtHeight(Math.max(0, top + s.height - 1)).from).number;
    return { first, last };
  }

  /** The line one is reading: the first one below the sticky scope rows. */
  export function readingLine(): number {
    if (!view) return 1;
    const rows = view.dom.querySelectorAll(".cm-sticky-row").length;
    const n = topLine(view) + rows;
    return Math.min(n, view.state.doc.lines);
  }

  /** Draw counts, inferred types and marks (each list replaces the one before). */
  export function paint(shown: Shown, on: { counts: boolean; types: boolean }) {
    if (!view) return;
    const doc = view.state.doc;
    const ends = lineEnds(on.counts ? shown.counts : new Map(), on.types ? shown.hints : [],
      (n) => (n >= 1 && n <= doc.lines ? doc.line(n).text : ""));
    view.dispatch({ effects: [setLineEnds.of(ends), setMarks.of(shown.marks)] });
  }

  export function clear() {
    if (!view) return;
    seq++;
    shownPath = "";
    view.setState(makeState("", null));
  }

  export function currentLine(): number {
    return view ? topLine(view) : 1;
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
    reveal(view, from, to);
  }

  /** Put the caret at a place without scrolling (back/forward to a jump). */
  export function placeCaret(at: Spot) {
    if (!view) return;
    const from = offsetOf(view, at.line, at.col);
    view.dispatch({ selection: { anchor: from } });
  }

  export function clearMark() {
    if (view) clearTarget(view);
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

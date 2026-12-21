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

  interface Props {
    onlanguage?: (name: string) => void;
    /** ⌘-click on the code, at a document position. */
    onnavclick?: (at: Spot) => void;
    /** Right-click on the code. */
    oncontext?: (at: Spot, x: number, y: number) => void;
  }
  let { onlanguage, onnavclick, oncontext }: Props = $props();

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
    dom.addEventListener("mousedown", (e) => {
      if (e.button !== 0 || !e.metaKey) return;
      const at = spotAt(e.clientX, e.clientY);
      if (!at) return;
      e.preventDefault();
      onnavclick?.(at);
    });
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
  onDestroy(() => view?.destroy());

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
  }

  /** Same file, new content from disk: keep the reading line. */
  export function reload(file: FileData) {
    if (!view || file.path !== shownPath) return show(file);
    replaceDoc(view, file.content);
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

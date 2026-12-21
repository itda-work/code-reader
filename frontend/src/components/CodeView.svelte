<script lang="ts">
  // Holds the one CodeMirror view. The editor stays mounted; the parent shows
  // panels over it for states without text.
  import { onDestroy, onMount } from "svelte";
  import type { EditorView } from "@codemirror/view";
  import type { FileData } from "../lib/bridge/types";
  import { eagerLanguage, languageFor } from "../lib/cm/langs";
  import { language, makeState, makeView, openFind, replaceDoc, scrollToLine, topLine } from "../lib/cm/editor";

  interface Props {
    onlanguage?: (name: string) => void;
  }
  let { onlanguage }: Props = $props();

  let host: HTMLDivElement;
  let view: EditorView | null = null;
  let shownPath = "";
  let seq = 0;

  onMount(() => {
    view = makeView(host);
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

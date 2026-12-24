<script lang="ts">
  // The pane at the right (⌘\): a file kept in sight while another is read, a
  // definition beside the code that uses it. It scrolls, folds, finds and goes
  // back on its own. Tabs, counts, authors, the outline and the minimap belong
  // to the main pane only, so no question is asked twice (App.svelte).
  import { onDestroy, tick } from "svelte";
  import type { FileData, HighlightAnswer, HoverAnswer, Location, PlaceFile, RepoImage, ViewSettings } from "../lib/bridge/types";
  import type { LinkAsk } from "../lib/doclinks";
  import type { Picked } from "../lib/cm/target";
  import { History } from "../lib/history";
  import { isOutside, placeOf, type Spot } from "../lib/nav";
  import { dotted } from "../lib/paint";
  import CodeView from "./CodeView.svelte";
  import FileNote from "./FileNote.svelte";
  import ImageView from "./ImageView.svelte";

  interface Props {
    read: (path: string) => Promise<FileData>;
    readImage: (path: string) => Promise<RepoImage>;
    /** tell of changes on disk of this file, "" for none */
    watch: (path: string, hash: string) => Promise<void>;
    view: ViewSettings;
    /** the pane is drawn (a narrow window hides it, with what it holds) */
    shown: boolean;
    linkAsk: LinkAsk;
    hoverAsk: (path: string, line: number, col: number) => Promise<HoverAnswer | null>;
    namesAsk: (path: string, line: number, col: number) => Promise<HighlightAnswer | null>;
    onnavclick: (at: Spot, side: boolean) => void;
    onlink: (to: Location, side: boolean) => void;
    oncontext: (at: Spot, x: number, y: number) => void;
    onsay: (msg: string) => void;
    /** another file, or other text of it */
    onfile: (f: FileData) => void;
    /** scrolled, or something else is selected: what the conversation is about, and where one is reading */
    onmoved: (s: { visible: { from: number; to: number } | null; stuck: number[]; selection: Picked | null }) => void;
    /** the left edge was dragged by dx px */
    onresize: (dx: number) => void;
    onclose: () => void;
  }
  let {
    read, readImage, watch, view, shown, linkAsk, hoverAsk, namesAsk, onnavclick, onlink, oncontext, onsay, onfile, onmoved, onresize, onclose,
  }: Props = $props();

  let file = $state<FileData | null>(null);
  let code: CodeView;
  let picture = $state<ImageView>();
  const history = new History(50);
  let canBack = $state(false);
  let canForward = $state(false);
  let seq = 0;
  let visible: { from: number; to: number } | null = null;
  let stuck: number[] = [];
  let selection: Picked | null = null;
  /** where the file was being read when it went from the disk */
  let left: PlaceFile | null = null;

  $effect(() => code.setView({ ...view, minimap: false }));
  onDestroy(() => {
    seq++;
    watch("", "").catch(() => {});
  });

  const line = () => (file?.kind === "text" ? code.currentLine() : undefined);
  const moved = () => onmoved({ visible, stuck, selection });
  function sync() {
    canBack = history.canBack;
    canForward = history.canForward;
  }

  /** Read a file and draw it; false: it could not be read (what is shown stays), or something else was asked for since. */
  async function load(path: string, at?: number, place?: PlaceFile): Promise<boolean> {
    const my = ++seq;
    let f: FileData;
    try {
      f = await read(path);
    } catch (e) {
      if (my === seq) onsay(`열지 못했습니다: ${(e as Error).message ?? e}`);
      return false;
    }
    if (my !== seq) return false;
    const same = file?.path === f.path && file.kind === "text" && f.kind === "text";
    if (!same) {
      visible = selection = null;
      stuck = [];
    }
    const changed = file?.hash !== f.hash;
    left = null;
    file = f;
    if (f.kind !== "text") code.clear();
    else if (!same) code.show(f, at, place);
    else {
      if (changed) code.reload(f);
      if (at !== undefined) code.moveTo(at);
    }
    watch(isOutside(path) ? "" : path, isOutside(path) ? "" : f.hash).catch(() => {});
    onfile(f);
    moved();
    return true;
  }

  /** Put a file here; without a line where it was last read. */
  export async function open(path: string, at?: number, place?: PlaceFile): Promise<boolean> {
    const from = line();
    if (!(await load(path, at, place))) return false;
    history.visit({ path, line: at ?? place?.line ?? 1 }, from);
    sync();
    return true;
  }

  /** Go to a place, here. */
  export async function jump(loc: Location, focusCode: boolean): Promise<boolean> {
    const path = placeOf(loc), from = line(), top = Math.max(1, loc.start.line - 6);
    if (!(file?.path === path && file.kind === "text") && !(await load(path, top))) return false;
    history.jump({ path, line: top, target: loc.start.line, col: loc.start.col }, from);
    sync();
    if (file?.kind === "text") code.revealRange(loc.start, loc.end);
    if (focusCode) focus();
    return true;
  }

  export async function step(by: 1 | -1) {
    const p = by > 0 ? history.forward(line()) : history.back(line());
    sync();
    if (!p || !(await load(p.path, p.line))) return;
    if (p.target !== undefined && file?.kind === "text") code.placeCaret({ line: p.target, col: p.col ?? 0 });
  }

  /** The files `gone` can not be read any more; false: nothing is left to show. */
  export async function forget(gone: (path: string) => boolean): Promise<boolean> {
    history.drop(gone);
    sync();
    if (!file || !gone(file.path)) return true;
    const p = history.current;
    return !!p && load(p.path, p.line);
  }

  /** The file changed on disk. */
  export async function changed(path: string) {
    if (file?.path !== path) return;
    const my = seq; // a file asked for meanwhile goes first
    const f = await read(path).catch(() => null);
    if (my !== seq || !f || file?.path !== path) return;
    const was = file;
    if (was.kind === "text") left = code.where();
    file = f;
    if (f.kind !== "text") code.clear();
    else if (was.kind === "text") code.reload(f);
    else code.show(f, left ? undefined : history.current?.line, left ?? undefined);
    onfile(f);
  }

  /** The code of this pane, for what is asked of either pane. */
  export const surface = () => code;
  export const image = () => picture;
  export function focus() {
    if (file?.kind === "text") code.focus();
    else if (picture) picture.focus();
    else box?.focus();
  }
  export const probe = () => ({ path: file?.path ?? null, kind: file?.kind ?? null, line: line() ?? null, canBack, canForward, shown });

  let box: HTMLElement;
  const name = $derived(file?.outside ? `저장소 밖 · ${file.outside.label} · ${file.outside.rel}` : file?.path ?? "");
  const cut = $derived(name.lastIndexOf("/") + 1);

  function grab(e: MouseEvent) {
    if (e.button !== 0) return;
    e.preventDefault();
    let from = e.clientX;
    const move = (m: MouseEvent) => {
      onresize(from - m.clientX);
      from = m.clientX;
    };
    const drop = () => {
      window.removeEventListener("mousemove", move);
      window.removeEventListener("mouseup", drop);
      tick().then(() => code?.remeasure());
    };
    window.addEventListener("mousemove", move);
    window.addEventListener("mouseup", drop);
  }
</script>

<section class="pane" aria-label="옆 면" tabindex="-1" bind:this={box} data-testid="side-pane">
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="edge" title="너비 바꾸기" data-testid="side-edge" onmousedown={grab}></div>
  <header>
    <button class="icon" disabled={!canBack} title="옆 면에서 뒤로 (⌘[)" onclick={() => step(-1)}>←</button>
    <button class="icon" disabled={!canForward} title="옆 면에서 앞으로 (⌘])" onclick={() => step(1)}>→</button>
    <span class="name" title={dotted(name)}><span class="dir">{dotted(name, 0, cut)}</span><span class="base">{dotted(name, cut)}</span></span>
    <span class="grow"></span>
    <button class="icon" title="옆 면 닫기 (⌘\)" onclick={onclose}>닫기</button>
  </header>
  {#if file?.invalidUtf8}
    <div class="banner">UTF-8이 아닌 바이트 {file.invalidBytes}개를 대체 문자(�)로 바꿔 보여 줍니다.</div>
  {/if}
  <div class="body">
    <div class={["editor", { hidden: file?.kind !== "text" }]}>
      <CodeView bind:this={code} {linkAsk} {hoverAsk} {namesAsk} {onsay} {onnavclick} {onlink} {oncontext}
        onviewport={(first, last, rows) => { visible = { from: first, to: last }; stuck = rows; moved(); }}
        onselect={(s) => { selection = s; moved(); }} />
    </div>
    {#if file?.image}
      <ImageView bind:this={picture} path={file.path} hash={file.hash || String(file.modTime)} read={readImage} />
    {:else if file && file.kind !== "text"}
      <FileNote appName="" repo={true} repoError="" recent={[]} {file} fileError="" loadingPath="" opening="" onpickrepo={() => {}} onopenrepo={() => {}} />
    {/if}
  </div>
</section>

<style>
  .pane {
    display: flex;
    flex-direction: column;
    height: 100%;
    background: var(--bg);
    border-left: 1px solid #44475a;
    outline: none;
  }
  .edge {
    position: absolute;
    left: -3px;
    top: 0;
    bottom: 0;
    width: 7px;
    cursor: col-resize;
    z-index: 300; /* over the code, whose rows on top have a layer of their own */
  }
  header {
    display: flex;
    align-items: center;
    gap: 2px;
    height: 28px;
    padding: 0 6px;
    font-size: 12px;
    white-space: nowrap;
    background: var(--panel);
    border-bottom: 1px solid var(--panel-border);
  }
  .name {
    display: flex;
    min-width: 0;
    margin-left: 6px;
  }
  .dir {
    flex-shrink: 1000;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: pre;
    color: var(--muted);
  }
  .base {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .grow {
    flex: 1;
  }
  .icon {
    flex: none;
    padding: 0 6px;
    font-size: 12px;
    line-height: 18px;
    background: none;
    border-color: transparent;
  }
  .icon:disabled {
    color: var(--dim);
  }
  .banner {
    padding: 4px 12px;
    font-size: 12px;
    color: var(--warn);
    background: #3b3226;
  }
  .body {
    position: relative;
    flex: 1;
    min-height: 0;
  }
  .editor {
    position: absolute;
    inset: 0;
  }
  .hidden {
    visibility: hidden;
  }
</style>

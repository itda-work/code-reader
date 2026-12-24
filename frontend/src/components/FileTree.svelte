<script lang="ts">
  // File tree. Only the rows in view are rendered, so tens of thousands of
  // files stay cheap. Keyboard: ↑↓ move, → open folder / step in, ← close /
  // step out, Enter or Space opens.
  import { tick } from "svelte";
  import { dotted } from "../lib/paint";
  import { ancestors, buildTree, visibleRows, type Row } from "../lib/tree";

  interface Props {
    files: string[];
    current: string | null;
    onopen: (path: string) => void;
    /** two presses: the file is to stay open */
    onkeep?: (path: string) => void;
    /** right click on a row (the screen's menu: the module picture) */
    oncontext?: (path: string, dir: boolean, x: number, y: number) => void;
  }
  let { files, current, onopen, onkeep, oncontext }: Props = $props();

  const ROW = 22;
  let open = $state(new Set<string>());
  let focused = $state(0);
  let scrollTop = $state(0);
  let height = $state(400);
  let el: HTMLDivElement;

  const tree = $derived(buildTree(files));
  const rows: Row[] = $derived(visibleRows(tree, open));
  const first = $derived(Math.max(0, Math.floor(scrollTop / ROW) - 10));
  const last = $derived(Math.min(rows.length, Math.ceil((scrollTop + height) / ROW) + 10));

  /** Open the folders above path (and path itself when openSelf: a folder) and bring its row into view. */
  export async function reveal(path: string, focus = false, openSelf = false) {
    const need = [...ancestors(path), ...(openSelf ? [path] : [])].filter((a) => !open.has(a));
    if (need.length) open = new Set([...open, ...need]);
    await tick();
    const i = rows.findIndex((r) => r.node.path === path);
    if (i < 0) return;
    focused = i;
    scrollInto(i);
    if (focus) el?.focus();
  }

  export function focus() {
    el?.focus();
  }

  function scrollInto(i: number) {
    if (!el) return;
    const top = i * ROW;
    if (top < el.scrollTop) el.scrollTop = top;
    else if (top + ROW > el.scrollTop + el.clientHeight) el.scrollTop = top + ROW - el.clientHeight;
  }

  function toggle(path: string) {
    const s = new Set(open);
    if (s.has(path)) s.delete(path);
    else s.add(path);
    open = s;
  }

  function activate(i: number) {
    const r = rows[i];
    if (!r) return;
    focused = i;
    if (r.node.dir) toggle(r.node.path);
    else onopen(r.node.path);
  }

  function onkey(e: KeyboardEvent) {
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    const r = rows[focused];
    switch (e.key) {
      case "ArrowDown":
        focused = Math.min(rows.length - 1, focused + 1);
        break;
      case "ArrowUp":
        focused = Math.max(0, focused - 1);
        break;
      case "Home":
        focused = 0;
        break;
      case "End":
        focused = rows.length - 1;
        break;
      case "PageDown":
        focused = Math.min(rows.length - 1, focused + Math.floor(height / ROW));
        break;
      case "PageUp":
        focused = Math.max(0, focused - Math.floor(height / ROW));
        break;
      case "ArrowRight":
        if (r?.node.dir) {
          if (!open.has(r.node.path)) toggle(r.node.path);
          else if (rows[focused + 1]?.depth === r.depth + 1) focused++;
        }
        break;
      case "ArrowLeft":
        if (r?.node.dir && open.has(r.node.path)) toggle(r.node.path);
        else if (r) {
          for (let i = focused - 1; i >= 0; i--) {
            if (rows[i].depth < r.depth) {
              focused = i;
              break;
            }
          }
        }
        break;
      case "Enter":
      case " ":
        activate(focused);
        break;
      default:
        return;
    }
    e.preventDefault();
    scrollInto(focused);
  }

  $effect(() => {
    if (focused >= rows.length) focused = Math.max(0, rows.length - 1);
  });
</script>

<div
  class="tree"
  role="tree"
  tabindex="0"
  aria-label="파일"
  bind:this={el}
  bind:clientHeight={height}
  onscroll={() => (scrollTop = el.scrollTop)}
  onkeydown={onkey}
>
  <div class="spacer" style:height="{rows.length * ROW}px">
    {#each rows.slice(first, last) as r, k (r.node.path)}
      <!-- keys are handled by the tree container (roving focus) -->
      <!-- svelte-ignore a11y_click_events_have_key_events -->
      <div
        class={["row", { dir: r.node.dir, current: !r.node.dir && r.node.path === current, focused: first + k === focused }]}
        role="treeitem"
        tabindex="-1"
        aria-selected={r.node.path === current}
        aria-expanded={r.node.dir ? open.has(r.node.path) : undefined}
        data-path={r.node.path}
        style:top="{(first + k) * ROW}px"
        style:padding-left="{8 + r.depth * 14}px"
        onmousedown={() => (focused = first + k)}
        onclick={() => activate(first + k)}
        ondblclick={() => r.node.dir || onkeep?.(r.node.path)}
        oncontextmenu={(e) => {
          if (!oncontext) return;
          e.preventDefault();
          focused = first + k;
          oncontext(r.node.path, r.node.dir, e.clientX, e.clientY);
        }}
      >
        <span class="twisty">{r.node.dir ? (open.has(r.node.path) ? "▾" : "▸") : ""}</span>
        <span class="name">{dotted(r.node.name)}</span>
      </div>
    {/each}
  </div>
</div>

<style>
  .tree {
    height: 100%;
    overflow: auto;
    outline: none;
    position: relative;
  }
  .spacer {
    position: relative;
    min-width: 100%;
  }
  .row {
    position: absolute;
    left: 0;
    right: 0;
    height: 22px;
    line-height: 22px;
    white-space: nowrap;
    padding-right: 8px;
    color: var(--fg);
  }
  .row.dir {
    color: var(--muted);
  }
  .row.current {
    background: var(--row-active);
    color: #fff;
  }
  .tree:focus .row.focused {
    background: var(--row-focus);
    box-shadow: inset 2px 0 0 var(--accent);
  }
  .twisty {
    display: inline-block;
    width: 14px;
    color: var(--dim);
    font-size: 11px;
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
  }
</style>

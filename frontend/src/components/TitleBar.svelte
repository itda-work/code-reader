<script lang="ts">
  // The band the app draws at the top of the real window. main.go hides the
  // system's title, so the web view starts at the window's top edge and macOS
  // draws only the close, minimise and zoom buttons over it, at the left.
  //
  //   height 32px: the buttons' centre is 16pt below the window top (measured
  //                on macOS 27 by the user)
  //   left 84px:   the buttons' place; nothing to read or press there
  //   the whole band drags the window (Wails' --wails-draggable); a double
  //   click zooms it and a second one puts it back
  //
  // In full screen the buttons are gone, so the band keeps only a small margin.
  import { dotted } from "../lib/paint";

  interface Props {
    repo: string;
    path: string; // "" when no file is open
    fullscreen: boolean;
    active: boolean; // the window is in front
    onzoom: () => void;
    /** the first press: the window follows the pointer */
    ondrag: () => void;
  }
  let { repo, path, fullscreen, active, onzoom, ondrag }: Props = $props();

  // Long titles lose their middle: the head shrinks with an ellipsis, the
  // file name stays.
  const slash = $derived(path.lastIndexOf("/"));
  const dir = $derived(slash >= 0 ? path.slice(0, slash + 1) : "");
  const base = $derived(slash >= 0 ? path.slice(slash + 1) : path);

  function down(e: MouseEvent) {
    // Wails starts a window drag at the first press (bridge/wails.ts) and leaves presses with
    // detail > 1 to the page, so the second press of a double click is ours.
    if (e.button === 0 && e.detail === 1) ondrag();
    if (e.button === 0 && e.detail === 2) {
      e.preventDefault();
      onzoom();
    }
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class={["titlebar", { fullscreen, inactive: !active }]} data-testid="titlebar" onmousedown={down}>
  <div class="buttons" aria-hidden="true"></div>
  <div class="title" data-testid="titlebar-title">
    {#if repo}
      <span class="head"><span class="repo">{dotted(repo)}</span>{#if path}<span class="dim">{" — " + dotted(dir)}</span>{/if}</span>{#if path}<span class="tail dim">{dotted(base)}</span>{/if}
    {/if}
  </div>
  <div class="buttons" aria-hidden="true"></div>
</div>

<style>
  .titlebar {
    --wails-draggable: drag;
    display: grid;
    grid-template-columns: 84px minmax(0, 1fr) 84px;
    align-items: center;
    height: 32px;
    background: var(--panel);
    border-bottom: 1px solid var(--panel-border);
    color: var(--fg);
    font-size: 13px;
    white-space: nowrap;
    cursor: default;
  }
  .titlebar.fullscreen {
    grid-template-columns: 12px minmax(0, 1fr) 12px;
  }
  .title {
    display: flex;
    justify-content: center;
    min-width: 0;
    overflow: hidden;
  }
  .head {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .tail {
    flex-shrink: 0;
  }
  .repo {
    font-weight: 600;
  }
  .head > span {
    unicode-bidi: isolate; /* what the folder is called does not turn what follows */
  }
  .dim {
    color: var(--muted);
  }
  .inactive .title,
  .inactive .dim {
    color: var(--dim);
  }
</style>

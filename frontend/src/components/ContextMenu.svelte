<script lang="ts">
  // The code surface's right-click menu.
  import { onMount } from "svelte";
  import type { MenuItem } from "../lib/nav";

  interface Props {
    x: number;
    y: number;
    items: MenuItem[];
    onclose: () => void;
  }
  let { x, y, items, onclose }: Props = $props();
  let box: HTMLDivElement;
  let sel = $state(0);

  onMount(() => box.focus());

  function run(i: number) {
    const it = items[i];
    if (!it || it.disabled) return;
    onclose();
    it.action();
  }

  function onkey(e: KeyboardEvent) {
    if (e.key === "ArrowDown") sel = (sel + 1) % items.length;
    else if (e.key === "ArrowUp") sel = (sel - 1 + items.length) % items.length;
    else if (e.key === "Enter") run(sel);
    else if (e.key === "Escape") onclose();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="backdrop" onmousedown={onclose} oncontextmenu={(e) => { e.preventDefault(); onclose(); }}>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <div class="menu" bind:this={box} tabindex="0" role="menu" style:left={`${x}px`} style:top={`${y}px`}
    onmousedown={(e) => e.stopPropagation()} onkeydown={onkey} data-testid="context-menu">
    {#each items as it, i}
      <!-- svelte-ignore a11y_click_events_have_key_events -->
      <div class={["item", { sel: i === sel, disabled: it.disabled }]} role="menuitem" tabindex="-1"
        onmousemove={() => (sel = i)} onclick={() => run(i)}>
        <span>{it.label}</span><kbd>{it.keys}</kbd>
      </div>
    {/each}
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 20;
  }
  .menu {
    position: fixed;
    min-width: 220px;
    padding: 4px;
    background: #2b2d3a;
    border: 1px solid #44475a;
    border-radius: 6px;
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.5);
    outline: none;
    font-size: 13px;
  }
  .item {
    display: flex;
    justify-content: space-between;
    gap: 24px;
    padding: 4px 10px;
    border-radius: 4px;
  }
  .item.sel {
    background: #3b4a6b;
  }
  .item.disabled {
    color: var(--dim);
  }
  kbd {
    border: none;
    color: var(--dim);
  }
</style>

<script lang="ts">
  // The tabs over the main pane (lib/tabs.svelte.ts). The passing tab is in
  // italics, a file that is gone from the disk is struck through.
  import { tick } from "svelte";
  import { isOutside } from "../lib/nav";
  import { dotted } from "../lib/paint";
  import type { Tab } from "../lib/tabs.svelte";

  interface Props {
    tabs: Tab[];
    active: string;
    /** gone from the disk, as far as it is known */
    missing: ReadonlySet<string>;
    /** the library of a file outside the folder, "" when it is not known */
    library: (path: string) => string;
    onpick: (path: string) => void;
    onkeep: (path: string) => void;
    onclose: (path: string) => void;
  }
  let { tabs, active, missing, library, onpick, onkeep, onclose }: Props = $props();

  let strip: HTMLDivElement;
  const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const above = (p: string) => p.split("/").at(-2) ?? "";
  /** What tells files of one name apart: the folder, or the library. */
  const beside = (t: Tab) =>
    isOutside(t.path) ? library(t.path) || "저장소 밖" : tabs.some((x) => x !== t && base(x.path) === base(t.path)) ? above(t.path) || "맨 위" : "";

  $effect(() => {
    void active;
    void tabs.length;
    tick().then(() => strip?.querySelector(".on")?.scrollIntoView({ block: "nearest", inline: "nearest" }));
  });
</script>

<div class="strip" role="tablist" aria-label="탭" bind:this={strip} data-testid="tabs">
  {#each tabs as t (t.path)}
    <!-- the keys are ⇧⌘[ and ⇧⌘] from anywhere (App.svelte); a press must not take the focus off the code -->
    <!-- svelte-ignore a11y_click_events_have_key_events -->
    <div class={["tab", { on: t.path === active, passing: !t.keep, gone: missing.has(t.path) }]} role="tab" tabindex="-1" aria-selected={t.path === active}
      title={`${dotted(t.path)}${missing.has(t.path) ? "\n디스크에 없는 파일" : t.keep ? "" : "\n다음에 여는 파일이 이 자리를 씁니다. 두 번 누르면 남습니다"}`} data-path={t.path}
      onmousedown={(e) => e.preventDefault()} onclick={() => t.path !== active && onpick(t.path)} ondblclick={() => onkeep(t.path)}
      onauxclick={(e) => e.button === 1 && onclose(t.path)}>
      <span class="name">{dotted(base(t.path))}</span>{#if beside(t)}<span class="beside">{dotted(beside(t))}</span>{/if}
      <button class="close" tabindex="-1" aria-label="{dotted(base(t.path))} 닫기" title="닫기 (⌘W)"
        onclick={(e) => { e.stopPropagation(); onclose(t.path); }} ondblclick={(e) => e.stopPropagation()}>×</button>
    </div>
  {/each}
</div>

<style>
  .strip {
    display: flex;
    height: 28px;
    overflow: auto hidden;
    scrollbar-width: none;
    background: var(--panel);
    border-bottom: 1px solid var(--panel-border);
  }
  .strip::-webkit-scrollbar {
    display: none;
  }
  .tab {
    display: flex;
    flex: 0 0 auto;
    align-items: center;
    gap: 6px;
    max-width: 240px;
    padding: 0 4px 0 12px;
    font-size: 12px;
    color: var(--muted);
    border-right: 1px solid var(--panel-border);
    white-space: nowrap;
  }
  .tab.on {
    color: var(--fg);
    background: var(--bg);
    box-shadow: inset 0 -2px 0 var(--accent);
  }
  .passing .name {
    font-style: italic;
  }
  .gone .name {
    text-decoration: line-through;
  }
  .name,
  .beside {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .name {
    flex-shrink: 0; /* what is beside it gives way: a hair less than its width is an ellipsis */
    max-width: 190px;
  }
  .beside {
    color: var(--dim);
  }
  .close {
    padding: 0 5px;
    line-height: 18px;
    color: var(--dim);
    background: none;
    border-color: transparent;
    visibility: hidden;
  }
  .tab:hover .close,
  .on .close {
    visibility: visible;
  }
  .close:hover {
    color: var(--fg);
  }
</style>

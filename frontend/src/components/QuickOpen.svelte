<script lang="ts">
  // Quick open (⌘P): fuzzy file search, keyboard only.
  import { onMount, tick } from "svelte";
  import { candidates, normalizeQuery, rank, type Match, type Prepared } from "../lib/fuzzy";

  interface Props {
    items: Prepared[];
    onpick: (path: string) => void;
    onclose: () => void;
  }
  let { items, onpick, onclose }: Props = $props();

  let query = $state("");
  let sel = $state(0);
  let input: HTMLInputElement;
  let list: HTMLDivElement;
  // Each keystroke that extends the query only needs to look at the paths
  // that matched the previous one.
  let pool: { q: string; items: Prepared[] } = { q: "", items: [] };
  const ranked = $derived.by(() => {
    const t0 = performance.now();
    const q = normalizeQuery(query);
    const base = pool.items.length && pool.q && q.startsWith(pool.q) ? pool.items : items;
    pool = { q, items: candidates(q, base) };
    const r = rank(q, pool.items, 50);
    return { r, ms: performance.now() - t0 };
  });
  const results: Match[] = $derived(ranked.r);
  const lastMs = $derived(ranked.ms);

  $effect(() => {
    void query;
    sel = 0;
  });

  onMount(() => input.focus());

  function parts(m: Match): { text: string; hit: boolean }[] {
    const out: { text: string; hit: boolean }[] = [];
    const hits = new Set(m.positions);
    for (let i = 0; i < m.text.length; i++) {
      const hit = hits.has(i);
      const last = out[out.length - 1];
      if (last && last.hit === hit) last.text += m.text[i];
      else out.push({ text: m.text[i], hit });
    }
    return out;
  }

  async function move(d: number) {
    if (!results.length) return;
    sel = (sel + d + results.length) % results.length;
    await tick();
    list?.querySelector(".sel")?.scrollIntoView({ block: "nearest" });
  }

  function onkey(e: KeyboardEvent) {
    if (e.key === "ArrowDown" || (e.ctrlKey && e.key === "n")) move(1);
    else if (e.key === "ArrowUp" || (e.ctrlKey && e.key === "p")) move(-1);
    else if (e.key === "Enter") {
      const r = results[sel];
      if (r) onpick(r.path);
    } else if (e.key === "Escape") onclose();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="backdrop" onclick={onclose}>
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="box" onclick={(e) => e.stopPropagation()}>
    <input
      bind:this={input}
      bind:value={query}
      onkeydown={onkey}
      placeholder="파일 이름으로 찾기"
      spellcheck="false"
      autocomplete="off"
      data-testid="quick-open-input"
    />
    <div class="list" bind:this={list} role="listbox">
      {#each results as r, i (r.path)}
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <div class={["item", { sel: i === sel }]} role="option" aria-selected={i === sel} tabindex="-1" onmousemove={() => (sel = i)} onclick={() => onpick(r.path)}>
          {#each parts(r) as p}{#if p.hit}<b>{p.text}</b>{:else}{p.text}{/if}{/each}
        </div>
      {:else}
        <div class="empty">맞는 파일이 없습니다</div>
      {/each}
    </div>
    <div class="foot" data-ms={lastMs.toFixed(2)}>
      {items.length.toLocaleString()}개 중 {results.length} · <kbd>↑</kbd><kbd>↓</kbd> 고르기 · <kbd>↵</kbd> 열기 · <kbd>esc</kbd> 닫기
    </div>
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.25);
    z-index: 10;
  }
  .box {
    width: min(680px, 90vw);
    margin: 64px auto 0;
    background: var(--panel);
    border: 1px solid #44475a;
    border-radius: 8px;
    box-shadow: 0 12px 40px rgba(0, 0, 0, 0.5);
    overflow: hidden;
  }
  input {
    width: 100%;
    font: 15px -apple-system, sans-serif;
    padding: 10px 12px;
    background: #191a21;
    color: var(--fg);
    border: none;
    border-bottom: 1px solid #44475a;
    outline: none;
  }
  .list {
    max-height: 50vh;
    overflow: auto;
  }
  .item {
    padding: 4px 12px;
    font: 13px ui-monospace, Menlo, "Apple SD Gothic Neo", monospace;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    color: var(--muted);
  }
  .item b {
    color: var(--accent);
    font-weight: 600;
  }
  .item.sel {
    background: var(--row-focus);
    color: var(--fg);
  }
  .empty {
    padding: 12px;
    color: var(--dim);
  }
  .foot {
    padding: 6px 12px;
    color: var(--dim);
    border-top: 1px solid #191a21;
    font-size: 12px;
  }
</style>

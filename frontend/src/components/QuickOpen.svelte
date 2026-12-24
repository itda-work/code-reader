<script lang="ts">
  // Quick open: a file by its name (⌘P), one seen lately (⌘E), or a line, after
  // a ":" (⌘L opens it with one typed). Keyboard only.
  import { onMount } from "svelte";
  import { Chosen } from "../lib/chosen.svelte";
  import { candidates, normalizeQuery, rank, type Match, type Prepared } from "../lib/fuzzy";
  import { dottedEach } from "../lib/paint";
  import { parsePlace } from "../lib/place";
  import type { Spot } from "../lib/nav";

  interface Props {
    items: Prepared[];
    /** why the list of files is not there, "" when it is */
    listing?: string;
    /** the row chosen at first (⌘E: the file before the one on screen) */
    start?: number;
    /** what is typed at first */
    initial?: string;
    placeholder?: string;
    /** lines of the text on screen, 0 when there is none to go to a line of */
    lines: number;
    onpick: (path: string, at: Spot | null) => void;
    /** a place in the file on screen */
    online: (at: Spot) => void;
    onclose: () => void;
  }
  let { items, listing = "", start = 0, initial = "", placeholder = "파일 이름으로 찾기", lines, onpick, online, onclose }: Props = $props();

  // the props of the moment it was opened
  // svelte-ignore state_referenced_locally
  let query = $state(initial);
  let input: HTMLInputElement;
  let list: HTMLDivElement;
  const place = $derived(parsePlace(query));
  /** only a line was typed: it is of the file on screen */
  const here = $derived(place?.path === "" ? place : null);
  const spot = $derived<Spot | null>(place?.line ? { line: place.line, col: (place.col ?? 1) - 1 } : null);
  // Each keystroke that extends the query only needs to look at the paths
  // that matched the previous one, while the list is the same.
  let pool: { q: string; items: Prepared[]; of: Prepared[] | null } = { q: "", items: [], of: null };
  const ranked = $derived.by(() => {
    if (here) return { r: [], ms: 0 };
    const t0 = performance.now();
    const q = normalizeQuery(place ? place.path : query);
    const base = pool.of === items && pool.items.length && pool.q && q.startsWith(pool.q) ? pool.items : items;
    pool = { q, items: candidates(q, base), of: items };
    const r = rank(q, pool.items, 50);
    return { r, ms: performance.now() - t0 };
  });
  const results: Match[] = $derived(ranked.r);
  const lastMs = $derived(ranked.ms);

  // svelte-ignore state_referenced_locally
  const chosen = new Chosen(() => results.map((r) => r.path), () => list, start);

  onMount(() => input.focus());

  function parts(m: Match): { text: string; hit: boolean }[] {
    const out: { text: string; hit: boolean }[] = [];
    const hits = new Set(m.positions);
    for (let i = 0; i < m.text.length; i++) {
      const last = out[out.length - 1];
      // what is typed is looked for unit by unit, and a character of two is not drawn in halves
      const hit = last && /[\udc00-\udfff]/.test(m.text[i]) ? last.hit : hits.has(i);
      if (last && last.hit === hit) last.text += m.text[i];
      else out.push({ text: m.text[i], hit });
    }
    const shown = dottedEach(out.map((p) => p.text));
    return out.map((p, i) => ({ text: shown[i], hit: p.hit }));
  }

  function pick(i: number) {
    if (here) {
      if (spot && lines) online(spot);
    } else if (results[i]) onpick(results[i].path, spot);
  }

  function onkey(e: KeyboardEvent) {
    if (e.isComposing || e.keyCode === 229) return; // the ⏎ that ends a Hangul syllable
    if (e.key === "ArrowDown" || (e.ctrlKey && e.key === "n")) chosen.move(1);
    else if (e.key === "ArrowUp" || (e.ctrlKey && e.key === "p")) chosen.move(-1);
    else if (e.key === "Enter") pick(chosen.row);
    else if (e.key === "Escape") onclose();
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
      oninput={() => chosen.first()}
      {placeholder}
      spellcheck="false"
      autocomplete="off"
      data-testid="quick-open-input"
    />
    <div class="list" bind:this={list} role="listbox">
      {#each results as r, i (r.path)}
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <div class={["item", { sel: i === chosen.row }]} role="option" aria-selected={i === chosen.row} tabindex="-1" onmousemove={() => chosen.choose(i)} onclick={() => pick(i)}>
          {#each parts(r) as p}{#if p.hit}<b>{p.text}</b>{:else}{p.text}{/if}{/each}
        </div>
      {:else}
        {#if here && !lines}
          <div class="empty">줄로 가려면 글 파일을 먼저 여세요. 파일 이름 뒤에 줄을 붙여도 됩니다: core.go:120</div>
        {:else if here && spot}
          <!-- svelte-ignore a11y_click_events_have_key_events -->
          <div class="item sel" role="option" aria-selected="true" tabindex="-1" onclick={() => pick(0)} data-testid="quick-line">
            지금 파일의 {spot.line.toLocaleString()}줄{place?.col ? ` ${place.col}칸` : ""}로{spot.line > lines ? ` (${lines.toLocaleString()}줄까지 있어 마지막 줄로 갑니다)` : ""}
          </div>
        {:else if here}
          <div class="empty">줄 번호를 적으세요. 1부터 {lines.toLocaleString()}까지 있습니다. 칸은 뒤에 붙입니다: 120:5</div>
        {:else}
          <div class="empty">{listing || "맞는 파일이 없습니다"}</div>
        {/if}
      {/each}
    </div>
    <div class="foot" data-ms={lastMs.toFixed(2)}>
      {items.length.toLocaleString()}개 중 {results.length} · <kbd>↑</kbd><kbd>↓</kbd> 고르기 · <kbd>↵</kbd> 열기 · <kbd>:</kbd> 뒤에 줄 번호 · <kbd>esc</kbd> 닫기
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

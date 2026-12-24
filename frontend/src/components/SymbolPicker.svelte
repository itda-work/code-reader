<script lang="ts">
  // One popup for two jobs: the outline of the current file (⌘F12, filtered
  // here, current place marked) and symbol quick open (⌥⌘O, asked of the
  // language servers as you type).
  import { onMount } from "svelte";
  import type { Location, SymbolAnswer, SymbolItem } from "../lib/bridge/types";
  import { placeName } from "../lib/cm/hoverRender";
  import { Chosen } from "../lib/chosen.svelte";
  import { canOpen, currentSymbol, flattenOutline, type FlatSymbol } from "../lib/nav";
  import { dotted } from "../lib/paint";

  interface Props {
    mode: "outline" | "symbols";
    /** outline: the answer for the file */
    outline?: SymbolAnswer | null;
    /** outline: the line being read, to mark the current symbol */
    line?: number;
    /** symbols: ask the servers */
    search?: (q: string) => Promise<SymbolAnswer>;
    onpick: (loc: Location) => void;
    onclose: () => void;
  }
  let { mode, outline = null, line = 1, search, onpick, onclose }: Props = $props();

  let query = $state("");
  let input: HTMLInputElement;
  let list: HTMLDivElement;
  let found = $state<SymbolAnswer | null>(null);
  let asking = $state(false);

  const flat: FlatSymbol[] = $derived(mode === "outline" && outline ? flattenOutline(outline.symbols) : []);
  const current = $derived(mode === "outline" ? currentSymbol(flat, line) : -1);
  const rows: FlatSymbol[] = $derived.by(() => {
    if (mode === "outline") {
      const q = query.trim().toLowerCase();
      return q ? flat.filter((f) => f.sym.name.toLowerCase().includes(q)) : flat;
    }
    return (found?.symbols ?? []).map((s) => ({ sym: s, depth: 0 }));
  });
  const answer = $derived(mode === "outline" ? outline : found);
  const chosen = new Chosen(() => rows.map(({ sym: s }) => [s.name, s.container, s.location.path ?? s.location.outside, s.location.start.line].join("\n")), () => list);

  onMount(() => {
    input.focus();
    if (mode === "outline" && current >= 0) {
      chosen.choose(current);
      chosen.show("center");
    }
  });

  let timer: ReturnType<typeof setTimeout> | undefined;
  let askSeq = 0;
  function oninput() {
    query = input.value;
    chosen.first();
    ask();
  }

  function ask() {
    if (mode !== "symbols" || !search) return;
    clearTimeout(timer);
    const q = query.trim();
    if (!q) {
      found = null;
      return;
    }
    timer = setTimeout(async () => {
      const my = ++askSeq;
      asking = true;
      const a = await search(q);
      if (my !== askSeq) return;
      asking = false;
      found = a;
    }, 120);
  }

  /** Ask again with the same query (the servers' state moved). */
  export function refresh() {
    if (mode === "symbols" && query.trim()) ask();
  }

  function pick(s: SymbolItem | undefined) {
    // land on the name, not the whole body
    if (s && canOpen(s.location)) onpick({ ...s.location, end: { line: s.location.start.line, col: s.location.start.col + s.name.length } });
  }

  function onkey(e: KeyboardEvent) {
    if (e.key === "ArrowDown") chosen.move(1);
    else if (e.key === "ArrowUp") chosen.move(-1);
    else if (e.key === "Enter") pick(rows[chosen.row]?.sym);
    else if (e.key === "Escape") onclose();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }

  const kindMark: Record<string, string> = {
    function: "ƒ", method: "m", class: "C", struct: "S", enum: "E", interface: "I", module: "M", constant: "c",
    variable: "v", field: "·", property: "p", typeParameter: "T", enumMember: "e", namespace: "M",
  };
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="backdrop" onclick={onclose}>
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="box" onclick={(e) => e.stopPropagation()} data-testid={mode === "outline" ? "outline" : "symbol-open"}>
    <input bind:this={input} bind:value={query} {oninput} onkeydown={onkey} spellcheck="false" autocomplete="off"
      placeholder={mode === "outline" ? "이 파일의 심볼 거르기" : "심볼 이름으로 찾기"} data-testid="symbol-input" />
    <div class="list" bind:this={list} role="listbox">
      {#each rows as r, i}
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <div class={["item", { sel: i === chosen.row, current: mode === "outline" && flat[current] === r }]} role="option" aria-selected={i === chosen.row}
          tabindex="-1" style:padding-left={`${12 + r.depth * 16}px`} onmousemove={() => chosen.choose(i)} onclick={() => pick(r.sym)}
          data-name={r.sym.name}>
          <span class="kind" title={r.sym.kind}>{kindMark[r.sym.kind] ?? "•"}</span>
          <span class="name">{dotted(r.sym.name)}</span>
          {#if mode === "symbols"}
            <span class="where">{dotted((r.sym.container ? r.sym.container + " · " : "") + placeName(r.sym.location))}</span>
          {:else if r.sym.detail}
            <span class="where">{dotted(r.sym.detail)}</span>
          {/if}
          {#if mode === "outline" && flat[current] === r}<span class="here">지금 여기</span>{/if}
        </div>
      {:else}
        <div class="empty">
          {#if mode === "symbols" && !query.trim()}이름을 입력하세요
          {:else if asking || (answer && answer.state === "counting" && !rows.length)}<span class="spin"></span> 색인 중이라 아직 찾지 못했습니다…
          {:else if answer?.state === "unavailable"}{dotted(answer.reason ?? "")}
          {:else if mode === "outline" && !outline}<span class="spin"></span> 묻는 중…
          {:else}맞는 심볼이 없습니다{/if}
        </div>
      {/each}
    </div>
    <div class="foot" data-state={answer?.state ?? ""}>
      {#if answer?.state === "counting" && rows.length}색인 중: 더 나올 수 있습니다 · {/if}
      {#if answer?.state === "provisional"}확정 아님 · {/if}
      {mode === "outline" ? "개요" : "심볼"} {rows.length} · <kbd>↑</kbd><kbd>↓</kbd> 고르기 · <kbd>↵</kbd> 가기 · <kbd>esc</kbd> 닫기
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
    max-height: 55vh;
    overflow: auto;
  }
  .item {
    display: flex;
    gap: 8px;
    align-items: baseline;
    padding: 3px 12px;
    font: 13px ui-monospace, Menlo, "Apple SD Gothic Neo", monospace;
    white-space: nowrap;
    color: var(--muted);
  }
  .item.sel {
    background: var(--row-focus);
    color: var(--fg);
  }
  .item.current .name {
    color: var(--accent);
  }
  .kind {
    width: 1.4em;
    color: var(--dim);
    text-align: center;
  }
  .name {
    color: var(--fg);
  }
  .where {
    color: var(--dim);
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .here {
    margin-left: auto;
    color: var(--accent);
    font: 11px -apple-system, sans-serif;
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
  .spin {
    display: inline-block;
    width: 9px;
    height: 9px;
    border: 2px solid var(--dim);
    border-top-color: var(--accent);
    border-radius: 50%;
    animation: spin 0.8s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>

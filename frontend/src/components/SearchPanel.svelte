<script lang="ts">
  // Text search in the folder (⇧⌘F): a field and three switches over the same
  // list as the uses. The core searches (no program is started); results
  // stream in, and typing again stops the search before.
  import { onDestroy, onMount, tick } from "svelte";
  import type { Answer, Backend, Location, SearchOptions, SearchSummary } from "../lib/bridge/types";
  import LocationList from "./LocationList.svelte";

  interface Props {
    backend: Backend;
    /** the text to start with (the selection, or the last search) */
    initial: SearchOptions;
    onopen: (loc: Location) => Promise<void> | void;
    onclose: (last: SearchOptions) => void;
  }
  let { backend, initial, onopen, onclose }: Props = $props();

  // svelte-ignore state_referenced_locally
  let opts = $state<SearchOptions>({ ...initial });
  let items = $state<Location[]>([]);
  let summary = $state<SearchSummary | null>(null);
  let error = $state("");
  let running = $state(false);
  let staleKeys = $state(new Set<string>());
  let staleNote = $state(false);
  let id = 0; // the search on screen; events of others are dropped
  let pending: Location[] = [];
  let early: (() => void)[] = [];
  let runSeq = 0;
  let frame = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let field: HTMLInputElement;
  let list = $state<LocationList>();

  const answer = $derived<Answer>({
    state: running ? "counting" : "final",
    server: { lang: "", server: "", state: "ready", restarts: 0, gen: 0 },
    items,
    outside: 0,
  });

  const note = $derived.by(() => {
    if (error) return error;
    if (!opts.query) return "찾을 글을 치세요.";
    if (running) return `찾는 중… ${items.length.toLocaleString()}곳`;
    if (!summary) return "";
    const s = summary;
    let t = `${s.matches.toLocaleString()}곳 · 파일 ${s.searched.toLocaleString()}개를 읽음`;
    if (s.skipped) t += ` · ${s.skipped.toLocaleString()}개 건너뜀(바이너리, 너무 큼, 밖을 가리킴)`;
    if (s.more) t += ` · 더 있음: 처음 ${s.matches.toLocaleString()}곳까지만 보입니다. 더 좁혀 찾으세요.`;
    if (s.canceled && !s.more) t += " · 멈춤";
    return t;
  });

  // results come in bursts: add them once per frame
  function flush() {
    frame = 0;
    if (pending.length) {
      items = items.concat(pending);
      pending = [];
    }
  }

  async function run() {
    clearTimeout(timer);
    error = "";
    summary = null;
    items = [];
    pending = [];
    staleKeys = new Set();
    if (!opts.query) {
      runSeq++;
      id = 0;
      running = false;
      backend.cancelSearch().catch(() => {});
      return;
    }
    running = true;
    // events can come before the call returns the id: hold them until then
    id = -1;
    early = [];
    const seq = ++runSeq;
    try {
      const my = await backend.search({ ...opts });
      if (seq !== runSeq) return; // a newer search started meanwhile
      id = my;
      const held = early;
      early = [];
      for (const ev of held) ev();
    } catch (e) {
      if (seq !== runSeq) return;
      id = 0;
      running = false;
      error = String((e as Error).message ?? e).replace(/^error parsing regexp: /, "정규식이 맞지 않습니다: ");
    }
  }

  function later() {
    clearTimeout(timer);
    summary = null; // the summary on screen is for the text before
    timer = setTimeout(run, 150);
  }

  function toggle(k: "caseSensitive" | "word" | "regexp") {
    opts[k] = !opts[k];
    run();
    field.focus();
  }

  /** Opened a result whose line is not the same now: mark it and search again. */
  export function markStale(loc: Location) {
    staleKeys = new Set(staleKeys).add(`${loc.path}:${loc.start.line}:${loc.start.col}`);
    staleNote = true;
    setTimeout(() => {
      run();
    }, 600);
  }

  export function focusField() {
    field?.focus();
    field?.select();
  }

  export function options(): SearchOptions {
    return { ...opts };
  }

  /** Read-only view for the end-to-end test. */
  export function probe() {
    return { query: opts.query, n: items.length, running, summary: $state.snapshot(summary), error, stale: staleKeys.size, staleNote };
  }

  onMount(() => {
    const offR = backend.onSearchResults(function onR(r) {
      if (id === -1) return void early.push(() => onR(r));
      if (r.id !== id) return;
      pending.push(...r.matches);
      if (!frame) frame = requestAnimationFrame(flush);
    });
    const offD = backend.onSearchDone(function onD(d) {
      if (id === -1) return void early.push(() => onD(d));
      if (d.id !== id) return;
      flush();
      running = false;
      summary = d.summary;
      if (d.error && !d.summary.canceled) error = d.error;
    });
    tick().then(focusField);
    if (opts.query) run();
    return () => {
      offR();
      offD();
    };
  });
  onDestroy(() => {
    clearTimeout(timer);
    cancelAnimationFrame(frame);
    if (running) backend.cancelSearch().catch(() => {});
  });

  function onfieldkey(e: KeyboardEvent) {
    // keep the field's own keys; ↑↓, Enter and Esc go to the list
    if (e.key === "Home" || e.key === "End" || e.key === "ArrowLeft" || e.key === "ArrowRight") e.stopPropagation();
  }
</script>

<LocationList bind:this={list} title="본문 검색" what="찾은 곳" subject="" {answer} {note} {staleKeys} mark focusOnMount={false}
  showLimit={false} onopen={(l) => onopen(l)} onclose={() => onclose({ ...opts })}>
  {#snippet head()}
    <div class="find" data-testid="search-panel">
      <input bind:this={field} type="search" placeholder="폴더에서 찾기" spellcheck="false" autocomplete="off" aria-label="찾을 글"
        bind:value={opts.query} oninput={later} onkeydown={onfieldkey} data-testid="search-field" />
      <button class={["opt", { on: opts.caseSensitive }]} aria-pressed={opts.caseSensitive} title="대소문자 구분" onclick={() => toggle("caseSensitive")} data-testid="search-case">Aa</button>
      <button class={["opt", { on: opts.word }]} aria-pressed={opts.word} title="단어 단위" onclick={() => toggle("word")} data-testid="search-word">W</button>
      <button class={["opt", { on: opts.regexp }]} aria-pressed={opts.regexp} title="정규식" onclick={() => toggle("regexp")} data-testid="search-regexp">.*</button>
      {#if staleNote}<span class="warn">낡은 결과를 열어 다시 찾았습니다.</span>{/if}
    </div>
  {/snippet}
</LocationList>

<style>
  .find {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 4px 8px 4px 12px;
    border-bottom: 1px solid var(--panel-border);
  }
  input {
    flex: 1;
    max-width: 480px;
    font: 12px ui-monospace, Menlo, "Apple SD Gothic Neo", monospace;
    color: var(--fg);
    background: #191a21;
    border: 1px solid #44475a;
    border-radius: 3px;
    padding: 3px 6px;
    outline: none;
  }
  input:focus {
    border-color: var(--accent);
  }
  .opt {
    font: 11px ui-monospace, Menlo, monospace;
    min-width: 26px;
    padding: 2px 4px;
    color: var(--muted);
    background: none;
    border: 1px solid transparent;
    border-radius: 3px;
  }
  .opt.on {
    color: var(--fg);
    background: #3a3c4e;
    border-color: #5a5d75;
  }
  .warn {
    color: var(--warn);
    margin-left: 8px;
  }
</style>

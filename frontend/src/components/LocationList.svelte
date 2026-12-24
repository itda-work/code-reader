<script lang="ts">
  // Uses, implementations, or definition choices: a list under the code that
  // keeps the code in view. Grouped by file with the line shown; keyboard only
  // works too (↑↓, Enter, Esc).
  import { onMount, tick, untrack, type Snippet } from "svelte";
  import type { Answer, Location } from "../lib/bridge/types";
  import { answerNote, canOpen, flatOrder, groupByFile, LANGS, limitNote, type Lang } from "../lib/nav";
  import { previewParts } from "../lib/inlays";
  import { dotted, dottedEach } from "../lib/paint";

  interface Props {
    title: string;
    what: string; // "사용처", "구현", "정의"
    subject: string; // what was asked about
    answer: Answer | null;
    /** the asked place changed: the list is kept but no longer followed */
    stale?: boolean;
    showLimit: boolean;
    /** whose limits the note tells */
    lang?: Lang;
    onopen: (loc: Location) => void;
    onclose: () => void;
    /** a row under the header (the text search puts its field there) */
    head?: Snippet;
    /** replaces the answer's own note */
    note?: string;
    /** rows ("path:line:col") whose line no longer reads the same */
    staleKeys?: Set<string>;
    /** emphasise the found part of each preview */
    mark?: boolean;
    focusOnMount?: boolean;
  }
  let {
    title, what, subject, answer, stale = false, showLimit, onopen, onclose, head, note, staleKeys, mark = false, focusOnMount = true, lang = "",
  }: Props = $props();

  /** The preview cut at the found range, when the range is on one line. */
  function parts(loc: Location): string[] | null {
    const p = mark ? previewParts(loc) : null;
    return p && dottedEach(p);
  }
  const said = $derived(dotted(note ?? answerNote(answer, what)));

  let sel = $state(0);
  let box: HTMLDivElement;
  const groups = $derived(groupByFile(answer?.items ?? []));
  const order = $derived(flatOrder(groups));

  // A new answer keeps the chosen row when that place is still in it.
  const keyOf = (l: Location | undefined) => (l ? `${l.path ?? l.outside}:${l.start.line}:${l.start.col}` : "");
  let selKey = "";
  $effect(() => {
    const o = order; // runs only when the answer changes, not when sel moves
    untrack(() => {
      const i = selKey ? o.findIndex((l) => keyOf(l) === selKey) : -1;
      if (i >= 0) sel = i;
      else if (sel >= o.length) sel = 0;
    });
  });
  $effect(() => {
    selKey = keyOf(order[sel]);
  });

  onMount(() => {
    if (focusOnMount) box.focus();
  });

  export function focus() {
    box?.focus();
  }

  async function move(d: number) {
    if (!order.length) return;
    sel = (sel + d + order.length) % order.length;
    await tick();
    box?.querySelector(".row.sel")?.scrollIntoView({ block: "nearest" });
  }

  function open(i: number) {
    const loc = order[i];
    if (loc && canOpen(loc)) onopen(loc);
  }

  function onkey(e: KeyboardEvent) {
    if (e.metaKey || e.altKey) return;
    if (e.key === "ArrowDown") move(1);
    else if (e.key === "ArrowUp") move(-1);
    else if (e.key === "Enter") open(sel);
    else if (e.key === "Escape") onclose();
    else if (e.key === "Home") { sel = 0; move(0); }
    else if (e.key === "End") { sel = Math.max(0, order.length - 1); move(0); }
    else return;
    e.preventDefault();
    e.stopPropagation();
  }

  const indexOf = (loc: Location) => order.indexOf(loc);
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<div class="panel" bind:this={box} tabindex="0" onkeydown={onkey} role="listbox" aria-label={title} data-testid="location-list">
  <header>
    <b>{title}</b>
    <span class="subject">{dotted(subject)}</span>
    <span class={["note", answer?.state]} data-testid="location-note">
      {#if !answer}<span class="spin"></span> 묻는 중…{:else if answer.state === "counting"}<span class="spin"></span> {said}{:else}{said}{/if}
    </span>
    <span class="grow"></span>
    <button class="icon" title="닫기 (esc)" onclick={onclose}>닫기</button>
  </header>
  {#if head}{@render head()}{/if}
  {#if stale}
    <div class="stale" data-testid="location-stale">낡음: 물은 자리의 낱말이 바뀌어 다시 묻지 않았습니다. 그 자리에서 다시 물으세요.</div>
  {/if}
  {#if showLimit && answer && answer.state !== "unavailable"}
    <div class="limit" data-testid="location-limit">{lang ? LANGS[lang].uses : limitNote}</div>
  {/if}
  <div class="rows">
    {#each groups as g (g.path)}
      <div class={["file", { outside: g.outside }]} title={g.source && dotted(g.source.path)}>
        {dotted(g.source ? `${g.source.label} · ${g.source.rel}` : g.path)}
        <span class="dim">{g.items.length}</span>
        {#if g.source}<span class="lib">저장소 밖</span>{:else if g.outside}<span class="badge">저장소 밖 · 열지 않음</span>{/if}
      </div>
      {#each g.items as loc}
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <div class={["row", { sel: indexOf(loc) === sel, outside: !canOpen(loc) }]} role="option" aria-selected={indexOf(loc) === sel} tabindex="-1"
          data-path={loc.path ?? ""} data-line={loc.start.line}
          onmousedown={() => (sel = indexOf(loc))} onclick={() => open(indexOf(loc))}>
          <span class="ln">{loc.start.line}</span>
          {#if parts(loc)}
            {@const p = parts(loc)!}
            <span class="pv">{p[0]}<b class="hit">{p[1]}</b>{p[2]}</span>
          {:else}
            <span class="pv">{dotted(loc.preview ?? (canOpen(loc) ? "" : loc.outside ?? ""))}</span>
          {/if}
          {#if staleKeys?.has(keyOf(loc))}<span class="old" data-testid="row-stale">낡음</span>{/if}
        </div>
      {/each}
    {/each}
  </div>
</div>

<style>
  .stale {
    padding: 2px 20px 4px;
    color: var(--warn);
    font-size: 12px;
  }
  .panel {
    display: flex;
    flex-direction: column;
    height: 100%;
    background: var(--panel);
    border-top: 1px solid #44475a;
    outline: none;
    font-size: 12px;
  }
  .panel:focus-within header b {
    color: var(--accent);
  }
  header {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 4px 8px 4px 12px;
    border-bottom: 1px solid var(--panel-border);
    white-space: nowrap;
  }
  .subject {
    font-family: ui-monospace, Menlo, monospace;
    color: var(--fg);
  }
  .note {
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .note.unavailable,
  .note.provisional {
    color: var(--warn);
  }
  .grow {
    flex: 1;
  }
  .limit {
    padding: 2px 12px;
    color: var(--dim);
  }
  .rows {
    flex: 1;
    overflow: auto;
    padding-bottom: 6px;
  }
  .file {
    padding: 4px 12px 2px;
    color: var(--fg);
    font-weight: 600;
  }
  .file.outside {
    color: var(--muted);
  }
  .badge {
    font-weight: normal;
    color: var(--warn);
    margin-left: 6px;
  }
  .lib {
    font-weight: normal;
    color: var(--muted);
    margin-left: 6px;
  }
  .dim {
    color: var(--dim);
    font-weight: normal;
    margin-left: 4px;
  }
  .row {
    display: flex;
    gap: 10px;
    padding: 1px 12px 1px 24px;
    font: 12px ui-monospace, Menlo, "Apple SD Gothic Neo", monospace;
    color: var(--muted);
    white-space: pre;
    overflow: hidden;
  }
  .row.sel {
    background: var(--row-focus);
    color: var(--fg);
  }
  .row.outside {
    color: var(--dim);
  }
  .ln {
    min-width: 4ch;
    text-align: right;
    color: var(--dim);
  }
  .pv {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .hit {
    color: var(--fg);
    background: #4b4f2a;
    font-weight: normal;
    border-radius: 2px;
  }
  .old {
    color: var(--warn);
    flex: none;
  }
  .icon {
    padding: 0 6px;
    font-size: 12px;
    line-height: 18px;
    background: none;
    border-color: transparent;
  }
  .spin {
    display: inline-block;
    width: 9px;
    height: 9px;
    border: 2px solid var(--dim);
    border-top-color: var(--accent);
    border-radius: 50%;
    animation: spin 0.8s linear infinite;
    vertical-align: -1px;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>

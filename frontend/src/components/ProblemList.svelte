<script lang="ts">
  // Errors and warnings (⌘6) under the code: of the file on screen, or of all
  // files of its language. What it says of them is verdict()'s; an empty list
  // here never says that the code is right.
  import { onMount, untrack } from "svelte";
  import type { Location, Problem, ProblemAnswer } from "../lib/bridge/types";
  import { Chosen } from "../lib/chosen.svelte";
  import { lookOf, lookWord } from "../lib/cm/hoverRender";
  import { LANGS, type Lang } from "../lib/nav";
  import { cutAt, dotted } from "../lib/paint";
  import { FolderProblems, sortProblems, verdict } from "../lib/problems";

  interface Props {
    /** the file on screen, "" for none */
    path: string;
    lang: Lang;
    /** the ProblemController's */
    answer: ProblemAnswer | null;
    /** grows when the core says that there may be other answers: the folder's is asked again */
    version: number;
    folder: (lang: Lang) => Promise<ProblemAnswer>;
    check: (lang: Lang) => Promise<void>;
    onopen: (loc: Location) => void;
    onclose: () => void;
  }
  let { path, lang, answer, version, folder, check, onopen, onclose }: Props = $props();

  let scope = $state<"file" | "folder">("file");
  let all = $state.raw<ProblemAnswer | null>(null);
  /** why the last "check now" did not begin, or the folder could not be asked */
  let refused = $state("");
  let box: HTMLDivElement;

  const asker = new FolderProblems((l) => folder(l), (a) => {
    all = a;
    refused = "";
  }, (why) => (refused = why));
  $effect(() => {
    void version;
    if (scope === "folder") asker.ask(lang);
  });
  let of: Lang | null = null;
  $effect.pre(() => {
    // another language's folder is another question
    if (of !== null && lang !== of) untrack(() => (all = null));
    of = lang;
  });

  const shown = $derived(scope === "file" ? answer : all);
  const says = $derived(verdict(shown, scope));
  const groups = $derived.by(() => {
    const by = new Map<string, Problem[]>();
    for (const p of shown?.items ?? []) by.set(p.path || path, [...(by.get(p.path || path) ?? []), p]);
    // what is on screen first, then those with errors
    const worst = (l: Problem[]) => (l.some((p) => lookOf(p) === "error") ? 0 : 1);
    return [...by].map(([file, items]) => ({ file, items: sortProblems(items) }))
      .sort((a, b) => Number(b.file === path) - Number(a.file === path) || worst(a.items) - worst(b.items) || (a.file < b.file ? -1 : 1));
  });
  const order = $derived(groups.flatMap((g) => g.items));
  const canCheck = $derived(!!lang && !!shown && !["off", "untrusted", "missing"].includes(shown.state));
  const when = $derived(shown?.checkedAt
    ? `${new Date(shown.checkedAt).toLocaleTimeString("ko-KR", { hour: "2-digit", minute: "2-digit" })}에 검사${shown.tookMs >= 100 ? ` (${(shown.tookMs / 1000).toFixed(1)}초)` : ""}`
    : "");

  // the errors come anew with every check
  const chosen = new Chosen(() => order.map((p) => [p.path, p.start.line, p.start.col, p.message].join("\n")), () => box);
  onMount(() => box.focus());
  export function focus() {
    box?.focus();
  }

  function turn(to: "file" | "folder") {
    scope = to;
    chosen.first();
  }

  const running = $derived(shown?.state === "running");
  async function now() {
    if (running) return; // the button stays on, or the keys would go nowhere
    refused = "";
    try {
      await check(lang);
    } catch (e) {
      refused = `검사를 시작하지 못했습니다: ${(e as Error)?.message ?? e}`;
    }
  }

  /** More of a message than has room in a row: letters that cannot be seen would be drawn far past its end. */
  const ROW = 500;
  function firstLine(message: string): string {
    const end = cutAt(message, ROW), nl = message.indexOf("\n");
    return dotted(message, 0, nl < 0 ? end : Math.min(nl, end));
  }

  function open(p: Problem | undefined) {
    if (p) onopen({ path: p.path || path, start: p.start, end: p.end });
  }

  function onkey(e: KeyboardEvent) {
    if (e.metaKey || e.altKey || e.ctrlKey) return;
    if (e.key === "Escape") onclose();
    else if (e.target !== box) return; // a button: its own keys
    else if (e.key === "ArrowDown") chosen.move(1);
    else if (e.key === "ArrowUp") chosen.move(-1);
    else if (e.key === "Home") chosen.move(-chosen.row);
    else if (e.key === "End") chosen.move(order.length - 1 - chosen.row);
    else if (e.key === "ArrowLeft" || e.key === "ArrowRight") turn(scope === "file" ? "folder" : "file");
    else if (e.key === "Enter") open(order[chosen.row]);
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<div class="panel" bind:this={box} tabindex="0" onkeydown={onkey} role="listbox" aria-label="오류와 경고" data-testid="problem-list" data-scope={scope}>
  <header>
    <b>오류와 경고</b>
    <span class="scopes">
      <button class={["icon", { on: scope === "file" }]} aria-pressed={scope === "file"} onclick={() => turn("file")} data-testid="problems-file">이 파일</button>
      <button class={["icon", { on: scope === "folder" }]} aria-pressed={scope === "folder"} disabled={!lang} onclick={() => turn("folder")}
        data-testid="problems-folder">폴더 전체{lang ? ` (${LANGS[lang].label})` : ""}</button>
    </span>
    <span class={["says", says.tone, { faint: says.dim }]} data-testid="problems-says" data-state={shown?.state ?? ""}>
      {#if shown?.state === "running"}<span class="spin"></span>{/if}
      {dotted(says.text) || (lang && scope === "folder" ? "묻는 중…" : lang ? "아직 모름" : "오류를 찾는 도구가 없는 파일입니다")}
    </span>
    <span class="when">{when}</span>
    <span class="grow"></span>
    {#if canCheck}
      <button aria-disabled={running} onclick={now} data-testid="check-now">지금 검사</button>
    {/if}
    <button class="icon" title="닫기 (esc)" onclick={onclose}>닫기</button>
  </header>
  {#if refused}<div class="refused" data-testid="check-refused">{dotted(refused)}</div>{/if}
  {#if says.title}
    <div class="why" data-testid="problems-why">{#each says.title.split("\n") as l}<p>{dotted(l)}</p>{/each}</div>
  {/if}
  <div class="rows">
    {#each groups as g (g.file)}
      {#if scope === "folder"}<div class="file">{dotted(g.file)} <span class="dim">{g.items.length}</span></div>{/if}
      {#each g.items as p}
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <div class={["row", { sel: order[chosen.row] === p, faint: shown?.stale }]} role="option" aria-selected={order[chosen.row] === p} tabindex="-1"
          data-look={lookOf(p)} data-line={p.start.line} onmousedown={() => chosen.choose(order.indexOf(p))} onclick={() => open(p)}>
          <span class="ln">{p.start.line}</span>
          <span class={["look", lookOf(p)]}>{lookWord[lookOf(p)]}</span>
          <span class="msg" title={dotted(p.message)}>{firstLine(p.message)}</span>
          {#if p.code}<span class="code">{dotted(p.code)}</span>{/if}
        </div>
      {/each}
    {/each}
    {#if shown?.truncated}<div class="more">많아서 앞의 {shown.items.length.toLocaleString()}개만 보입니다.</div>{/if}
  </div>
</div>

<style>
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
  .scopes {
    display: flex;
    gap: 2px;
  }
  .icon {
    padding: 0 6px;
    font-size: 12px;
    line-height: 18px;
    background: none;
    border-color: transparent;
    color: var(--muted);
  }
  .icon.on {
    background: var(--row-focus);
    color: var(--fg);
  }
  header button:not(.icon) {
    padding: 0 8px;
    font-size: 12px;
    line-height: 18px;
  }
  header button[aria-disabled="true"] {
    color: var(--dim);
  }
  .says {
    overflow: hidden;
    text-overflow: ellipsis;
    color: var(--muted);
  }
  .says.plain {
    color: var(--fg);
  }
  .says.warn {
    color: var(--warn);
  }
  .says.bad {
    color: var(--error);
  }
  .faint {
    opacity: 0.65;
  }
  .when,
  .dim {
    color: var(--dim);
    font-weight: normal;
  }
  .grow {
    flex: 1;
  }
  .why {
    padding: 4px 12px;
    color: var(--muted);
    border-bottom: 1px solid var(--panel-border);
    max-height: 7.5em;
    overflow: auto;
    overflow-wrap: anywhere;
    -webkit-user-select: text;
    user-select: text;
  }
  .why p {
    margin: 1px 0;
  }
  .refused {
    padding: 3px 12px;
    color: var(--warn);
  }
  .rows {
    flex: 1;
    overflow: auto;
    padding: 2px 0 6px;
  }
  .file {
    padding: 4px 12px 2px;
    font-weight: 600;
  }
  .row {
    display: flex;
    gap: 10px;
    padding: 1px 12px;
    line-height: 18px;
    color: var(--muted);
    white-space: nowrap;
    overflow: hidden;
  }
  .row.sel {
    background: var(--row-focus);
    color: var(--fg);
  }
  .ln {
    min-width: 5ch;
    text-align: right;
    color: var(--dim);
    font: 12px/18px ui-monospace, Menlo, monospace;
  }
  .look {
    flex: none;
    color: var(--dim);
  }
  .look.error {
    color: var(--error);
  }
  .look.warning {
    color: var(--warn);
  }
  .msg {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .code {
    color: var(--dim);
  }
  .more {
    padding: 4px 12px;
    color: var(--dim);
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

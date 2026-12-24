<script lang="ts">
  // The conversation at the right (⌃⌥C): questions about the code on screen to
  // the user's own Claude Code, and its answers. What goes along with a
  // question is shown above the field, and each part can be taken out.
  import { onMount, tick, untrack } from "svelte";
  import type { Attached, Backend, Question } from "../lib/bridge/types";
  import { isLookup, parts, toolName, toolsLine, unansweredWords, type Conversation } from "../lib/chat.svelte";
  import { FATE_TITLE, type AnswerView } from "../lib/answer";
  import { written } from "../lib/cm/docRender";
  import { dotted } from "../lib/paint";

  /** What is on screen now: a question without its words. */
  export type Context = Omit<Question, "text">;

  interface Props {
    backend: Backend;
    chat: Conversation;
    context: Context;
    /** why the file on screen does not go along, "" for no reason */
    kept: string;
    /** the first time: say where questions go */
    noticed: boolean;
    onnoticed: () => void;
    onclose: () => void;
    /** the left edge was dragged by dx px; done when let go */
    onresize: (dx: number, done: boolean) => void;
  }
  let { backend, chat, context, kept, noticed, onnoticed, onclose, onresize }: Props = $props();

  let field: HTMLTextAreaElement;
  let log: HTMLDivElement;
  let inner: HTMLDivElement;

  // parts taken out of what goes along; a new file or selection starts afresh
  let out = $state({ file: "", visible: "", selection: "" });
  const selKey = (c: Context) => (c.selection ? `${c.path}\n${Object.values(c.selection).join(":")}` : "");
  const about = $derived.by<Context>(() => {
    if (!context.path || out.file === context.path) return { path: "", hash: "", visible: null, selection: null };
    return {
      path: context.path, hash: context.hash,
      visible: out.visible === context.path ? null : context.visible,
      selection: context.selection && out.selection === selKey(context) ? null : context.selection,
    };
  });

  let attached = $state<Attached | null>(null);
  let attachError = $state("");
  let attachSeq = 0;
  $effect(() => {
    const q = { text: "", ...$state.snapshot(about) };
    const my = ++attachSeq;
    const t = setTimeout(async () => {
      try {
        const a = await backend.chatAttach(q);
        if (my !== attachSeq) return;
        attached = a;
        attachError = "";
      } catch (e) {
        if (my !== attachSeq) return;
        attached = null;
        attachError = String((e as Error)?.message ?? e);
      }
    }, 60);
    return () => clearTimeout(t);
  });

  const lines = (r: { from: number; to: number }) => (r.from === r.to ? `${r.from}줄` : `${r.from}-${r.to}줄`);
  const size = (n: number) => (n < 1024 ? `${n} B` : `${(n / 1024).toFixed(1)} KB`);
  const when = (s: string) => new Date(s).toLocaleString("ko-KR", { dateStyle: "medium", timeStyle: "short" });
  const rows = $derived(Math.min(10, Math.max(3, chat.draft.split("\n").length)));

  export function focus() {
    field?.focus({ preventScroll: true });
  }

  async function send() {
    if (chat.busy || chat.state.earlier || !chat.draft.trim()) return;
    if (!noticed) onnoticed(); // it was in sight while the question was written
    stick = true;
    await chat.ask({ text: chat.draft, ...$state.snapshot(about) });
  }

  function onkey(e: KeyboardEvent) {
    // While a Hangul syllable is being put together, ⏎ belongs to the input
    // method. WebKit sends the ⏎ that ends it after compositionend, with
    // isComposing off, but still with key code 229.
    if (e.key !== "Enter" || e.isComposing || e.keyCode === 229) return;
    if (e.shiftKey || e.altKey || e.ctrlKey || e.metaKey) return; // ⇧⏎: a new line
    e.preventDefault();
    send();
  }

  async function choose(f: () => Promise<void>) {
    await f();
    await tick();
    focus();
  }

  // stay at the end while an answer grows, unless the reader has gone up
  let stick = true;
  /**
   * Where the log was put, not by the reader: its scroll event says nothing of what the reader wants. (It comes later,
   * and more text can be there by then: the log would seem to have been scrolled up.)
   */
  let put = -1;
  onMount(() => {
    const ro = new ResizeObserver(() => {
      if (stick) {
        log.scrollTop = log.scrollHeight;
        put = log.scrollTop;
      }
      look();
    });
    ro.observe(inner);
    ro.observe(log);
    return () => ro.disconnect();
  });
  function onscroll() {
    look();
    if (Math.abs(log.scrollTop - put) < 1) return;
    put = -1;
    stick = log.scrollHeight - log.scrollTop - log.clientHeight < 24;
  }

  // ---- the places of an answer (lib/tour.svelte.ts) ----

  const tour = $derived(chat.tour);

  // a step goes along here, too: the place it went to is in sight, and stays there while the answer grows
  let gone = untrack(() => chat.tour.steps); // those before the panel was opened are over
  $effect(() => {
    if (tour.steps <= gone) return;
    gone = tour.steps;
    untrack(() => tick().then(follow));
  });
  function follow() {
    const at = log?.querySelector("[aria-current]");
    if (!at) return;
    stick = false;
    const a = at.getBoundingClientRect(), box = log.getBoundingClientRect();
    if (a.top < box.top + 8 || a.bottom > box.bottom - 8) log.scrollTop += a.top - box.top - log.clientHeight / 3;
    put = log.scrollTop;
  }

  /** The button leaves the focus where it is. */
  const stay = (e: MouseEvent) => e.preventDefault();

  function placeKey(e: KeyboardEvent, go: () => void) {
    if (e.key !== "Enter" && e.key !== " ") return;
    e.preventDefault();
    e.stopPropagation();
    go();
  }

  // ---- a problem whose card is not in sight ----

  const problem = $derived(chat.turns[chat.turns.length - 1]?.problem ?? null);
  let cardSeen = $state(true);
  function look() {
    const card = [...(inner?.querySelectorAll(".card.problem") ?? [])].pop();
    if (!card) return void (cardSeen = true);
    const a = card.getBoundingClientRect(), box = log.getBoundingClientRect();
    cardSeen = a.top < box.bottom - 16 && a.bottom > box.top + 16;
  }
  $effect(() => {
    if (problem) tick().then(() => inner && look());
  });

  /** The answer's own node, which outlives the panel. */
  function hold(node: HTMLElement, view: AnswerView) {
    node.append(view.dom);
  }

  function grab(e: MouseEvent) {
    if (e.button !== 0) return;
    e.preventDefault();
    let from = e.clientX;
    const move = (m: MouseEvent) => {
      onresize(from - m.clientX, false);
      from = m.clientX;
    };
    const drop = (m: MouseEvent) => {
      window.removeEventListener("mousemove", move);
      window.removeEventListener("mouseup", drop);
      onresize(from - m.clientX, true);
    };
    window.addEventListener("mousemove", move);
    window.addEventListener("mouseup", drop);
  }
</script>

{#snippet attachedWords(a: Attached)}
  {#if a.secret}비밀 파일이라 붙이지 않음: {dotted(a.path)}{:else if a.path}{dotted(a.path)}{#if a.selected}{" · 선택 "}{lines(a.selected)}{:else if a.visible}{" · 보이는 "}{lines(a.visible)}{/if}{/if}
{/snippet}

<section class="chat" aria-label="대화" data-testid="chat">
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="edge" title="너비 바꾸기" data-testid="chat-edge" onmousedown={grab}></div>
  <header>
    <b>대화</b>
    <span class="grow"></span>
    <button class="icon" disabled={!chat.state.going && !chat.turns.length} onclick={() => choose(() => chat.renew())} data-testid="chat-new"
      title="지금 대화를 끝내고 새로 시작">새 대화</button>
    <button class="icon" onclick={onclose} title="닫기 (⌃⌥C)">닫기</button>
  </header>

  <div class="log" bind:this={log} {onscroll} data-testid="chat-log">
    <div bind:this={inner}>
      {#if !noticed}
        <div class="card" data-testid="chat-notice">
          <p>이 기기의 Claude Code를 실행합니다. 질문과, Claude Code가 읽은 파일의 내용, 언어 서버의 답이 Anthropic으로 갑니다.</p>
          <button onclick={() => { onnoticed(); focus(); }}>확인</button>
        </div>
      {/if}
      {#if chat.state.earlier}
        <div class="card" data-testid="chat-earlier">
          <p>이 폴더에서 나눈 대화가 있습니다 ({when(chat.state.earlier)}).</p>
          <button onclick={() => choose(() => chat.resume())} data-testid="chat-resume">이어서</button>
          <button onclick={() => choose(() => chat.renew())} data-testid="chat-anew">새 대화</button>
        </div>
      {:else if chat.state.resumed && !chat.turns.length}
        <p class="hint" data-testid="chat-resumed">지난 대화를 잇습니다. 앱은 지난 글을 저장하지 않아 여기에 다시 보이지 못하지만, Claude Code는 기억합니다.</p>
      {:else if noticed && !chat.turns.length}
        <p class="hint">지금 보는 코드에 대해 물어보세요. 코드를 고르고 <kbd>⌥⏎</kbd>를 누르면 그 코드를 붙입니다.</p>
      {/if}

      {#each chat.turns as t (t)}
        <div class="turn" data-testid="chat-turn">
          <div class="q">
            <p use:written={t.text}></p>
            {#if t.attached?.path}<span class={["with", { warn: t.attached.secret }]} data-testid="chat-sent-with">{@render attachedWords(t.attached)}</span>{/if}
          </div>
          {#each parts(t.items) as p (p.at)}
            {#if p.kind === "text"}
              <div class="text" use:hold={p.view}></div>
            {:else if p.kind === "place"}
              {@const words = `${dotted(p.place.path)}:${p.place.from}${p.place.to > p.place.from ? `-${p.place.to}` : ""}`}
              {@const go = () => tour.press(t, p.at, -1)}
              <p class="text shown" data-testid="chat-place">보인 자리
                {#if p.fate === "gone"}
                  <span class="cite unknown" title={FATE_TITLE.gone} aria-current={tour.isNow(t, p.at) || undefined}>{words}</span>
                {:else}
                  <span class={["cite ok", { changed: p.fate === "changed" }]} role="button" tabindex="0" title={p.fate ? FATE_TITLE.changed : "코드에서 보기"}
                    aria-current={tour.isNow(t, p.at) || undefined} onclick={go} onkeydown={(e) => placeKey(e, go)}>{words}</span>
                {/if}
              </p>
            {:else}
              <details class="tools" data-testid="chat-tools">
                <summary class={{ denied: p.calls.some((c) => c.state === "denied") }}>{toolsLine(p.calls)}</summary>
                {#each p.calls as c}
                  <div class={["tool", c.state]} title={dotted(c.note)}>
                    <span class="name">{dotted(toolName(c))}</span>
                    <span class="target">{dotted(c.target)}</span>
                    {#if c.state === "denied"}<span class="state">거부됨</span>{:else if c.state === "failed"}<span class="state">실패</span>{/if}
                  </div>
                  {#if c.unanswered}<div class="told" data-testid="chat-unanswered">{unansweredWords(c)}</div>{/if}
                  {#if isLookup(c) && c.state === "done" && c.note}<div class="told" data-testid="chat-told">{dotted(c.note)}</div>{/if}
                {/each}
              </details>
            {/if}
          {/each}
          {#if t.phase !== "done"}
            <p class="wait" data-testid="chat-wait"><span class="spin"></span>
              {t.phase === "starting" ? "Claude Code를 켜고 확인하는 중…" : t.phase === "retry" ? `연결이 안 되어 다시 시도하는 중 (${t.retry})…` : "답하는 중…"}</p>
          {/if}
          {#if t.stopped}<p class="hint" data-testid="chat-stopped">멈췄습니다. 대화는 이어집니다.</p>{/if}
          {#if t.problem}
            <div class="card problem" role="alert" data-testid="chat-problem" data-code={t.problem.code}>
              <p>{dotted(t.problem.message)}</p>
              <p class="todo">{dotted(t.problem.todo)}</p>
            </div>
          {/if}
        </div>
      {/each}
    </div>
  </div>

  <footer>
    {#if problem && !cardSeen}<p class="warn line" role="status" data-testid="chat-problem-line">{dotted(problem.message)}</p>{/if}
    <p class="unseen" role="status" data-testid="chat-tour-told">{tour.told}</p>
    {#if tour.count > 1}
      <div class="tour" data-testid="chat-tour">
        <span>{tour.index ? `자리 ${tour.index}/${tour.count}` : `자리 ${tour.count}곳`}</span>
        <button class="icon" title="이전 자리 (⌥⌘K)" aria-label="이전 자리" onmousedown={stay} onclick={() => tour.step(-1)}>‹</button>
        <button class="icon" title="다음 자리 (⌥⌘J)" aria-label="다음 자리" onmousedown={stay} onclick={() => tour.step(1)}>›</button>
      </div>
    {/if}
    <div class="chips" data-testid="chat-chips">
      {#if attachError}
        <span class="chip warn">붙이지 못함: {dotted(attachError)}</span>
      {:else if kept}
        <span class="chip warn" data-testid="chat-kept">{dotted(kept)}</span>
      {:else if attached?.secret}
        <span class="chip warn" title="내용도, 이름도, 보이는 줄도 보내지 않습니다" data-testid="chat-secret">비밀 파일이라 붙이지 않음: {dotted(attached.path)}</span>
      {:else if attached?.path}
        <span class="chip" title={dotted(attached.path)} data-testid="chip-file"><span class="cut">{dotted(attached.path)}</span><button aria-label="파일 빼기" onclick={() => (out.file = context.path)}>×</button></span>
        {#if attached.visible}
          <span class="chip" data-testid="chip-visible">보이는 {lines(attached.visible)}<button aria-label="보이는 줄 빼기" onclick={() => (out.visible = context.path)}>×</button></span>
        {/if}
        {#if attached.selected}
          <span class="chip sel" data-testid="chip-selection">선택 {lines(attached.selected)}, {size(attached.bytes)}{attached.cut ? " 중 앞 64 KB만" : ""}<button aria-label="선택 빼기" onclick={() => (out.selection = selKey(context))}>×</button></span>
        {/if}
      {:else}
        <span class="none">{out.file && out.file === context.path ? "파일을 붙이지 않습니다" : ""}</span>
        {#if out.file && out.file === context.path}<button class="icon" onclick={() => (out.file = "")}>다시 붙이기</button>{/if}
      {/if}
    </div>
    {#if chat.error}<p class="error" role="alert" data-testid="chat-error">{dotted(chat.error)}</p>{/if}
    <div class="entry">
      <textarea bind:this={field} bind:value={chat.draft} {rows} onkeydown={onkey} data-testid="chat-input" aria-label="질문"
        placeholder={chat.state.earlier ? "이어서 할지 새로 할지 먼저 고르세요" : "질문 (⏎ 보내기, ⇧⏎ 줄바꿈)"} spellcheck="false"></textarea>
      {#if chat.busy}
        <button onclick={() => chat.stop()} data-testid="chat-stop">멈추기</button>
      {:else}
        <button onclick={send} disabled={!chat.draft.trim() || !!chat.state.earlier} data-testid="chat-send">보내기</button>
      {/if}
    </div>
  </footer>
</section>

<style>
  .chat {
    position: relative;
    display: flex;
    flex-direction: column;
    height: 100%;
    min-width: 0;
    background: var(--panel);
    border-left: 1px solid var(--panel-border);
    font-size: 13px;
  }
  .edge {
    position: absolute;
    left: -3px;
    top: 0;
    bottom: 0;
    width: 7px;
    cursor: col-resize;
    z-index: 3;
  }
  header {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 8px 6px 12px;
    border-bottom: 1px solid var(--panel-border);
  }
  .grow {
    flex: 1;
  }
  .icon {
    padding: 0 6px;
    font-size: 12px;
    line-height: 18px;
    background: none;
    border-color: transparent;
  }
  .icon:disabled {
    color: var(--dim);
  }
  .log {
    flex: 1;
    min-height: 0;
    overflow: hidden auto;
    padding: 10px 12px;
    -webkit-user-select: text;
    user-select: text;
    cursor: auto;
  }
  p {
    margin: 0;
  }
  .card {
    margin-bottom: 10px;
    padding: 8px 10px;
    line-height: 1.5;
    background: #2b2d3a;
    border: 1px solid #44475a;
    border-radius: 6px;
  }
  .card button {
    margin-top: 8px;
  }
  .card.problem {
    background: #3b3226;
    border-color: #6b5432;
  }
  .problem .todo {
    margin-top: 4px;
    color: var(--warn);
  }
  .hint {
    color: var(--muted);
    line-height: 1.6;
  }
  .turn {
    margin-bottom: 18px;
  }
  .q {
    margin-bottom: 8px;
    padding: 6px 10px;
    background: #343746;
    border-radius: 6px;
  }
  .q p {
    line-height: 1.5;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .with {
    display: block;
    margin-top: 2px;
    font-size: 11px;
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .warn {
    color: var(--warn);
  }
  .tools {
    margin: 4px 0 8px;
    font-size: 12px;
    color: var(--muted);
  }
  .tools summary.denied {
    color: var(--warn);
  }
  .tool {
    display: flex;
    gap: 8px;
    padding-left: 14px;
    line-height: 1.6;
  }
  .tool .name {
    flex: none;
    color: var(--dim);
  }
  .tool .target {
    min-width: 0;
    overflow-wrap: anywhere;
    font: 11px/1.7 ui-monospace, Menlo, monospace;
  }
  .tool .state {
    flex: none;
  }
  .tool.denied .state,
  .tool.failed .state {
    color: var(--warn);
  }
  .told {
    padding-left: 14px;
    font-size: 11px;
    line-height: 1.6;
    color: var(--dim);
    overflow-wrap: anywhere;
  }
  .shown {
    margin: 4px 0 8px;
    font-size: 12px;
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .wait {
    color: var(--muted);
  }
  .spin {
    display: inline-block;
    width: 10px;
    height: 10px;
    margin-right: 4px;
    border: 2px solid var(--dim);
    border-top-color: var(--accent);
    border-radius: 50%;
    animation: turn 0.8s linear infinite;
    vertical-align: -1px;
  }
  @keyframes turn {
    to {
      transform: rotate(360deg);
    }
  }
  footer {
    padding: 6px 8px 8px;
    border-top: 1px solid var(--panel-border);
  }
  .line {
    margin-bottom: 4px;
    font-size: 12px;
    line-height: 1.5;
  }
  .unseen {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .tour {
    display: flex;
    align-items: center;
    gap: 2px;
    margin-bottom: 4px;
    font-size: 12px;
    color: var(--muted);
  }
  .tour span {
    margin-right: 4px;
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    min-height: 22px;
    margin-bottom: 4px;
    font-size: 11px;
    color: var(--muted);
  }
  .chip {
    display: inline-flex;
    align-items: center;
    max-width: 100%;
    padding: 0 2px 0 7px;
    line-height: 20px;
    background: #2b2d3a;
    border: 1px solid #44475a;
    border-radius: 10px;
  }
  .chip.warn {
    padding-right: 7px;
    overflow-wrap: anywhere;
  }
  .chip.sel {
    color: var(--accent);
  }
  .cut {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .chip button {
    padding: 0 5px;
    line-height: 18px;
    color: var(--muted);
    background: none;
    border: none;
  }
  .chip button:hover {
    color: var(--fg);
  }
  .error {
    margin-bottom: 4px;
    font-size: 12px;
    color: var(--error);
  }
  .entry {
    display: flex;
    align-items: flex-end;
    gap: 6px;
  }
  textarea {
    flex: 1;
    min-width: 0;
    padding: 6px 8px;
    font: inherit;
    line-height: 1.45;
    color: var(--fg);
    background: #191a21;
    border: 1px solid #44475a;
    border-radius: 6px;
    resize: none;
    outline: none;
  }
  textarea:focus {
    border-color: var(--accent);
  }
  .entry button {
    flex: none;
    white-space: nowrap;
  }

  /* The answer's nodes are made in lib/answer.ts. */
  .text :global {
    .answer {
      line-height: 1.6;
      overflow-wrap: anywhere;
    }
    .answer p,
    .answer ul,
    .answer ol,
    .answer blockquote,
    .answer table {
      margin: 0 0 0.6em;
    }
    .answer ul,
    .answer ol {
      padding-left: 1.5em;
    }
    .answer li > p {
      margin: 0;
    }
    .answer blockquote {
      padding-left: 0.8em;
      color: #aab2dc;
      border-left: 2px solid #3c4060;
    }
    .answer hr {
      border: none;
      border-top: 1px solid #3c4060;
    }
    .answer table {
      display: block;
      overflow-x: auto;
      border-collapse: collapse;
    }
    .answer th,
    .answer td {
      padding: 1px 8px;
      text-align: left;
      border: 1px solid #3c4060;
      overflow-wrap: normal;
    }
    .cm-doc-h {
      margin: 0.7em 0 0.35em;
      font-size: 1.05em;
      font-weight: 600;
    }
    .cm-doc-raw {
      white-space: pre-wrap;
    }
    .cm-doc-code,
    .cm-doc-pre {
      font-family: var(--code-font-family);
      font-size: 12px;
      background: #343647;
      border-radius: 3px;
    }
    .cm-doc-code {
      padding: 0 3px;
    }
    .cm-doc-pre {
      margin: 0 0 0.6em;
      padding: 6px 8px;
      line-height: 1.5;
      overflow-x: auto;
      white-space: pre;
      background: #191a21;
    }
    .cm-doc-url,
    .cm-doc-img {
      color: #7f86ad;
    }
    .cite.ok {
      color: var(--accent);
      cursor: pointer;
      text-decoration: underline;
      text-decoration-color: #5c6a90;
      text-underline-offset: 3px;
    }
    .cite.ok:hover,
    .cite.ok:focus-visible {
      text-decoration-color: var(--accent);
    }
    .cite[aria-current] {
      background: #44475a;
      border-radius: 3px;
      box-shadow: 0 0 0 2px #44475a;
    }
    .cite.changed::after {
      content: " 이 자리를 적은 뒤 파일이 바뀌었습니다";
      display: inline-block;
      padding-left: 4px;
      font: 11px -apple-system, sans-serif;
      color: var(--warn);
    }
    .cite.unknown::after {
      content: " 확인 안 됨";
      padding-left: 2px;
      font: 11px -apple-system, sans-serif;
      color: var(--warn);
    }
  }
</style>

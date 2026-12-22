<script lang="ts">
  // What changed since the base, by declaration, in the side panel. Only the
  // rows in view are rendered. Keyboard: ↑↓ move (the change shows beside),
  // ⏎ opens it in the code, Space turns the change pane's page. The keys that
  // work from everywhere are in App.svelte.
  import { tick, untrack } from "svelte";
  import { needsReading, type Changes, type Entry, type Item, type Shown } from "../lib/changes.svelte";
  import { nameEnds, stateWords } from "../lib/changewords";

  interface Props {
    changes: Changes;
    trusted: boolean;
    ontrust: () => void;
    /** ⏎: the code of the item the keys are on */
    onopen: () => void;
    /** Space: a page of the change pane, 1 down, -1 up */
    onpage: (dir: 1 | -1) => void;
  }
  let { changes, trusted, ontrust, onopen, onpage }: Props = $props();

  const ROW = 22;
  let scrollTop = $state(0);
  let height = $state(400);
  let el = $state<HTMLDivElement>();
  let menuBox = $state<HTMLDivElement>();
  let pick = $state(0);

  const items = $derived(changes.items);
  const first = $derived(Math.max(0, Math.floor(scrollTop / ROW) - 10));
  const last = $derived(Math.min(items.length, Math.ceil((scrollTop + height) / ROW) + 10));
  const at = $derived(items.findIndex((i) => i.id === changes.cursor));
  const c = $derived(changes.counts);
  const set = $derived(changes.set);

  export function focus() {
    el?.focus();
  }

  $effect(() => {
    changes.visible = items.slice(first, last).flatMap((i) => ("entry" in i ? [i.entry.path] : []));
  });

  // Files above the ones on screen get their rows while one reads: the first
  // item on screen stays under the eye.
  let held: Item[] = [];
  $effect.pre(() => {
    const now = items;
    untrack(() => {
      if (!el || now === held) return;
      const was = held;
      held = now;
      const top = el.scrollTop;
      if (!top) return;
      const where = new Map(now.map((it, k) => [it.id, k]));
      for (let i = Math.floor(top / ROW); i < was.length; i++) {
        const j = where.get(was[i].id);
        if (j === undefined) continue;
        if (j !== i) tick().then(() => el && (el.scrollTop = top + (j - i) * ROW));
        return;
      }
    });
  });

  // The keys moved from elsewhere (next, mark): the item comes into view.
  $effect(() => {
    changes.cursor;
    untrack(() => tick().then(() => scrollInto(items.findIndex((i) => i.id === changes.cursor))));
  });

  function scrollInto(i: number) {
    if (!el || i < 0) return;
    const top = i * ROW;
    if (top < el.scrollTop) el.scrollTop = top;
    else if (top + ROW > el.scrollTop + el.clientHeight) el.scrollTop = top + ROW - el.clientHeight;
  }

  function activate(it: Item | undefined) {
    if (!it) return;
    if (it.t === "fold") {
      changes.select(it.id);
      changes.foldOpen = !changes.foldOpen;
    } else if (it.t === "file") changes.openFile(it.entry);
    else if (it.t === "row") changes.select(it.id);
  }

  function move(to: number, dir: 1 | -1) {
    let i = Math.min(items.length - 1, Math.max(0, to));
    if (items[i]?.t === "arrived") i += items[i + dir] ? dir : -dir;
    if (items[i]) changes.select(items[i].id);
  }

  function onkey(e: KeyboardEvent) {
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    const page = Math.max(1, Math.floor(height / ROW));
    const it = items[at];
    switch (e.key) {
      case "ArrowDown":
        move(at + 1, 1);
        break;
      case "ArrowUp":
        move(at < 0 ? 0 : at - 1, -1);
        break;
      case "Home":
        move(0, 1);
        break;
      case "End":
        move(items.length - 1, -1);
        break;
      case "PageDown":
        move(at + page, 1);
        break;
      case "PageUp":
        move(at - page, -1);
        break;
      case "Enter":
        if (it?.t === "row" && changes.pane) onopen(); // back from the code the change comes up first
        else activate(it);
        break;
      case " ":
        onpage(e.shiftKey ? -1 : 1);
        break;
      default:
        return;
    }
    e.preventDefault();
  }

  // ---- the base ----
  const short = (h: string) => h.slice(0, 7);
  const day = (at: number) => new Date(at * 1000).toLocaleString("ko-KR", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });

  async function toggleMenu() {
    pick = 0;
    changes.openMenu();
    if (changes.menu) {
      await tick();
      menuBox?.focus();
    }
  }
  function closeMenu() {
    changes.menu = false;
    el?.focus();
  }
  function choose(i: number) {
    const h = changes.commits?.[i]?.hash;
    if (!h) return;
    changes.setBase(h);
    el?.focus();
  }
  function menuKey(e: KeyboardEvent) {
    const n = changes.commits?.length ?? 0;
    if (e.key === "Escape") closeMenu();
    else if (e.key === "ArrowDown") pick = Math.min(n - 1, pick + 1);
    else if (e.key === "ArrowUp") pick = Math.max(0, pick - 1);
    else if (e.key === "Enter") choose(pick);
    else return;
    e.preventDefault();
    e.stopPropagation();
    tick().then(() => menuBox?.querySelector(".commit.sel")?.scrollIntoView({ block: "nearest" }));
  }

  // ---- words ----
  function tally(e: Entry): string {
    if (e.status === "left") return "더는 다르지 않음";
    if (e.status === "failed") return "읽지 못함";
    if (e.status === "wait") return e.loading ? "…" : e.section === "fold" ? foldWord(e) : e.eager ? "…" : "나누지 않음";
    if (e.file.kind === "unknown") return "알 수 없음";
    if (e.section === "fold") return foldWord(e);
    const rows = e.rows.filter((s) => s.state !== "left");
    return `${rows.filter((s) => s.state === "read").length}/${rows.length}`;
  }
  const foldWord = (e: Entry) => ({ lock: "잠금 파일", lineEndings: "줄 끝만", renamed: "이름만", "": "" })[e.file.fold];
  const mark = (e: Entry, s: Shown) =>
    e.file.kind === "unknown" ? "?" : ({ unread: "●", again: "◐", reverted: "↩", gone: "×", read: "✓", left: "·" })[s.state];
  const name = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  /** The names of the files, or of the declarations of one file, just above and below item i. */
  function beside(i: number): string[] {
    const own = (it: Item) => (it.t === "file" ? name(it.entry.path) : it.t === "row" ? it.shown.row.label : "");
    return [-1, 1].flatMap((d) => {
      for (let j = i + d; items[j] && Math.abs(j - i) < 200; j += d) {
        if (items[j].t === items[i].t) return [own(items[j])];
        if (items[i].t === "row") break;
      }
      return [];
    });
  }
  const dir = (p: string) => p.slice(0, p.lastIndexOf("/") + 1);
</script>

<!-- What tells rows apart is at the end: without room, what is before it gives way first. -->
{#snippet named(before: string, own: string, beside: string[])}
  {@const ends = nameEnds(own, beside)}
  {#if before}<span class="dir">{before}</span>{/if}<span class="head">{ends[0]}</span><span class="end">{ends[1]}</span>
{/snippet}

<div class="inbox" data-testid="change-inbox">
  {#if set?.state === "ok" || set?.state === "noBase"}
    <div class="base">
      <button class="pick" onclick={toggleMenu} title="무엇부터의 변경을 볼지 고르기" aria-expanded={changes.menu} data-testid="change-base">
        {#if set.state === "noBase"}기준을 고르세요{:else if set.base}기준 <code>{short(set.base)}</code>{:else}기준 없음{/if} ▾
      </button>
      {#if set.state === "ok"}
        <span class="dim" data-testid="change-ahead">
          {#if !set.base}커밋이 없어 모두 새 파일입니다{:else if set.ahead > 0}기준 뒤 커밋 {set.ahead}개{:else if set.ahead < 0}기준이 최근 커밋 100개 안에 없습니다{/if}
        </span>
      {/if}
      <span class="grow"></span>
      {#if changes.scanning}<span class="spin" title="바뀐 것을 찾는 중"></span>{/if}
    </div>
    {#if changes.menu}
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div class="backdrop" onmousedown={closeMenu}></div>
      <div class="menu" bind:this={menuBox} tabindex="-1" role="listbox" aria-label="기준 커밋" onkeydown={menuKey} data-testid="change-commits">
        {#if !changes.commits}
          <p class="note"><span class="spin"></span> 커밋을 읽는 중…</p>
        {:else if !changes.commits.length}
          <p class="note">커밋이 없습니다.</p>
        {:else}
          {#each changes.commits as k, i (k.hash)}
            <!-- svelte-ignore a11y_click_events_have_key_events -->
            <div class={["commit", { sel: i === pick, now: k.hash === set.base }]} role="option" aria-selected={i === pick} tabindex="-1"
              title={`${k.hash}\n${k.author}`} onmousemove={() => (pick = i)} onclick={() => choose(i)}>
              <span class="subject">{#if i === 0}<b>여기서 새로 시작</b>{" · "}{/if}{k.subject || "(제목 없음)"}</span>
              <span class="dim"><code>{short(k.hash)}</code>{k.hash === set.base ? " · 지금 기준" : ""} · {day(k.at)} · {k.author}</span>
            </div>
          {/each}
        {/if}
      </div>
    {/if}
  {/if}

  {#if changes.error}
    <p class="note error">바뀐 것을 찾지 못했습니다: {changes.error} <button onclick={() => changes.rescan()}>다시</button></p>
  {/if}
  {#if !set}
    {#if !changes.error}<p class="note"><span class="spin"></span> 바뀐 것을 찾는 중…</p>{/if}
  {:else if set.state === "untrusted"}
    <div class="note" data-testid="change-untrusted">
      <p>변경함을 켜려면 이 폴더를 신뢰해야 합니다. 커밋된 파일의 옛 내용을 git에서 읽습니다.</p>
      {#if !trusted}<button onclick={ontrust}>신뢰하고 켜기</button>{/if}
    </div>
  {:else if set.state === "none"}
    <p class="note">git 저장소가 아니라 무엇이 바뀌었는지 알 수 없습니다. {set.reason}</p>
  {:else if set.state === "noBase"}
    <div class="note" data-testid="change-nobase">
      <p>{set.reason || "저장한 기준 커밋을 읽지 못했습니다."}</p>
      <button onclick={toggleMenu}>기준 고르기</button>
    </div>
  {:else if set.state === "failed"}
    <p class="note error">바뀐 것을 찾지 못했습니다: {set.reason} <button onclick={() => changes.rescan()}>다시</button></p>
  {:else}
    <div class="counts" data-testid="change-counts">
      {#if changes.allRead && (c.read || c.folded)}
        <b class="done" data-testid="change-all-read">모두 읽었습니다</b>{#if c.read}<span>읽음 {c.read}</span>{/if}
      {:else if changes.allRead}
        <span>기준 뒤로 바뀐 것이 없습니다</span>
      {:else}
        <span>안 읽음 <b>{c.unread}</b></span><span>읽음 {c.read}</span><span class={{ warn: c.unknown }}>알 수 없음 {c.unknown}</span>
        {#if c.waiting}<span>아직 나누지 않은 파일 {c.waiting}개</span>{/if}
        {#if c.checking}<span>다시 보는 파일 {c.checking}개</span>{/if}
        {#if c.skipped}<span class="warn">너무 많아 뺀 파일 {c.skipped.toLocaleString()}개</span>{/if}
      {/if}
    </div>
    {#if set.marksProblem}<p class="line warn">{set.marksProblem}</p>{/if}
    {#each set.notes as n}<p class="line dim">{n}</p>{/each}
  {/if}

  <!-- one place for the keys, also while there is nothing to list -->
  <div class="list" role="tree" tabindex="0" aria-label="변경" bind:this={el} bind:clientHeight={height}
    onscroll={() => (scrollTop = el!.scrollTop)} onkeydown={onkey} data-testid="change-list">
    <div class="spacer" style:height="{items.length * ROW}px">
      {#each items.slice(first, last) as it, k (it.id)}
        {@const here = first + k === at}
        <!-- keys are handled by the list (roving focus) -->
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <div class={["row", it.t, { focused: here, shown: here && changes.pane }]} role="treeitem" tabindex="-1" aria-selected={here}
          style:top="{(first + k) * ROW}px" data-path={"entry" in it ? it.entry.path : undefined}
          data-key={it.t === "row" ? it.shown.row.key : undefined} data-state={it.t === "row" ? it.shown.state : undefined}
          onclick={() => activate(it)}>
          {#if it.t === "file"}
            {@const e = it.entry}
            <span class={["name", { left: e.status === "left" }]} title={e.file.oldPath ? `${e.path}\n옛 이름: ${e.file.oldPath}` : e.path}>{@render named(dir(e.path), name(e.path), beside(first + k))}</span>
            {#if e.status !== "left" && e.file.kind !== "unknown" && e.status !== "failed" && (e.status === "wait" || e.rows.some((s) => needsReading(s) || (e.section === "fold" && s.state !== "read")))}
              <button class="all" tabindex="-1" onclick={(ev) => { ev.stopPropagation(); changes.markFile(e); }} title="{e.path}의 바뀐 것을 모두 읽음으로 표시">이 파일 모두 읽음</button>
            {/if}
            <span class={["tally", { warn: e.status === "failed" || e.file.kind === "unknown" }]} title={e.reason || undefined}>{tally(e)}</span>
          {:else if it.t === "row"}
            {@const s = it.shown}
            {@const words = stateWords(it.entry, s)}
            <span class={["mark", s.state]}>{mark(it.entry, s)}</span>
            <span class={["name", s.state]} title={[...(it.far ? [it.entry.path] : []), ...s.row.container, s.row.label].join(" › ")}>{@render named((it.far ? [it.entry.path] : s.row.container).map((x) => x + " › ").join(""), s.row.label, beside(first + k))}</span>
            {#if words}<span class={["word", s.state]}>{words}</span>{/if}
          {:else if it.t === "arrived"}
            <span class="dim">새로 들어옴</span>
          {:else}
            <span class="twisty">{changes.foldOpen ? "▾" : "▸"}</span><span title="공백, 줄 끝, 이름만 바뀐 것과 잠금 파일">접어 둔 것 {it.n}</span>
          {/if}
        </div>
      {/each}
    </div>
  </div>
</div>

<style>
  .inbox {
    position: relative;
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .base,
  .counts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 2px 8px;
    padding: 4px 8px 0 12px;
    font-size: 12px;
    color: var(--muted);
  }
  .counts {
    padding-bottom: 6px;
    border-bottom: 1px solid var(--panel-border);
  }
  .counts b {
    color: var(--fg);
  }
  .counts .done {
    color: #95f38b;
  }
  .line {
    margin: 0;
    padding: 3px 12px;
    font-size: 12px;
    line-height: 1.4;
    overflow-wrap: anywhere;
  }
  code {
    font: 11px ui-monospace, Menlo, monospace;
  }
  .pick {
    margin-left: -6px;
    padding: 0 6px;
    line-height: 20px;
    background: none;
    border-color: transparent;
  }
  .grow {
    flex: 1;
  }
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 19;
  }
  .menu {
    position: absolute;
    top: 28px;
    left: 6px;
    right: 6px;
    z-index: 20;
    max-height: min(420px, 80%);
    padding: 4px;
    overflow: auto;
    background: #2b2d3a;
    border: 1px solid #44475a;
    border-radius: 6px;
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.5);
    outline: none;
  }
  .commit {
    display: flex;
    flex-direction: column;
    padding: 3px 8px;
    font-size: 12px;
    line-height: 1.5;
    border-radius: 4px;
  }
  .commit.sel {
    background: #3b4a6b;
  }
  .commit.sel .dim {
    color: var(--muted);
  }
  .commit > span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .note {
    margin: 0;
    padding: 12px;
    line-height: 1.5;
    color: var(--muted);
  }
  .note p {
    margin: 0 0 8px;
  }
  .dim,
  .dir {
    color: var(--dim);
  }
  .warn {
    color: var(--warn);
  }
  .error {
    color: var(--error);
  }
  .list {
    flex: 1;
    min-height: 0;
    overflow: hidden auto;
    outline: none;
  }
  .spacer {
    position: relative;
  }
  .row {
    position: absolute;
    left: 0;
    right: 0;
    display: flex;
    align-items: center;
    gap: 6px;
    height: 22px;
    padding: 0 8px 0 18px;
    line-height: 22px;
    white-space: nowrap;
  }
  .row.file,
  .row.arrived,
  .row.fold {
    padding-left: 8px;
  }
  .row.file {
    color: var(--muted);
  }
  .row.shown {
    background: var(--row-active);
  }
  .list:focus .row.focused {
    background: var(--row-focus);
    box-shadow: inset 2px 0 0 var(--accent);
  }
  .name {
    display: flex;
    flex: 1;
    min-width: 0;
    height: 22px;
    overflow: hidden;
  }
  .name > span {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    white-space: pre;
    text-overflow: ellipsis;
  }
  .name > .dir {
    flex-shrink: 1000000;
  }
  .name > .end {
    flex-shrink: 0;
  }
  .name.read,
  .word,
  .tally {
    color: var(--muted);
  }
  .name.left {
    color: var(--dim);
    text-decoration: line-through;
  }
  .word,
  .tally {
    flex: none;
    font-size: 11px;
  }
  .word.again,
  .word.reverted,
  .word.gone,
  .tally.warn {
    color: var(--warn);
  }
  .mark {
    flex: none;
    width: 14px;
    text-align: center;
    color: var(--accent);
    font-size: 11px;
  }
  .mark.again,
  .mark.reverted,
  .mark.gone {
    color: var(--warn);
  }
  .mark.read {
    color: #95f38b;
  }
  .mark.left {
    color: var(--dim);
  }
  .twisty {
    width: 14px;
    color: var(--dim);
    font-size: 11px;
  }
  .all {
    display: none;
    flex: none;
    padding: 0 6px;
    font-size: 11px;
    line-height: 16px;
  }
  .row:hover .all,
  .row.focused .all {
    display: block;
  }
  .spin {
    display: inline-block;
    width: 10px;
    height: 10px;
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
</style>

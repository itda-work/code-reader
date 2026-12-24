<script lang="ts">
  // What changed since the base, by declaration, in the side panel. Only the
  // rows in view are rendered. Keyboard: ↑↓ move (the change shows beside),
  // ⏎ opens it in the code, Space turns the change pane's page. The keys that
  // work from everywhere are in App.svelte.
  //
  // The menu at the top chooses what is read: from a commit to the work tree,
  // or what one commit, or several that follow each other, changed. The kept
  // texts are deleted there too, so it opens whatever the folder is.
  import { tick, untrack } from "svelte";
  import { FIRST_COMMITS, needsReading, type Changes, type Entry, type Item, type Shown } from "../lib/changes.svelte";
  import { nameEnds, shortHash as short, sizeWords, stateWords } from "../lib/changewords";
  import { dotted, signed } from "../lib/paint";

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
  // the commits chosen in the menu: from the one the keys are on to the other end
  let pick = $state(0);
  let far = $state(0);
  /** the delete button the keys are on */
  let about = $state<"" | "here" | "all">("");
  /** deleting all was asked for once; the second time does it */
  let sure = $state(false);
  /** where the pointer was last: a list that moves under a still pointer chooses nothing */
  let pointer = "";
  const several = $derived(Math.abs(pick - far) + 1);
  const chosen = (i: number) => i >= Math.min(pick, far) && i <= Math.max(pick, far);

  const items = $derived(changes.items);
  const first = $derived(Math.max(0, Math.floor(scrollTop / ROW) - 10));
  const last = $derived(Math.min(items.length, Math.ceil((scrollTop + height) / ROW) + 10));
  const at = $derived(items.findIndex((i) => i.id === changes.cursor));
  const c = $derived(changes.counts);
  const set = $derived(changes.set);
  const range = $derived(changes.range);
  /** there is a base, or one to choose */
  const known = $derived(set?.state === "ok" || set?.state === "noBase");
  const reading = $derived(new Set(range?.all.map((k) => k.hash)));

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
      case "Escape": // with the change pane open it closes that (App.svelte)
        if (!range) return;
        toWork();
        break;
      default:
        return;
    }
    e.preventDefault();
  }

  // ---- the base ----
  const day = (at: number) => new Date(at * 1000).toLocaleString("ko-KR", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });

  export async function toggleMenu() {
    pick = far = 0;
    about = pointer = "";
    sure = false;
    const opened = changes.openMenu();
    if (!changes.menu) return el?.focus();
    await tick();
    menuBox?.focus();
    const i = await opened;
    pick = far = i;
    await tick();
    menuBox?.querySelector(".commit.at")?.scrollIntoView({ block: "center" });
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
  /** What the chosen commits changed, and nothing after them. */
  function readChosen() {
    const all = changes.commits?.slice(Math.min(pick, far), Math.max(pick, far) + 1);
    if (!all?.length) return;
    changes.readCommits(all);
    el?.focus();
  }
  function toWork() {
    changes.toWork();
    el?.focus();
  }
  function pointAt(e: MouseEvent, i: number) {
    const was = pointer;
    pointer = `${e.screenX},${e.screenY}`;
    if (was && was !== pointer && several === 1 && !e.shiftKey) pick = far = i;
  }
  function clickCommit(e: MouseEvent, i: number) {
    if (e.shiftKey) pick = i;
    else if (several > 1) pick = far = i; // several were chosen: a click ends that, and does not move the base unasked
    else choose(i);
  }
  async function more() {
    const at = changes.commits?.[pick]?.hash;
    menuBox?.focus(); // the button goes away
    await changes.listMore();
    const i = changes.commits?.findIndex((k) => k.hash === at) ?? -1;
    if (several === 1) pick = far = Math.max(0, i);
  }
  async function clear(e: MouseEvent, all: boolean) {
    if (e.detail > 1) return; // the second half of a double click
    if (all && !sure) {
      (e.currentTarget as HTMLElement).focus(); // a click alone does not, in this web view
      sure = true;
      return;
    }
    menuBox?.focus();
    await changes.clearTexts(all);
  }
  /** The web view does not go to buttons with Tab by itself. */
  function nextStop(dir: 1 | -1) {
    const stops = [menuBox!, ...menuBox!.querySelectorAll<HTMLElement>(".texts button:not(:disabled)")];
    const i = Math.max(0, stops.indexOf(document.activeElement as HTMLElement));
    stops[(i + dir + stops.length) % stops.length].focus();
  }
  function menuKey(e: KeyboardEvent) {
    const n = changes.commits?.length ?? 0;
    const go = (to: number) => {
      pick = Math.min(Math.max(0, n - 1), Math.max(0, to));
      if (!e.shiftKey) far = pick;
    };
    if (e.metaKey || e.ctrlKey) return;
    const button = (e.target as HTMLElement).closest("button");
    if (button && e.key.startsWith("Arrow")) menuBox?.focus();
    if (e.key === "Escape") sure ? (sure = false) : closeMenu();
    else if (e.key === "Tab") nextStop(e.shiftKey ? -1 : 1);
    else if (e.key === "Home") go(0);
    else if (e.key === "End") go(n - 1);
    else if (e.key === "ArrowDown") {
      if (pick >= n - 1 && n >= FIRST_COMMITS && !changes.more) more();
      else go(pick + 1);
    }
    else if (e.key === "ArrowUp") go(pick - 1);
    else if (e.key === "Enter") {
      if (button && !e.repeat && !e.altKey) return; // the button's own; held down it is one press
      if (button || e.repeat) {}
      else if (e.altKey || several > 1) readChosen();
      else choose(pick);
    } else return;
    e.preventDefault();
    e.stopPropagation();
    tick().then(() => menuBox?.querySelector(".commit.at")?.scrollIntoView({ block: "nearest" }));
  }

  // ---- words ----
  const failed = $derived(range ? "이 커밋이 바꾼 것을 알 수 없습니다" : "바뀐 것을 찾지 못했습니다");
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

<!-- What tells rows apart is at the end: without room, what is before it gives way first.
     The end has no room for numbers either; they are in the title of the row. -->
{#snippet named(before: string, own: string, beside: string[])}
  {@const at = nameEnds(own, beside)[0].length}
  {#if before}<span class="dir">{signed(before)}</span>{/if}<span class="head">{signed(own, 0, at)}</span><span class="end">{signed(own, at)}</span>
{/snippet}

<div class={["inbox", { "of-commits": range }]} data-testid="change-inbox">
  {#if range}
    <div class="base" data-testid="change-range">
      <button class="pick" onclick={toggleMenu} title="무엇을 읽을지 고르기 (⇧⌘0)" aria-expanded={changes.menu} data-testid="change-base">
        {#if range.n > 1 && (set?.state === "failed" || changes.error)}고른 커밋 {range.n}개{:else if range.n > 1}커밋 {range.n}개 <code>{short(range.first.hash)}…{short(range.last.hash)}</code>{:else}커밋 <code>{short(range.last.hash)}</code>{/if} ▾
      </button>
      {#if changes.scanning}<span class="spin" title="바뀐 것을 찾는 중"></span>{/if}
      <button class="back" onclick={toWork} title="작업 트리의 변경함으로 돌아가기 (변경 면이 닫힌 목록에서 esc)" data-testid="change-to-work">작업 트리로</button>
      <span class="subject" title={dotted(range.n > 1 ? `${range.first.subject}\n…\n${range.last.subject}` : range.last.subject)}>{dotted(range.last.subject) || "(제목 없음)"}</span>
    </div>
  {:else}
  <div class="base">
    <button class="pick" onclick={toggleMenu} title={known ? "무엇부터의 변경을 볼지 고르기 (⇧⌘0)" : "읽은 글 사본의 크기를 보고 지우기 (⇧⌘0)"} aria-expanded={changes.menu} data-testid="change-base">
      {#if !set && !changes.error}기준{:else if !known}읽은 글 사본{:else if set?.state === "noBase"}기준을 고르세요{:else if set?.base}기준 <code>{short(set.base)}</code>{:else}기준 없음{/if} ▾
    </button>
    {#if set?.state === "ok"}
      <span class="dim" data-testid="change-ahead">
        {#if !set.base}커밋이 없어 모두 새 파일입니다{:else if set.ahead > 0}기준 뒤 커밋 {set.ahead}개{:else if set.ahead < 0}기준이 최근 커밋 100개 안에 없습니다{/if}
      </span>
    {/if}
    <span class="grow"></span>
    {#if changes.scanning}<span class="spin" title="바뀐 것을 찾는 중"></span>{/if}
  </div>
  {/if}
  {#if changes.menu}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div class="backdrop" onmousedown={closeMenu}></div>
    <div class="menu" bind:this={menuBox} tabindex="-1" role="listbox" aria-label="커밋" aria-multiselectable="true" onkeydown={menuKey} data-testid="change-commits">
      {#if changes.commits?.length}
      <p class="help" data-testid="change-menu-help">
        {#if several > 1}
          <span><kbd>⏎</kbd> 고른 커밋 {several}개가 바꾼 것만</span><span><kbd>↑</kbd><kbd>↓</kbd> 하나만 고르기</span>
        {:else}
          <span><kbd>⏎</kbd> 여기부터 작업 트리까지</span><span><kbd>⌥⏎</kbd> 이 커밋이 바꾼 것만</span><span><kbd>⇧↑</kbd><kbd>⇧↓</kbd> 이어진 여러 커밋 고르기</span>
        {/if}
      </p>
      {/if}
      <div class="commits">
      {#if changes.noCommits}
        <p class="note" data-testid="change-no-commits">{dotted(changes.noCommits)}</p>
      {:else if !changes.commits}
        <p class="note"><span class="spin"></span> 커밋을 읽는 중…</p>
      {:else if !changes.commits.length}
        <p class="note">커밋이 없습니다.</p>
      {:else}
        {#each changes.commits as k, i (k.hash)}
          <!-- svelte-ignore a11y_click_events_have_key_events -->
          <div class={["commit", { sel: chosen(i), at: i === pick }]} role="option" aria-selected={chosen(i)} tabindex="-1"
            title={`${k.hash}\n${dotted(k.author)}`} onmousemove={(e) => pointAt(e, i)} onclick={(e) => clickCommit(e, i)}>
            <span class="subject">{#if i === 0}<b>여기서 새로 시작</b>{" · "}{/if}{dotted(k.subject) || "(제목 없음)"}</span>
            <span class="dim"><code>{short(k.hash)}</code>{#if reading.has(k.hash)}{" · "}<b class="now">읽는 중</b>{:else if !range && k.hash === set?.base}{" · "}<b class="now">지금 기준</b>{/if}{#if changes.done.has(k.hash)}{" · "}<b class="done">다 읽음</b>{/if}{k.parents.length > 1 ? " · 병합" : ""} · {day(k.at)} · {dotted(k.author)}</span>
            {#if i === pick}
              <button class="only" tabindex="-1" onclick={(e) => { e.stopPropagation(); readChosen(); }} data-testid="change-only">{several > 1 ? `이 커밋 ${several}개` : "이 커밋만"}</button>
            {/if}
          </div>
        {/each}
        {#if !changes.more && changes.commits.length >= FIRST_COMMITS}
          <button class="more" tabindex="-1" onclick={more} data-testid="change-more">더 보기</button>
        {/if}
      {/if}
      </div>
      {#if changes.sizes}
        <div class="texts" data-testid="change-texts">
          <span class="wide">읽은 글 사본 {sizeWords(changes.sizes.here)} · 모든 저장소 {sizeWords(changes.sizes.all)}</span>
          <button tabindex="-1" class={{ on: about === "here" }} disabled={!changes.sizes.here} onclick={(e) => clear(e, false)} onfocus={() => (about = "here")} onblur={() => (about = "")}
            title="이 저장소에서 읽은 글의 사본을 지웁니다">지우기</button>
          <button tabindex="-1" class={{ sure, on: about === "all" }} disabled={!changes.sizes.all} onclick={(e) => clear(e, true)} onfocus={() => (about = "all")} onblur={() => { about = ""; sure = false; }}
            title="모든 저장소에서 읽은 글의 사본을 지웁니다">{sure ? "정말 모두 지우기" : "모두 지우기"}</button>
          {#if changes.sizes.all && !about}<span><kbd>⇥</kbd> 지우는 단추로</span>{/if}
          <span class="wide" role="status" data-testid="change-texts-help">
            {#if sure}모든 저장소의 사본 {sizeWords(changes.sizes.all)}를 지우며 되돌릴 수 없습니다. <kbd>⏎</kbd> 한 번 더 누르면 지웁니다. <kbd>esc</kbd> 그만두기{:else}
            {#if about === "here"}<kbd>⏎</kbd> 이 저장소의 사본 {sizeWords(changes.sizes.here)}를 지웁니다.{:else if about === "all"}<kbd>⏎</kbd> 모든 저장소의 사본 {sizeWords(changes.sizes.all)}를 지울지 묻습니다.{/if}
            지워도 읽음 표시는 남습니다. 읽은 뒤 바뀐 줄만 따로 볼 수 없게 됩니다.{/if}
          </span>
        </div>
      {/if}
    </div>
  {/if}

  {#if changes.error}
    <p class="note error">{failed}: {dotted(changes.error)} <button onclick={() => changes.rescan()}>다시</button></p>
  {/if}
  {#if !set}
    {#if !changes.error}<p class="note"><span class="spin"></span> 바뀐 것을 찾는 중…</p>{/if}
  {:else if set.state === "untrusted"}
    <div class="note" data-testid="change-untrusted">
      <p>변경함을 켜려면 이 폴더를 신뢰해야 합니다. 커밋된 파일의 옛 내용을 git에서 읽습니다.</p>
      {#if !trusted}<button onclick={ontrust}>신뢰하고 켜기</button>{/if}
    </div>
  {:else if set.state === "none"}
    <p class="note">git 저장소가 아니라 무엇이 바뀌었는지 알 수 없습니다. {dotted(set.reason ?? "")}</p>
  {:else if set.state === "noBase"}
    <div class="note" data-testid="change-nobase">
      <p>{dotted(set.reason || "저장한 기준 커밋을 읽지 못했습니다.")}</p>
      <button onclick={toggleMenu}>기준 고르기</button>
    </div>
  {:else if set.state === "failed"}
    <p class="note error" data-testid="change-failed">{failed}: {dotted(set.reason ?? "")} <button onclick={() => changes.rescan()}>다시</button></p>
    {#each set.notes as n}<p class="line dim">{dotted(n)}</p>{/each}
  {:else}
    <div class="counts" data-testid="change-counts">
      {#if changes.allRead && (c.read || c.folded)}
        <b class="done" data-testid="change-all-read">{changes.doneWords}</b>{#if c.read}<span>읽음 {c.read}</span>{/if}
      {:else if changes.allRead}
        <span>{range ? "바뀐 것이 없습니다" : "기준 뒤로 바뀐 것이 없습니다"}</span>
      {:else}
        <span>안 읽음 <b>{c.unread}</b></span><span>읽음 {c.read}</span><span class={{ warn: c.unknown }}>알 수 없음 {c.unknown}</span>
        {#if c.waiting}<span>아직 나누지 않은 파일 {c.waiting}개</span>{/if}
        {#if c.checking}<span>다시 보는 파일 {c.checking}개</span>{/if}
        {#if c.skipped}<span class="warn">너무 많아 뺀 파일 {c.skipped.toLocaleString()}개</span>{/if}
      {/if}
    </div>
    {#if set.marksProblem}<p class="line warn">{dotted(set.marksProblem)}</p>{/if}
    {#each set.notes as n}<p class="line dim">{dotted(n)}</p>{/each}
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
            <span class={["name", { left: e.status === "left" }]} title={dotted(e.file.oldPath ? `${e.path}\n옛 이름: ${e.file.oldPath}` : e.path)}>{@render named(dir(e.path), name(e.path), beside(first + k))}</span>
            {#if e.status !== "left" && e.file.kind !== "unknown" && e.status !== "failed" && (e.status === "wait" || e.rows.some((s) => needsReading(s) || (e.section === "fold" && s.state !== "read")))}
              <button class="all" tabindex="-1" onclick={(ev) => { ev.stopPropagation(); changes.markFile(e); }} title="{dotted(e.path)}의 바뀐 것을 모두 읽음으로 표시">이 파일 모두 읽음</button>
            {/if}
            <span class={["tally", { warn: e.status === "failed" || e.file.kind === "unknown" }]} title={dotted(e.reason ?? "") || undefined}>{tally(e)}</span>
          {:else if it.t === "row"}
            {@const s = it.shown}
            {@const words = stateWords(it.entry, s)}
            <span class={["mark", s.state]}>{mark(it.entry, s)}</span>
            <span class={["name", s.state]} title={dotted([...(it.far ? [it.entry.path] : []), ...s.row.container, s.row.label].join(" › "))}>{@render named((it.far ? [it.entry.path] : s.row.container).map((x) => x + " › ").join(""), s.row.label, beside(first + k))}</span>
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
  .counts .done,
  .commit .done {
    color: #95f38b;
  }
  .commit .now {
    color: var(--fg);
  }
  .texts .sure {
    color: var(--warn);
    border-color: var(--warn);
  }
  .texts .on {
    outline: 2px solid var(--accent);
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
    display: flex;
    flex-direction: column;
    max-height: min(480px, 85%);
    padding: 4px;
    background: #2b2d3a;
    border: 1px solid #44475a;
    border-radius: 6px;
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.5);
    outline: none;
  }
  .help,
  .texts {
    display: flex;
    flex: none;
    flex-wrap: wrap;
    align-items: center;
    gap: 2px 10px;
    margin: 0;
    padding: 4px 8px 6px;
    font-size: 11px;
    line-height: 1.5;
    color: var(--muted);
  }
  .texts {
    gap: 4px 6px;
    padding: 6px 8px 4px;
    border-top: 1px solid #44475a;
  }
  .texts .wide {
    flex-basis: 100%;
  }
  .texts button,
  .more {
    padding: 0 6px;
    font-size: 11px;
    line-height: 18px;
  }
  button:disabled {
    opacity: 0.5;
  }
  .commits {
    flex: 1;
    min-height: 0;
    overflow: auto;
  }
  .more {
    display: block;
    margin: 4px 8px;
  }
  .only {
    position: absolute;
    right: 6px;
    bottom: 3px;
    padding: 0 6px;
    font-size: 11px;
    line-height: 16px;
  }
  .of-commits .base {
    column-gap: 2px;
    padding-bottom: 4px;
    background: #2f3350;
    box-shadow: inset 3px 0 0 #bd93f9;
  }
  .of-commits .base .subject {
    flex-basis: 100%;
    overflow: hidden;
    color: var(--fg);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .back {
    margin-left: auto;
    padding: 0 6px;
    font-size: 11px;
    line-height: 18px;
  }
  .commit {
    position: relative;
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
  .commit.sel.at {
    box-shadow: inset 2px 0 0 var(--accent);
  }
  .commit.at .dim {
    padding-right: 84px;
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

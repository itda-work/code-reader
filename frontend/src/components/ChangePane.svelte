<script lang="ts">
  // One change of the inbox, over the code surface: the whole declaration in
  // the code font, with the removed lines in their place. Only the lines in
  // view are rendered; every line has the code's line height and none wraps.
  import { untrack } from "svelte";
  import type { Entry, Shown, Since } from "../lib/changes.svelte";
  import { changeWords, classWord, nameEnds, sizeWords } from "../lib/changewords";
  import { paneLines, placeOf, textOf } from "../lib/changeview";
  import { languageFor } from "../lib/cm/langs";
  import { COLOURED, dotted, LINE_DRAWN, Painted, plain, signed, stats } from "../lib/paint";
  import type { Language } from "@codemirror/language";

  interface Props {
    entry: Entry;
    /** null: the keys are on the file's name */
    shown: Shown | null;
    lineHeight: number;
    /** the change since it was read, for a row that was read once */
    since?: Since | null;
    /** shown from the base all the same */
    fromBase?: boolean;
    /** of commits, not of the work tree */
    commits?: boolean;
    onturn?: () => void;
    onmark: () => void;
    onopen: () => void;
    onclose: () => void;
  }
  let { entry, shown, lineHeight, since = null, fromBase = false, commits = false, onturn, onmark, onopen, onclose }: Props = $props();

  let box = $state<HTMLDivElement>();
  let scrollTop = $state(0);
  let height = $state(600);
  let lang = $state.raw<Language | null>(null);

  // Every scan makes `shown` and the entry's file anew. What is costly below
  // hangs on values that stay equal, so a file that did not move is not drawn again.
  const row = $derived(shown?.row ?? null);
  const path = $derived(entry.path);
  const here = $derived(!!shown && shown.state !== "left");
  const view = $derived(since?.state === "ok" && !fromBase ? since.view : null);
  const change = $derived(view ? view.change : row?.change ?? null);
  const units = $derived(view ? view.units : entry.units);
  const sides = $derived(since?.state === "wait" ? null : view?.sides ?? entry.sides);
  /** the row is the file itself */
  const whole = $derived(row?.key === "" && !change);
  const lines = $derived(sides && here && (change || whole) ? paneLines(change, whole ? null : units, sides) : []);
  const oldText = $derived(sides ? textOf(sides, "old") : null);
  const newText = $derived(sides ? textOf(sides, "new") : null);
  const painted = $derived({ old: new Painted(oldText ?? "", lang), new: new Painted(newText ?? "", lang) });
  const first = $derived(Math.max(0, Math.floor(scrollTop / lineHeight) - 10));
  const last = $derived(Math.min(lines.length, Math.ceil((scrollTop + height) / lineHeight) + 10));
  const digits = $derived(Math.max(3, String(lines.reduce((m, l) => Math.max(m, l.oldNo, l.newNo), 0)).length));
  // wide signs take two places
  const widest = $derived(lines.reduce((m, l) => Math.max(m, l.text.length < m / 2 ? 0 : l.text.slice(0, LINE_DRAWN).replace(/\t/g, "    ").replace(/[\u1100-\uffdc]/g, "  ").length), 0));
  const words = $derived(view ? classWord(view.change) : shown ? [change?.cls === "changed" && entry.units?.parsed ? "바뀜" : "", changeWords(entry, shown)].filter(Boolean).join(" · ") : "");
  const stateWord = $derived(entry.file.kind === "unknown" ? "" : shown ? { unread: "안 읽음", again: "다시 바뀜", reverted: "읽은 뒤 되돌아감", gone: "읽은 뒤 사라짐", read: "읽음", left: "" }[shown.state] : "");

  const notes = $derived.by(() => {
    const out: string[] = [];
    if (!sides || !shown) return out;
    if (entry.file.kind === "unknown") out.push(entry.reason || "바뀌었는지 알 수 없습니다");
    if (sides.state === "missingOld") out.push(`${entry.reason}. ${commits ? "커밋의" : "지금"} 내용만 보입니다.`);
    if (since?.state === "no") out.push(`${since.reason}${shown.state === "again" ? " 기준부터의 변경을 모두 보입니다." : ""}`);
    if (view && !lines.some((l) => l.kind === "old" || l.kind === "new")) out.push("줄은 읽은 것과 같습니다. 이름이 같은 선언 가운데 놓인 순서나 줄에 보이지 않는 것이 바뀌었습니다.");
    if (shown.state === "reverted") out.push(whole && entry.file.kind !== "same" ? "읽었던 BOM이나 줄 끝의 변경이 되돌려졌습니다." : "읽었던 변경이 되돌려져 지금은 기준과 같습니다.");
    if (shown.state === "gone") out.push("읽었던 선언이 지금은 없고 기준에도 없습니다.");
    if (shown.state === "left") out.push("더는 기준과 다르지 않습니다.");
    if (row?.unsure || view?.change?.unsure) out.push("구문 오류가 있거나 이름이 같은 선언이 너무 많아, 어느 선언이 바뀌었는지는 짐작입니다.");
    for (const w of (whole && here && entry.units?.edges.split(",")) || []) {
      if (w === "bom+") out.push("파일 맨 앞에 바이트 순서 표시(BOM)가 더해졌습니다.");
      else if (w === "bom-") out.push("파일 맨 앞의 바이트 순서 표시(BOM)가 없어졌습니다.");
      else if (w) out.push(`줄 끝이 바뀌었습니다: ${{ lf: "모두 LF", crlf: "모두 CRLF", mixed: "LF와 CRLF가 섞임" }[w]}.`);
    }
    if (entry.large && here) out.push(`${entry.large} 선언으로 나누지 않고 파일 하나로 보입니다.`);
    if (lang && Math.max(oldText?.length ?? 0, newText?.length ?? 0) > COLOURED) out.push("글이 커서 색을 입히지 않았습니다.");
    if (lines.some((l) => l.text.length > LINE_DRAWN)) out.push(`긴 줄은 앞의 ${LINE_DRAWN.toLocaleString()}자까지만 보입니다. 바뀐 곳이 그 뒤에 있을 수 있습니다.`);
    if (change?.renamedFrom) out.push(`옛 이름: ${change.renamedFrom.split("\n").pop()}`);
    if (entry.file.oldPath) out.push(`옛 경로: ${entry.file.oldPath}`);
    if (entry.file.kind === "mode") out.push("실행 권한만 바뀌었습니다.");
    if (entry.file.kind === "lineEndings") out.push("줄 끝(CRLF, LF)만 바뀌었습니다.");
    if (sides.old?.invalidUtf8 || sides.new?.invalidUtf8) out.push("UTF-8이 아닌 바이트가 있어 �로 바꿔 보여 줍니다. 여기 보이지 않는 차이가 있을 수 있습니다.");
    return out;
  });

  // the header gives way from its left: the folders first, the declaration's name last
  const cut = $derived(path.lastIndexOf("/") + 1);
  // in one text: a sign knows of the Arabic letters that stand before it
  const trail = $derived([entry.path, ...(row ? [...row.container, ""] : [])].join(" › "));
  // its end stays whole however narrow: signs there, and the numbers in the title
  const end = $derived(nameEnds(row?.label ?? "")[0].length);

  /** What a side without text is. */
  function what(side: "old" | "new"): string {
    const f = sides?.[side];
    const link = side === "old" ? sides?.oldLink : sides?.newLink;
    if (link) return `링크 → ${link}`;
    if (!f || f.kind === "missing") return "없음";
    // git was stopped at the limit: how long it is, is not known
    const size = f.size < 0 ? "" : sizeWords(f.size);
    return `${{ text: "글", binary: "글이 아닌 파일", tooLarge: "4 MB를 넘는 파일", notFile: "보통 파일이 아님", missing: "" }[f.kind]}${size && ` · ${size}`}`;
  }
  const bare = $derived(!!sides && !!shown && whole && !lines.length && shown.state !== "left");

  $effect(() => {
    const my = path;
    lang = null;
    languageFor(my).then((p) => my === path && (lang = p.support?.language ?? null)).catch(() => {});
  });

  // Another row, or the other text to start from, starts at its top; the same row that changed on disk stays where it is.
  const where = $derived(`${path}\n${shown?.id}\n${view ? "read" : since?.state}`);
  $effect(() => {
    where;
    untrack(() => {
      if (!box) return;
      box.scrollTop = box.scrollLeft = 0;
      scrollTop = 0;
      // a long declaration opens where it changes
      const i = lines.findIndex((l) => l.kind === "old" || l.kind === "new");
      if (i * lineHeight > height * 0.7) box.scrollTop = (i - 4) * lineHeight;
    });
  });

  // The size of the code's letters changed: the line at the top stays.
  // svelte-ignore state_referenced_locally
  let drawnAt = lineHeight;
  $effect(() => {
    const now = lineHeight;
    untrack(() => {
      if (now === drawnAt) return;
      if (box) box.scrollTop = (box.scrollTop / drawnAt) * now;
      drawnAt = now;
    });
  });

  export function focus() {
    box?.focus();
  }
  export function page(dir: 1 | -1) {
    if (box) box.scrollTop += dir * Math.max(lineHeight, box.clientHeight - 2 * lineHeight);
  }
  /** The line of the file the code opens at. */
  export function place(): number {
    return placeOf(lines, change, units);
  }
  export function probe() {
    return { path: entry.path, key: row?.key ?? null, state: shown?.state ?? null, since: since?.state ?? null, view: view ? "read" : "base", words, notes, lines: lines.map((l) => `${l.kind[0]} ${l.oldNo}/${l.newNo} ${l.text}`), drawn: last - first, parsed: stats.parsed };
  }

  const pieces = (l: (typeof lines)[number]) =>
    l.kind === "gap" ? [{ text: l.text, cls: "" }] : l.newNo ? painted.new.line(l.newNo, l.text) : l.oldNo ? painted.old.line(l.oldNo, l.text) : plain(l.text, "");
</script>

<section class="change" data-testid="change-pane" aria-label="변경">
  <header>
    <span class="title" title={dotted([entry.path, ...(row ? [...row.container, row.label] : [])].join(" › "))}><span class="path">{dotted(entry.path, 0, cut)}</span><span class="path in">{dotted(trail, cut)}</span>{#if row}<b>{dotted(row.label, 0, end)}</b><b class="end">{signed(row.label, end)}</b>{/if}</span>
    {#if words}<span class="dim">{words}</span>{/if}
    {#if stateWord}<span class={["state", shown?.state]} data-testid="change-state">{stateWord}</span>{/if}
    <span class="grow"></span>
    {#if since}
      <span class="turn" role="group" aria-label="무엇부터의 변경을 볼지" title={since.state === "no" ? dotted(since.reason) : "⌥⌘0으로 바꾸기"} data-testid="change-turn">
        <button aria-pressed={!!view || since.state === "wait"} disabled={since.state !== "ok"} onclick={() => fromBase && onturn?.()}>읽은 뒤부터</button><button aria-pressed={!view && since.state !== "wait"} disabled={since.state === "wait"} onclick={() => view && onturn?.()}>기준부터</button>
        {#if since.state === "ok"}<kbd>⌥⌘0</kbd>{/if}
      </span>
    {/if}
    {#if shown && entry.file.kind !== "unknown"}
      <button onclick={onmark} title="읽음으로 표시하고 다음 안 읽은 것으로">{shown.state === "read" || shown.state === "left" ? "다음" : "읽음"} <kbd>⌘⏎</kbd></button>
    {/if}
    <button class="icon" onclick={onclose} title="코드로 (esc)">닫기</button>
  </header>
  {#each notes as n}<p class="note">{dotted(n)}</p>{/each}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <div class="body" tabindex="0" role="region" aria-label="바뀐 줄" bind:this={box} bind:clientHeight={height}
    onscroll={() => (scrollTop = box!.scrollTop)} onkeydown={(e) => {
      if (e.key === "Enter" && !e.metaKey && !e.ctrlKey && !e.altKey && !e.shiftKey) {
        e.preventDefault();
        onopen();
      }
    }}>
    {#if !shown}
      <p class="empty">
        {#if entry.status === "failed"}읽지 못했습니다: {dotted(entry.reason ?? "")}
        {:else if entry.status === "wait"}{entry.loading ? "선언으로 나누는 중…" : "아직 나누지 않은 파일입니다. ⏎로 나눕니다."}
        {:else}이 파일의 변경 {entry.rows.length}개. ⏎나 ↓로 읽습니다.{/if}
      </p>
    {:else if entry.status === "failed"}
      <p class="empty">읽지 못했습니다: {dotted(entry.reason ?? "")}</p>
    {:else if !sides}
      <p class="empty">{shown.state === "left" ? "" : "여는 중…"}</p>
    {:else if bare}
      <dl>
        <dt>{commits ? "커밋 전" : view ? "읽은 글" : "기준"}</dt><dd>{dotted(what("old"))}</dd>
        <dt>{commits ? "커밋 뒤" : "지금"}</dt><dd>{dotted(what("new"))}</dd>
      </dl>
    {:else}
      <div class="lines" style:height="{lines.length * lineHeight}px" style:--digits={digits} style:min-width="calc({widest + 2 * digits + 8}ch + 16px)">
        {#each lines.slice(first, last) as l, k (first + k)}
          <div class={["line", l.kind]} style:top="{(first + k) * lineHeight}px"><span class="no">{l.oldNo || ""}</span><span class="no">{l.newNo || ""}</span><span class="sign">{l.kind === "old" ? "-" : l.kind === "new" ? "+" : ""}</span><span class="text">{#each pieces(l) as p}{#if p.cls}<span class={p.cls}>{p.text}</span>{:else}{p.text}{/if}{/each}</span></div>
        {/each}
      </div>
    {/if}
  </div>
  <footer>
    <span><kbd>⏎</kbd> {commits ? "지금 파일에서 열기" : "코드에서 열기"}</span><span><kbd>⌥⌘↓</kbd> <kbd>⌥⌘↑</kbd> 다음·이전 안 읽은 것</span><span><kbd>Space</kbd> 아래로</span><span><kbd>⇧⌘⏎</kbd> 표시 되돌리기</span><span><kbd>esc</kbd> 코드로</span>
  </footer>
</section>

<style>
  .change {
    display: flex;
    flex-direction: column;
    height: 100%;
    background: var(--bg);
  }
  header {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 5px 8px 5px 14px;
    white-space: nowrap;
    background: var(--panel);
    border-bottom: 1px solid var(--panel-border);
  }
  .title {
    display: flex;
    min-width: 0;
    overflow: hidden;
  }
  .title > * {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    white-space: pre;
    text-overflow: ellipsis;
  }
  .title > .path {
    flex-shrink: 1000000;
    color: var(--muted);
  }
  .title > .in {
    flex-shrink: 1000;
  }
  .title > .end {
    flex-shrink: 0;
  }
  .dim {
    color: var(--dim);
  }
  header > .dim {
    flex: none;
    color: var(--muted);
    font-size: 12px;
  }
  .state {
    flex: none;
    font-size: 12px;
    color: var(--accent);
  }
  .state.again,
  .state.reverted,
  .state.gone {
    color: var(--warn);
  }
  .state.read {
    color: #95f38b;
  }
  .grow {
    flex: 1;
  }
  header button {
    flex: none;
    padding: 2px 8px;
    font-size: 12px;
  }
  .turn {
    display: flex;
    flex: none;
    align-items: center;
  }
  .turn button {
    color: var(--muted);
    border-radius: 0;
  }
  .turn button:first-child {
    border-radius: 4px 0 0 4px;
  }
  .turn button + button {
    border-left: none;
    border-radius: 0 4px 4px 0;
  }
  .turn button[aria-pressed="true"] {
    color: var(--bg);
    background: var(--accent);
  }
  .turn button:disabled:not([aria-pressed="true"]) {
    opacity: 0.5;
  }
  .turn kbd {
    margin-left: 6px;
  }
  .icon {
    background: none;
    border-color: transparent;
  }
  .note {
    margin: 0;
    padding: 4px 14px;
    font-size: 12px;
    line-height: 1.5;
    color: var(--warn);
    background: #2f2f3a;
    -webkit-user-select: text;
    user-select: text;
  }
  .body {
    flex: 1;
    min-height: 0;
    overflow: auto;
    outline: none;
  }
  .body:focus-visible {
    box-shadow: inset 2px 0 0 var(--accent);
  }
  .empty,
  dl {
    margin: 0;
    padding: 24px 28px;
    color: var(--muted);
  }
  dl {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: 6px 16px;
    -webkit-user-select: text;
    user-select: text;
  }
  dd {
    margin: 0;
    color: var(--fg);
    overflow-wrap: anywhere;
  }
  .lines {
    position: relative;
    font-family: var(--code-font-family);
    font-size: var(--code-font-size);
    line-height: var(--code-line-height);
    -webkit-font-smoothing: var(--code-smoothing);
    font-variant-ligatures: var(--code-ligatures);
    font-kerning: none;
    tab-size: 4;
  }
  .line {
    position: absolute;
    left: 0;
    right: 0;
    height: var(--code-line-height);
    white-space: pre;
  }
  .line.old {
    background: #4a2c38;
  }
  .line.new {
    background: #28432f;
  }
  .no {
    display: inline-block;
    box-sizing: content-box;
    width: calc(var(--digits) * 1ch);
    padding-left: 1ch;
    text-align: right;
    color: #a3a4b7;
  }
  .sign {
    display: inline-block;
    width: 3ch;
    text-align: center;
    color: #a3a4b7;
  }
  .text {
    unicode-bidi: isolate;
    -webkit-user-select: text;
    user-select: text;
  }
  .gap .text {
    color: #7682b8;
  }
  .line :global(.cm-doc-comment) {
    color: #9fb0f9;
  }
  .line :global(.cut) {
    color: var(--warn);
  }
  .line :global(.hidden-char) {
    color: #ff79c6;
  }
  footer {
    display: flex;
    gap: 16px;
    padding: 4px 14px;
    overflow: hidden;
    font-size: 11px;
    white-space: nowrap;
    color: var(--muted);
    background: var(--panel);
    border-top: 1px solid var(--panel-border);
  }
</style>

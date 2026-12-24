<script lang="ts">
  // The settings (⌘,). Above is what can be changed here; what starts a program
  // or names a file (the font, the servers, Claude Code) is only shown: it is
  // changed in the settings file, and the page has no way to do it.
  import { onMount } from "svelte";
  import type { Inlays, LangStatus, SettingsInfo, TypographyInfo, ViewSettings } from "../lib/bridge/types";
  import { SIZE_MAX, SIZE_MIN, stepSize } from "../lib/codesize";
  import { LANGS, stateWord, type Lang } from "../lib/nav";
  import { dotted } from "../lib/paint";
  import type { FontState } from "../lib/profile";

  interface Props {
    /** px in use */
    size: number;
    /** typography.fontSize */
    baseSize: number;
    /** 0: back to the base size */
    onsize: (px: number) => void;
    inlays: Inlays;
    oninlay: (k: keyof Inlays) => void;
    view: ViewSettings;
    /** all of it, with the one that changed */
    onview: (v: ViewSettings) => void;
    reopen: boolean;
    onreopen: (on: boolean) => void;
    typo: TypographyInfo | null;
    font: FontState | null;
    /** px, at the size in use */
    lineHeight: number;
    langs: Record<string, LangStatus>;
    info: () => Promise<SettingsInfo>;
    oncopy: () => Promise<void>;
    onclose: () => void;
  }
  let {
    size, baseSize, onsize, inlays, oninlay, view, onview, reopen, onreopen, typo, font, lineHeight, langs, info, oncopy, onclose,
  }: Props = $props();

  let box: HTMLDivElement;
  let file = $state.raw<SettingsInfo | null>(null);
  let unread = $state("");
  let copied = $state("");

  onMount(() => {
    box.focus();
    info().then((i) => (file = i), (e) => (unread = `설정 파일을 읽지 못했습니다: ${(e as Error)?.message ?? e}`));
  });

  type Switch = { k: string; label: string; note: string; on: boolean; turn: () => void };
  const inlay = (k: keyof Inlays, label: string, note: string): Switch => ({ k, label, note, on: inlays[k], turn: () => oninlay(k) });
  const aid = (k: "wrap" | "minimap" | "docTypeset" | "hover" | "sameName", label: string, note: string): Switch =>
    ({ k, label, note, on: view[k], turn: () => onview({ ...view, [k]: !view[k] }) });
  const hints = $derived([
    inlay("useCounts", "사용처 수", "선언 줄 끝에"),
    inlay("inferredTypes", "추론 타입", "타입을 적지 않은 변수 줄 끝에"),
    inlay("lastAuthor", "마지막 작성자", "선언 줄 끝에 (신뢰한 폴더의 git 이력)"),
  ]);
  const aids = $derived([
    aid("hover", "설명 상자", "이름 위에 마우스를 두면. 꺼도 F1로는 열립니다"),
    aid("sameName", "같은 이름 강조", "고른 이름이 있는 다른 곳"),
    aid("docTypeset", "주석 조판", "문서 주석을 산문으로"),
    aid("wrap", "줄 접기", "글 파일의 긴 줄을 창 너비에서"),
    aid("minimap", "미니맵", "코드 오른쪽에"),
  ]);
  const modes: { v: ViewSettings["problems"]; label: string; note: string }[] = [
    { v: "auto", label: "자동", note: "파일을 볼 때와 바뀐 뒤에 찾습니다. Rust는 cargo check를 돌립니다" },
    { v: "manual", label: "손으로", note: "오류 목록(⌘6)의 ‘지금 검사’를 누를 때만" },
    { v: "off", label: "끔", note: "찾지 않습니다" },
  ];

  /** Each language's command: that of the settings file, or the one the app found. */
  const servers = $derived((Object.keys(LANGS) as Exclude<Lang, "">[]).map((l) => {
    const set = file?.servers.find((s) => s.language === l);
    const st = langs[l];
    return {
      l, label: LANGS[l].label, state: stateWord(st),
      command: set?.command ? [set.command, ...(set.args ?? [])].join(" ") : st?.command || "앱이 찾는 것", own: !!set?.command,
    };
  }));
  const strange = $derived((file?.servers ?? []).filter((s) => !(s.language in LANGS)).map((s) => s.language));

  async function copy() {
    try {
      await oncopy();
      copied = "복사했습니다";
    } catch {
      copied = "복사하지 못했습니다";
    }
  }

  function onkey(e: KeyboardEvent) {
    if (e.defaultPrevented) return; // a key of the app's own
    if (e.key === "Escape") onclose();
    else if (e.key === "Tab") {
      // the keyboard stays in the sheet while it is open
      const all = [...box.querySelectorAll<HTMLElement>("button:not(:disabled), input")];
      const at = all.indexOf(document.activeElement as HTMLElement);
      // from no button (the sheet itself, or one that went off as it was pressed): the first or the last
      all[at < 0 ? (e.shiftKey ? all.length - 1 : 0) : (at + (e.shiftKey ? -1 : 1) + all.length) % all.length]?.focus();
    } else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

{#snippet row(s: Switch)}
  <label class="switch">
    <input type="checkbox" checked={s.on} onchange={s.turn} data-testid={`set-${s.k}`} />
    <span>{s.label}</span><span class="note">{s.note}</span>
  </label>
{/snippet}

<!-- of the window, not of the sheet: a button that goes off as it is pressed leaves the keyboard nowhere -->
<svelte:window onkeydowncapture={onkey} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="backdrop" onclick={(e) => e.target === e.currentTarget && onclose()}>
  <div class="box" bind:this={box} tabindex="-1" role="dialog" aria-modal="true" aria-label="설정" data-testid="settings">
    <header><b>설정</b><span class="grow"></span><button class="icon" title="닫기 (esc)" onclick={onclose}>닫기</button></header>
    <div class="body">
      <section>
        <h2>글자 크기</h2>
        <p class="line">
          <button disabled={size <= SIZE_MIN} aria-label="작게" title="작게 (⌘-)" onclick={() => onsize(stepSize(size, -1))} data-testid="set-smaller">−</button>
          <span class="size" data-testid="set-size">{size} px</span>
          <button disabled={size >= SIZE_MAX} aria-label="크게" title="크게 (⌘+)" onclick={() => onsize(stepSize(size, 1))} data-testid="set-bigger">+</button>
          <button disabled={size === baseSize} title="⌃0" onclick={() => onsize(0)} data-testid="set-basesize">기본 크기 ({baseSize} px)</button>
          <span class="note">줄 높이 {lineHeight} px</span>
        </p>
      </section>
      <section>
        <h2>코드 옆 힌트</h2>
        {#each hints as s (s.k)}{@render row(s)}{/each}
      </section>
      <section>
        <h2>읽기 도움</h2>
        {#each aids as s (s.k)}{@render row(s)}{/each}
      </section>
      <section>
        <h2>오류 검사</h2>
        {#each modes as m (m.v)}
          <label class="switch">
            <input type="radio" name="problems" checked={view.problems === m.v} onchange={() => onview({ ...view, problems: m.v })} data-testid={`set-problems-${m.v}`} />
            <span>{m.label}</span><span class="note">{m.note}</span>
          </label>
        {/each}
      </section>
      <section>
        <h2>켤 때</h2>
        <label class="switch">
          <input type="checkbox" checked={reopen} onchange={() => onreopen(!reopen)} data-testid="set-reopen" />
          <span>보던 자리 열기</span><span class="note">마지막 폴더와 탭, 읽던 줄</span>
        </label>
      </section>
      <section class="fixed" data-testid="set-fixed">
        <h2>설정 파일에서만 바꾸는 것</h2>
        {#if unread}<p class="warn">{dotted(unread)}</p>{/if}
        {#if file?.problem}<p class="warn" data-testid="set-problem">설정 파일을 읽을 수 없어 기본값으로 돕니다: {dotted(file.problem)}</p>{/if}
        <dl>
          <dt>글꼴</dt>
          <dd>{dotted(font?.label ?? "")}{#if typo?.font.file}<span class="path">{dotted(typo.font.file)}</span>{/if}</dd>
          {#each servers as s (s.l)}
            <dt>{s.label}</dt>
            <dd><code>{dotted(s.command)}</code>{#if s.state}<span class="note">{s.state}</span>{/if}</dd>
          {/each}
          <dt>Claude Code</dt>
          <dd><code>{dotted(file?.chatCommand || "앱이 찾는 것")}</code><span class="note">모델: {dotted(file?.chatModel || "Claude Code의 기본")}</span></dd>
          <dt>설정 파일</dt>
          <dd>
            <span class="path">{dotted(file?.path ?? "")}</span>
            <button onclick={copy} disabled={!file?.path} data-testid="set-copy">자리 복사</button> <span class="note" role="status">{copied}</span>
          </dd>
        </dl>
        {#if strange.length}<p class="warn">모르는 언어 이름이라 쓰지 않습니다: {dotted(strange.join(", "))}</p>{/if}
        <p class="note">고친 뒤에는 앱을 다시 켜세요.</p>
      </section>
    </div>
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    display: flex;
    align-items: flex-start;
    justify-content: center;
    background: rgba(0, 0, 0, 0.25);
    z-index: 10;
  }
  .box {
    display: flex;
    flex-direction: column;
    width: min(640px, 92vw);
    max-height: calc(100vh - 96px);
    margin-top: 48px;
    background: var(--panel);
    border: 1px solid #44475a;
    border-radius: 8px;
    box-shadow: 0 12px 40px rgba(0, 0, 0, 0.5);
    outline: none;
    overflow: hidden;
  }
  header {
    display: flex;
    align-items: center;
    padding: 8px 10px 8px 16px;
    border-bottom: 1px solid #44475a;
  }
  .grow {
    flex: 1;
  }
  .icon {
    padding: 0 6px;
    line-height: 18px;
    background: none;
    border-color: transparent;
  }
  .body {
    overflow: auto;
    padding: 4px 16px 14px;
  }
  section {
    margin-top: 12px;
  }
  h2 {
    margin: 0 0 4px;
    font-size: 12px;
    font-weight: 600;
    color: var(--muted);
  }
  .line {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 0;
  }
  .line button {
    padding: 1px 9px;
  }
  .size {
    min-width: 5ch;
    text-align: center;
    font-variant-numeric: tabular-nums;
  }
  .switch {
    display: flex;
    align-items: baseline;
    gap: 7px;
    padding: 2px 0;
  }
  /* drawn here: the system's own turn pale while the window is not in front */
  .switch input {
    appearance: none;
    position: relative;
    flex: none;
    width: 14px;
    height: 14px;
    margin: 0;
    align-self: center;
    background: #191a21;
    border: 1px solid #6b6d82;
    border-radius: 3px;
  }
  .switch input[type="radio"] {
    border-radius: 50%;
  }
  .switch input:checked {
    background: #6d74b0;
    border-color: #6d74b0;
  }
  .switch input:checked::after {
    content: "";
    position: absolute;
    left: 4px;
    top: 1px;
    width: 3px;
    height: 7px;
    border: solid var(--fg);
    border-width: 0 1.5px 1.5px 0;
    transform: rotate(45deg);
  }
  .switch input[type="radio"]:checked::after {
    left: 3px;
    top: 3px;
    width: 6px;
    height: 6px;
    background: var(--fg);
    border: none;
    border-radius: 50%;
  }
  input:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .note {
    color: var(--dim);
    font-size: 12px;
  }
  .fixed {
    padding-top: 10px;
    border-top: 1px solid #3a3c4e;
  }
  dl {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: 4px 14px;
    margin: 0;
    font-size: 12px;
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    min-width: 0;
    overflow-wrap: anywhere;
    -webkit-user-select: text;
    user-select: text;
  }
  dd .note {
    margin-left: 8px;
  }
  dd button {
    padding: 0 7px;
    font-size: 12px;
    line-height: 18px;
  }
  code,
  .path {
    font: 12px ui-monospace, Menlo, monospace;
  }
  .path {
    display: block;
    color: var(--muted);
  }
  .warn {
    margin: 4px 0;
    color: var(--warn);
  }
  p.note {
    margin: 8px 0 0;
  }
</style>

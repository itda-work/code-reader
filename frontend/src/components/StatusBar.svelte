<script lang="ts">
  // The line at the bottom: back and forward, the file and the symbols around
  // the line being read, the switches of the reading aids and the hints, the
  // language server, the folder, the font. App places it in its grid.
  import type { FileData, Inlays, LangStatus, Listing, Location, SymbolItem, TrustInfo, ViewSettings } from "../lib/bridge/types";
  import { LANGS, stateWord, type Lang } from "../lib/nav";
  import { dotted } from "../lib/paint";
  import type { FontState } from "../lib/profile";
  import type { Verdict } from "../lib/problems";
  import { hasLineOver, isProseFile, WRAP_MAX } from "../lib/prose";

  interface Props {
    canBack: boolean;
    canForward: boolean;
    onback: () => void;
    onforward: () => void;

    file: FileData | null;
    /** the declarations around the line being read, the outermost first */
    crumbs: SymbolItem[];
    onjump: (to: Location) => void;
    /** the name of the highlighting, "" for none */
    langName: string;

    /** the other places of the name at the cursor, in words; "" for none */
    names: string;
    /** what may be said of the errors of the file; text "" for a file whose errors nothing looks for */
    problems: Verdict;
    /** the side pane is in sight: whose errors these are is said, for it shows none */
    beside: boolean;
    onproblems: () => void;

    view: ViewSettings;
    onview: (k: "wrap" | "docTypeset" | "minimap") => void;
    inlays: Inlays;
    oninlay: (k: keyof Inlays) => void;
    /** why the last authors are not all there, or "" */
    authorNote: string;

    /** a folder is open */
    repo: boolean;
    /** the language of the file, "" when it has no server */
    lang: Lang;
    server: LangStatus | undefined;
    trust: TrustInfo | null;
    onlang: () => void;

    listing: Listing | null;
    listingLoading: boolean;
    font: FontState | null;
    fontFile: string;
  }
  let {
    canBack, canForward, onback, onforward, file, crumbs, onjump, langName, names, problems, beside, onproblems, view, onview, inlays, oninlay, authorNote,
    repo, lang, server, trust, onlang, listing, listingLoading, font, fontFile,
  }: Props = $props();
  const where = $derived(dotted(!file ? "" : file.outside ? `저장소 밖 · ${file.outside.label} · ${file.outside.rel}` : file.path));
  const around = $derived(crumbs.map((c) => ({ name: dotted(c.name), location: c.location })));
</script>

<footer class="status">
  <span class="nav">
    <button class="icon" disabled={!canBack} title="뒤로 (⌘[)" onclick={onback}>←</button>
    <button class="icon" disabled={!canForward} title="앞으로 (⌘])" onclick={onforward}>→</button>
  </span>
  {#if file}
    <span class="path" data-testid="status-path" style:--letters={around.reduce((n, c) => n + 3 + c.name.length, where.length)}>{where}{#each around as c}<span class="sep">{" › "}</span><button class="crumb" title="{c.name}의 선언으로"
          onclick={() => onjump({ ...c.location, end: c.location.start })}>{c.name}</button>{/each}</span>
    {#if file.kind === "text"}
      <span class="written">{langName || "일반 글"}</span>
      {#if file.lineEnding === "crlf" || file.lineEnding === "mixed"}<span class="written">{file.lineEnding.toUpperCase()}</span>{/if}
      <span class={["written", { warn: file.invalidUtf8 }]}>{file.invalidUtf8 ? "UTF-8 아님" : "UTF-8"}</span>
    {/if}
  {/if}
  {#if names}<span class="names" title={dotted(names)} data-testid="same-names">{dotted(names)}</span>{/if}
  <span class="grow"></span>
  {#if problems.text}
    <!-- no word of good news here: lib/problems.ts says what may be said -->
    <button class={["icon", "problems", problems.tone, { faint: problems.dim }]} data-testid="verdict" title={[dotted(problems.title || problems.text), beside && "옆 면의 파일에는 오류를 표시하지 않습니다. 본문에서 열면 표시합니다.", "오류 목록 (⌘6)"].filter(Boolean).join("\n")} onclick={onproblems}>{beside ? "본문: " : ""}{dotted(problems.text)}</button>
  {/if}
  {#if file?.kind === "text"}
    <span class="switches">
      {#if isProseFile(file.path)}
        {#if hasLineOver(file.content)}
          <span class="switch off" data-testid="toggle-wrap" data-blocked="1"
            title={`한 줄이 ${WRAP_MAX.toLocaleString()}자를 넘어 접지 않습니다 (줄 번호가 어긋나지 않도록)`}>줄 접기 없음</span>
        {:else}
          <button class={["icon", "switch", { off: !view.wrap }]} aria-pressed={view.wrap} data-testid="toggle-wrap"
            title="긴 줄을 창 너비에서 접어 보이기 (글 파일)" onclick={() => onview("wrap")}>줄 접기</button>
        {/if}
      {/if}
      {#if lang}
        <button class={["icon", "switch", { off: !view.docTypeset }]} aria-pressed={view.docTypeset} data-testid="toggle-doc"
          title="문서 주석을 산문으로 조판해 보이기 (끄면 원문)" onclick={() => onview("docTypeset")}>주석 조판</button>
      {/if}
      <button class={["icon", "switch", { off: !view.minimap }]} aria-pressed={view.minimap} data-testid="toggle-minimap"
        title="코드 오른쪽의 미니맵 보이기/감추기" onclick={() => onview("minimap")}>미니맵</button>
    </span>
  {/if}
  {#if lang && !file?.outside}
    <span class="switches">
      <button class={["icon", "switch", { off: !inlays.useCounts }]} aria-pressed={inlays.useCounts} data-testid="toggle-counts"
        title="선언 줄 끝의 사용처 수 보이기/감추기" onclick={() => oninlay("useCounts")}>사용처 수</button>
      <button class={["icon", "switch", { off: !inlays.inferredTypes }]} aria-pressed={inlays.inferredTypes} data-testid="toggle-types"
        title="타입을 적지 않은 변수의 추론된 타입 보이기/감추기" onclick={() => oninlay("inferredTypes")}>추론 타입</button>
      <button class={["icon", "switch", { off: !inlays.lastAuthor }]} aria-pressed={inlays.lastAuthor} data-testid="toggle-author"
        title="선언 줄 끝의 마지막 작성자 보이기/감추기 (신뢰한 폴더의 git 이력)" onclick={() => oninlay("lastAuthor")}>마지막 작성자</button>
    </span>
    {#if authorNote}<span class="warn author-note" data-testid="author-note" title={dotted(authorNote)}>⚠<span class="words"> {dotted(authorNote)}</span></span>{/if}
  {/if}
  {#if repo && (lang || trust?.trusted)}
    <button class={["icon", "lang", server?.state, { warn: !!server?.message }]} data-testid="lang-status"
      title="언어 서버 상태" onclick={onlang}>
      {#if !lang}신뢰함{:else if server}{dotted(server.server || LANGS[lang].label)}: {stateWord(server)}{server.message ? " ⚠" : ""}{:else if trust && !trust.trusted}언어 서버: 신뢰 안 함{:else}언어 서버: 꺼짐{/if}
      {#if server?.state === "indexing" || server?.state === "starting"}<span class="spin"></span>{/if}
    </button>
  {/if}
  {#if listing}<span class={["dim", "count", { cut: listing.truncated }]}>{listing.files.length.toLocaleString()} 파일 · {listing.source === "git" ? "git" : "폴더"}{listing.truncated ? " (잘림)" : ""}</span>{/if}
  {#if listingLoading && listing}<span class="spin"></span>{/if}
  {#if font}
    <span class={["font", { warn: font.fallback }]} data-testid="font-name" title={dotted(fontFile)}>
      {font.fallback ? "⚠ " : ""}{dotted(font.label)}
    </span>
  {/if}
</footer>

<style>
  .status {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 0 8px;
    font-size: 12px;
    color: var(--muted);
    background: var(--panel);
    border-top: 1px solid var(--panel-border);
    white-space: nowrap;
    overflow: hidden;
  }
  .lang.ready {
    color: var(--muted);
  }
  .lang.warn,
  .lang.failed,
  .lang.restarting,
  .lang.missing {
    color: var(--warn);
  }
  .warn {
    color: var(--warn);
  }
  .dim {
    color: var(--dim);
  }
  .status .path {
    color: var(--fg);
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .sep {
    color: var(--dim);
  }
  .crumb {
    padding: 0;
    font: inherit;
    color: var(--muted);
    background: none;
    border: none;
  }
  .crumb:hover {
    color: var(--fg);
    text-decoration: underline;
  }
  .names {
    flex-shrink: 10000; /* before the path */
    min-width: 92px; /* 같은 글자 160곳 */
    overflow: hidden;
    text-overflow: ellipsis;
    color: var(--dim);
  }
  .problems {
    color: var(--fg);
  }
  .problems.unknown {
    color: var(--muted);
  }
  .problems.warn {
    color: var(--warn);
  }
  .problems.bad {
    color: var(--error);
  }
  .problems.faint {
    opacity: 0.6;
  }
  .switches {
    display: flex;
    gap: 2px;
  }
  .switch {
    color: var(--fg);
  }
  .author-note {
    flex-shrink: 10000;
    min-width: 12px; /* ⚠ */
    max-width: 260px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .switch.off {
    color: var(--dim);
    text-decoration: line-through;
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
  .font.warn {
    font-weight: 600;
  }
  /* In a narrow window the file and what is said of it stay. What goes, in this
     order, is what the settings show, too, or what seldom matters; never a warning. */
  @media (max-width: 1559px) {
    .font:not(.warn) {
      display: none;
    }
  }
  @media (max-width: 1399px) {
    .count:not(.cut) {
      display: none;
    }
    .status .path {
      flex-shrink: 100; /* before the errors */
      min-width: min(100px, var(--letters) * 0.4em); /* no more than a short one takes */
    }
    .problems {
      min-width: 60px;
      max-width: 280px; /* for a whole sentence why nothing was looked for */
      overflow: hidden;
      text-overflow: ellipsis;
    }
  }
  @media (max-width: 1099px) {
    .switches,
    .written:not(.warn),
    .author-note .words {
      display: none;
    }
  }
  @media (max-width: 799px) {
    .names {
      display: none;
    }
    .problems {
      max-width: 180px; /* 찾은 오류 0 · 다 보지 못함 */
    }
  }
  @media (max-width: 659px) {
    .status {
      gap: 8px;
    }
    .status .path {
      min-width: min(48px, var(--letters) * 0.4em);
    }
  }
  .spin {
    display: inline-block;
    width: 10px;
    height: 10px;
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

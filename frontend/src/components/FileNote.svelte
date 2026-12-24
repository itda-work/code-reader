<script lang="ts">
  // Stands where the code would be when there is no text to show: no folder,
  // no file yet, a file that cannot be opened, a file that is not text.
  import type { FileData } from "../lib/bridge/types";
  import { dotted } from "../lib/paint";

  interface Props {
    appName: string;
    /** a folder is open */
    repo: boolean;
    repoError: string;
    /** the folder of the last time, when it was not there; "" otherwise */
    lastGone?: string;
    /** folders opened before */
    recent: string[];
    file: FileData | null;
    fileError: string;
    /** the file on its way, "" for none */
    loadingPath: string;
    /** the folder of the last time, being opened by itself at the start; "" for none */
    opening: string;
    onpickrepo: () => void;
    onopenrepo: (path: string) => void;
  }
  let { appName, repo, repoError, lastGone = "", recent, file, fileError, loadingPath, opening, onpickrepo, onopenrepo }: Props = $props();

  const last = (path: string) => dotted(path.slice(path.lastIndexOf("/") + 1));
  const fmtSize = (n: number) =>
    n < 1024 ? `${n} B` : n < 1 << 20 ? `${(n / 1024).toFixed(1)} KB` : `${(n / (1 << 20)).toFixed(1)} MB`;
</script>

{#if !repo}
  <section class="panel">
    <h1>{appName}</h1>
    {#if opening}
      <p data-testid="reopening"><span class="spin"></span> 마지막에 보던 폴더를 여는 중: {last(opening)}. 기다리지 않고 다른 폴더를 골라도 됩니다.</p>
    {/if}
    {#if lastGone}<p data-testid="reopen-gone" title={dotted(lastGone)}>마지막에 보던 폴더가 없습니다: {last(lastGone)}</p>{/if}
    <p>읽을 폴더를 여세요. 앱은 폴더 안의 어떤 파일도 바꾸지 않습니다.</p>
    <p><button onclick={onpickrepo}>폴더 열기…</button> <kbd>⌘O</kbd></p>
    {#if repoError}<p class="error">{dotted(repoError)}</p>{/if}
    {#if recent.length}
      <h2>최근 연 폴더</h2>
      <ul class="recent">
        {#each recent as r}
          <li><button class="link" onclick={() => onopenrepo(r)} title={dotted(r)}>{last(r)}<span>{dotted(r)}</span></button></li>
        {/each}
      </ul>
    {/if}
  </section>
{:else if fileError}
  <section class="panel"><h2>열 수 없습니다</h2><p class="error">{dotted(fileError)}</p></section>
{:else if !file}
  <section class="panel">
    {#if loadingPath}
      <p><span class="spin"></span> {dotted(loadingPath)}</p>
    {:else}
      <h2>파일을 고르세요</h2>
      <p class="keys">
        <span><kbd>⌘P</kbd> <kbd>⇧⌘O</kbd> 파일 빠른 열기 · <kbd>⌘E</kbd> 최근 파일</span>
        <span><kbd>⌘L</kbd> 줄로 가기 (<code>:120</code>, <code>:120:5</code>, <code>core.go:120</code>)</span>
        <span><kbd>⌥⌘O</kbd> 심볼 빠른 열기</span>
        <span><kbd>⌘1</kbd> 파일 트리 (트리에서 다시 누르면 접기)</span>
        <span><kbd>⌘0</kbd> 변경함: 바뀐 것을 선언 단위로 읽기 · <kbd>⇧⌘0</kbd> 기준이나 커밋 고르기</span>
        <span><kbd>⌘[</kbd> <kbd>⌘]</kbd> 뒤로·앞으로 · <kbd>⇧⌘[</kbd> <kbd>⇧⌘]</kbd> 이전·다음 탭 · <kbd>⌘W</kbd> 탭 닫기</span>
        <span><kbd>⌘\</kbd> 지금 파일을 옆 면에 놓기 · <kbd>⌥⌘</kbd>클릭 정의를 옆 면에서 열기</span>
        <span><kbd>⌘F</kbd> 파일 안 찾기 · <kbd>⇧⌘F</kbd> 폴더 본문 검색</span>
        <span><kbd>⌘B</kbd> 또는 <kbd>⌘</kbd>클릭 정의로 · <kbd>⌥⌘B</kbd> 구현 · <kbd>⌥F7</kbd> 사용처 · <kbd>⌘F12</kbd> 개요</span>
        <span><kbd>F1</kbd> 타입과 설명 · <kbd>⌘6</kbd> 오류 목록 · <kbd>F2</kbd> <kbd>⇧F2</kbd> 다음·이전 오류</span>
        <span><kbd>⌘+</kbd> <kbd>⌘-</kbd> <kbd>⌃0</kbd> 글자 크기 · <kbd>⌘,</kbd> 설정</span>
      </p>
    {/if}
  </section>
{:else if file.kind === "binary"}
  <section class="panel"><h2>바이너리 파일</h2><p>{dotted(file.path)} · {fmtSize(file.size)}</p><p class="dim">글이 아니라 보여 주지 않습니다.</p></section>
{:else if file.kind === "tooLarge"}
  <section class="panel"><h2>너무 큰 파일</h2><p>{dotted(file.path)} · {fmtSize(file.size)}</p><p class="dim">4 MB를 넘는 파일은 보여 주지 않습니다.</p></section>
{:else if file.kind === "missing"}
  <section class="panel"><h2>디스크에 없는 파일</h2><p>{dotted(file.path)}</p><p class="dim">지워졌거나 옮겨졌습니다. 다시 생기면 자동으로 보여 줍니다.</p></section>
{:else if file.kind === "notFile"}
  <section class="panel"><h2>보통 파일이 아닙니다</h2><p>{dotted(file.path)}</p><p class="dim">폴더, 파이프, 장치 파일은 열지 않습니다.</p></section>
{/if}

<style>
  .panel {
    position: absolute;
    inset: 0;
    padding: 48px 56px;
    background: var(--bg);
    color: var(--muted);
    overflow: auto;
    -webkit-user-select: text;
    user-select: text;
  }
  .panel h1 {
    color: var(--fg);
    font-size: 22px;
    font-weight: 600;
  }
  .panel h2 {
    color: var(--fg);
    font-size: 16px;
    font-weight: 600;
  }
  .keys {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .keys code {
    font: 12px ui-monospace, Menlo, monospace;
  }
  .recent {
    list-style: none;
    padding: 0;
  }
  .link {
    background: none;
    border: none;
    color: var(--accent);
    padding: 3px 0;
    text-align: left;
  }
  .link span {
    color: var(--dim);
    margin-left: 10px;
  }
  .error {
    color: var(--error);
  }
  .dim {
    color: var(--dim);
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

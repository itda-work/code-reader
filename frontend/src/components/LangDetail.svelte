<script lang="ts">
  // What the language server of the file on screen is and does, and the trust
  // in the folder. The status bar opens it.
  import type { LangStatus } from "../lib/bridge/types";
  import { written } from "../lib/cm/docRender";
  import { stateWord, type Lang } from "../lib/nav";
  import { dotted } from "../lib/paint";

  interface Props {
    lang: Lang;
    /** none when the file has no server, or it was not started */
    server: LangStatus | undefined;
    trusted: boolean;
    ontrust: (on: boolean) => void;
    onclose: () => void;
  }
  let { lang, server, trusted, ontrust, onclose }: Props = $props();
</script>

<div class="toast detail" role="dialog" aria-label="언어 서버" data-testid="lang-detail">
  {#if server}
    <p><b>{dotted(server.server || lang)}</b> · {stateWord(server)}{server.readiness ? ` (준비 신호: ${server.readiness})` : ""}</p>
    {#if server.command}<p class="dim">{dotted(server.command)}</p>{/if}
    {#if server.message}<p class="warn">{dotted(server.message)}</p>{/if}
    {#if server.fix}<p>직접 돌릴 명령(앱은 돌리지 않습니다): <code class="sel" use:written={server.fix}></code></p>{/if}
    {#if server.install}<p>설치: <code class="sel" use:written={server.install}></code></p>{/if}
    {#if server.restarts}<p class="dim">다시 띄운 횟수 {server.restarts}</p>{/if}
  {/if}
  <p>
    {#if trusted}
      이 폴더를 신뢰합니다. <button onclick={() => ontrust(false)} data-testid="trust-off">신뢰 거두기</button>
    {:else}
      이 폴더를 신뢰하지 않습니다. <button onclick={() => ontrust(true)}>신뢰하고 켜기</button>
    {/if}
    <button class="icon" onclick={onclose}>닫기</button>
  </p>
</div>

<style>
  /* the toasts of App.svelte, wider and to be read */
  .toast {
    position: fixed;
    right: 16px;
    bottom: 36px;
    max-width: 560px;
    padding: 10px 12px;
    -webkit-user-select: text;
    user-select: text;
    background: #2b2d3a;
    border: 1px solid #44475a;
    border-radius: 6px;
    font-size: 12px;
    line-height: 1.5;
    z-index: 5;
  }
  .toast p {
    margin: 4px 0;
  }
  .toast code {
    font: 12px ui-monospace, Menlo, monospace;
    background: #191a21;
    padding: 1px 4px;
    border-radius: 3px;
  }
  .warn {
    color: var(--warn);
  }
  .dim {
    color: var(--dim);
  }
  .icon {
    padding: 0 6px;
    font-size: 12px;
    line-height: 18px;
    background: none;
    border-color: transparent;
  }
</style>

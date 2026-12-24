<script lang="ts">
  // Asks once per folder whether to trust it. Reading goes on without it.
  import type { TrustInfo } from "../lib/bridge/types";
  import { dotted } from "../lib/paint";

  interface Props {
    info: TrustInfo;
    ontrust: () => void;
    ondismiss: () => void;
  }
  let { info, ontrust, ondismiss }: Props = $props();
  let open = $state(false);
</script>

<div class="band" role="region" aria-label="폴더 신뢰" data-testid="trust-band">
  <div class="line">
    <span>신뢰하면 언어 서버로 정의, 사용처, 구현을 찾고 git 이력을 읽어 마지막 작성자를 보입니다. 신뢰하지 않아도 읽기는 그대로 됩니다.</span>
    <button class="link" onclick={() => (open = !open)}>{open ? "접기" : "무엇이 실행되나요?"}</button>
    <span class="grow"></span>
    <button class="primary" onclick={ontrust} data-testid="trust-on">신뢰하고 켜기</button>
    <button onclick={ondismiss}>나중에</button>
  </div>
  {#if open}
    <ul>
      {#each info.consequences as c}<li>{dotted(c)}</li>{/each}
      <li class="dim">신뢰는 이 폴더({dotted(info.path)})를 열 때에만 적용되고(다른 폴더를 열면 다시 묻습니다), 상태 표시줄에서 언제든 거둘 수 있습니다.</li>
    </ul>
  {/if}
</div>

<style>
  .band {
    background: #2c3040;
    border-bottom: 1px solid #44475a;
    padding: 6px 12px;
    font-size: 12px;
    color: var(--fg);
  }
  .line {
    display: flex;
    align-items: center;
    gap: 10px;
  }
  .line button {
    flex: none; /* the sentence wraps, the buttons do not */
    white-space: nowrap;
  }
  .grow {
    flex: 1;
  }
  .link {
    background: none;
    border: none;
    color: var(--accent);
    padding: 0;
  }
  .primary {
    background: #3b4a6b;
    border-color: #5a6c99;
  }
  ul {
    margin: 6px 0 2px;
    padding-left: 18px;
    line-height: 1.6;
    color: var(--muted);
    -webkit-user-select: text;
    user-select: text;
  }
  .dim {
    color: var(--dim);
  }
</style>

<script lang="ts">
  // A picture of the folder: png, jpeg, webp, and the first frame of a gif. The
  // core gives the bytes and what kind they are; the page decodes them and
  // draws them on a canvas, so the content policy stays as closed as it is (no
  // <img>, no blob: or data: address). What the core will not give is said.
  import { onDestroy } from "svelte";
  import type { RepoImage } from "../lib/bridge/types";
  import { sizeWords } from "../lib/changewords";
  import { dotted } from "../lib/paint";

  interface Props {
    path: string;
    /** another one: the file is read again */
    hash: string;
    read: (path: string) => Promise<RepoImage>;
  }
  let { path, hash, read }: Props = $props();

  let box: HTMLDivElement;
  let canvas: HTMLCanvasElement;
  let img = $state.raw<RepoImage | null>(null);
  /** why there is no picture, "" when there is one or it is not known yet */
  let why = $state("");
  /** what was drawn, in the picture's own pixels */
  let w = $state(0), h = $state(0);
  /** nothing in it can be seen: WebKit takes a file that breaks off as an empty picture */
  let empty = $state(false);
  /** null: as large as fits, and not larger than it is */
  let zoom = $state<number | null>(null);
  let room = $state({ w: 0, h: 0 });

  const PADDING = 24;
  const fitted = $derived(w && room.w ? Math.min(1, Math.max(0.01, (room.w - PADDING) / w), Math.max(0.01, (room.h - PADDING) / h)) : 1);
  const scale = $derived(zoom ?? fitted);
  const STEPS = [0.05, 0.1, 0.25, 0.5, 0.75, 1, 1.5, 2, 3, 4, 6, 8, 16];

  const reasons: Record<RepoImage["reason"], (i: RepoImage) => string> = {
    "": () => "",
    notImage: () => "그림으로 읽을 수 없는 파일입니다.",
    tooLarge: (i) => `${sizeWords(i.size)}입니다. 8 MB를 넘는 그림은 그리지 않습니다.`,
    tooManyPixels: (i) => `${i.width.toLocaleString()} × ${i.height.toLocaleString()} 화소입니다. 4천만 화소를 넘는 그림은 그리지 않습니다.`,
    tooSlow: () => "여는 데 오래 걸려 화면이 멈출 수 있는 그림이라 그리지 않습니다. 다른 앱으로 열어 보세요.",
    missing: () => "파일이 없습니다.",
  };

  let seq = 0, drawnPath = "";
  $effect(() => {
    void hash;
    load(path);
  });
  onDestroy(() => seq++);

  async function load(p: string) {
    const my = ++seq;
    if (p !== drawnPath) {
      img = null;
      w = h = 0;
      zoom = null;
      why = "";
    }
    let got: RepoImage, bitmap: ImageBitmap | null = null;
    try {
      got = await read(p);
      if (my !== seq) return;
      if (!got.reason && got.data) {
        const bytes = Uint8Array.from(atob(got.data), (c) => c.charCodeAt(0));
        bitmap = await createImageBitmap(new Blob([bytes], { type: got.mime })).catch(() => null);
      }
    } catch (e) {
      if (my === seq) why = `읽지 못했습니다: ${(e as Error)?.message ?? e}`;
      return;
    }
    if (my !== seq) return bitmap?.close();
    drawnPath = p;
    img = got;
    why = bitmap ? "" : reasons[got.reason]?.(got) || "그림이 망가졌거나 이 화면이 모르는 꼴이라 그리지 못했습니다.";
    empty = false;
    // the picture's own size, turned as the camera says
    w = canvas.width = bitmap?.width ?? 0;
    h = canvas.height = bitmap?.height ?? 0;
    if (!bitmap) return;
    const cx = canvas.getContext("2d");
    cx?.drawImage(bitmap, 0, 0);
    bitmap.close();
    empty = !!cx && !visible(cx);
  }

  /** Is there a pixel that is not clear? In strips from the top: most pictures have one in the first. */
  function visible(cx: CanvasRenderingContext2D): boolean {
    const STRIP = 256;
    for (let y = 0; y < h; y += STRIP) {
      const px = cx.getImageData(0, y, w, Math.min(STRIP, h - y)).data;
      for (let i = 3; i < px.length; i += 4) if (px[i]) return true;
    }
    return false;
  }

  $effect(() => {
    const ro = new ResizeObserver(() => (room = { w: box.clientWidth, h: box.clientHeight }));
    ro.observe(box);
    return () => ro.disconnect();
  });

  export function bigger() {
    if (w) zoom = STEPS.find((s) => s > scale * 1.01) ?? STEPS.at(-1)!;
  }
  export function smaller() {
    if (w) zoom = STEPS.filter((s) => s < scale * 0.99).at(-1) ?? STEPS[0];
  }
  export function fit() {
    zoom = null;
  }
  export function focus() {
    box?.focus();
  }
</script>

<div class="image" data-testid="image" data-path={path} data-scale={scale} data-size={w ? `${w}x${h}` : ""}>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <div class="room" bind:this={box} tabindex="0" role="img" aria-label={dotted(path)}>
    <canvas bind:this={canvas} class={{ dots: scale >= 2 }} style:display={w && !empty ? "" : "none"} style:width={`${w * scale}px`} style:height={`${h * scale}px`}></canvas>
    {#if why || empty}<p class="why" data-testid="image-why">{dotted(why) || "보이는 것이 없습니다. 모두 투명한 그림이거나 망가진 파일입니다."}</p>{/if}
  </div>
  <footer>
    {#if img && w}
      <span>{w.toLocaleString()} × {h.toLocaleString()}</span>
      <span>{sizeWords(img.size)}</span>
      <span>{img.mime.replace("image/", "").toUpperCase()}{img.mime === "image/gif" ? " · 첫 장면만" : ""}</span>
      <span class="grow"></span>
      <button title="작게 (⌘-)" aria-label="작게" onclick={smaller}>−</button>
      <button title="화면에 맞게 (⌃0)" onclick={fit} data-testid="image-scale">{Math.round(scale * 100)}%</button>
      <button title="크게 (⌘+)" aria-label="크게" onclick={bigger}>+</button>
    {/if}
  </footer>
</div>

<style>
  .image {
    display: flex;
    flex-direction: column;
    height: 100%;
    background: var(--bg);
  }
  .room {
    flex: 1;
    min-height: 0;
    overflow: auto;
    display: flex;
    outline: none;
  }
  canvas {
    flex: none;
    margin: auto; /* centred, and still all of it reachable by scrolling when it is larger */
    /* what can be seen through shows as squares */
    background: repeating-conic-gradient(#3a3c4a 0 25%, #31333f 0 50%) 0 0 / 16px 16px;
  }
  .dots {
    image-rendering: pixelated;
  }
  .why {
    margin: auto;
    padding: 0 24px;
    color: var(--muted);
  }
  footer {
    display: flex;
    align-items: center;
    gap: 12px;
    min-height: 26px;
    padding: 0 12px;
    font-size: 12px;
    color: var(--muted);
    border-top: 1px solid var(--panel-border);
  }
  .grow {
    flex: 1;
  }
  footer button {
    padding: 0 7px;
    font-size: 12px;
    line-height: 18px;
  }
</style>

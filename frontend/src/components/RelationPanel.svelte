<script lang="ts">
  // The relation picture (4 a): the symbol in the middle, callers or the
  // types above on the left, callees or the types below on the right. Drawn
  // as SVG from lib/graph.ts; the same nodes also read as an indented list.
  // Every change is handed to App, which keeps the state, asks the core and
  // records steps in back/forward.
  import { tick } from "svelte";
  import type { RelAnswer } from "../lib/bridge/types";
  import {
    boxOf, build, layout, listOrder, NODE_H, NODE_W, reveal, ROOT, stateLine, type Box, type GraphView, type RelKind, type VNode,
  } from "../lib/graph";
  import { langOf, LANGS } from "../lib/nav";
  import { cutAt, dotted, signed } from "../lib/paint";

  interface Props {
    view: GraphView;
    answers: Map<string, RelAnswer>;
    /** grows when answers change (the map is changed in place) */
    version: number;
    stale: boolean;
    /** a message about the middle symbol (gone, not found) */
    rootNote: string;
    footprints: Set<string>;
    maximised: boolean;
    onselect: (v: VNode) => void;
    /** the list's arrows: choose without going to the code */
    onfocusnode: (v: VNode) => void;
    onrecentre: (v: VNode) => void;
    onedge: (v: VNode) => void;
    ontoggle: (v: VNode) => void;
    onmore: (v: VNode) => void;
    onhome: () => void;
    onclose: () => void;
    onmaximise: () => void;
    onresize: (dy: number) => void;
    /** switch to another relation (calls and types: the caret's symbol; modules: the file) */
    onkind: (k: RelKind) => void;
    /** which relations can be opened from here */
    kinds: Record<RelKind, boolean>;
    /** modules: group by folder or not */
    ongroup: () => void;
  }
  let {
    view, answers, version, stale, rootNote, footprints, maximised, onselect, onfocusnode, onrecentre, onedge, ontoggle, onmore, onhome, onclose,
    onmaximise, onresize, onkind, kinds, ongroup,
  }: Props = $props();

  let mode = $state<"graph" | "list">("graph");
  let box: HTMLDivElement;
  let svgBox = $state<HTMLDivElement>();
  let listBox = $state<HTMLDivElement>();

  /** marks for the size test's breakdown of the first picture (window.__relProf = []) */
  const prof = (name: string) => {
    const a = (globalThis as any).__relProf;
    if (Array.isArray(a)) a.push([name, performance.now()]);
  };
  const nodes = $derived.by(() => {
    void version;
    prof("build");
    const vs = build(view, answers);
    prof("layout");
    const bounds = layout(vs);
    prof("laid out");
    return { vs, bounds, byPath: new Map(vs.map((v) => [v.path, v])) };
  });
  const rows = $derived(listOrder(nodes.vs));
  const selectedKey = $derived(view.selected !== null ? nodes.byPath.get(view.selected)?.key : undefined);
  const status = $derived.by(() => {
    void version;
    return stateLine([...answers.values()], stale);
  });
  // a folder has no language of its own: that of the first file in the picture
  const lang = $derived([view.root, ...nodes.vs.map((v) => v.node)].map((n) => langOf(n?.location.path ?? "")).find((l) => l) ?? "");
  const limit = $derived(lang ? LANGS[lang][view.kind] ?? "" : "언어 서버가 찾은 것만.");
  const dirs = $derived(view.kind === "calls" ? ["부르는 쪽", "불리는 쪽"] : view.kind === "modules" ? ["가져오는 쪽", "가져와지는 쪽"] : ["위", "아래"]);
  const titles: Record<RelKind, string> = { calls: "호출", types: "타입", modules: "모듈" };

  // pan and zoom
  let tx = $state(0), ty = $state(0), k = $state(1);
  let fitted = "";
  export function fit() {
    const r = svgBox?.getBoundingClientRect();
    if (!r || !r.width) return;
    const b = nodes.bounds;
    // room for the fold buttons beside the outer nodes (the direction words
    // are above the drawing area now)
    const w = b.maxX - b.minX + 80, h = b.maxY - b.minY + 24;
    k = Math.min(1.25, Math.max(0.15, Math.min(r.width / w, r.height / h)));
    tx = r.width / 2 - ((b.minX + b.maxX) / 2) * k;
    ty = r.height / 2 - ((b.minY + b.maxY) / 2) * k;
  }
  $effect(() => {
    // a new middle: fit once it is drawn
    const key = JSON.stringify(view.root.location) + view.kind;
    void nodes;
    if (key !== fitted && svgBox) {
      fitted = key;
      prof("drawn");
      tick().then(() => {
        prof("fit");
        fit();
        requestAnimationFrame(() => prof("frame"));
      });
    }
  });
  // Keep the chosen node and the nodes that just came in view: after an
  // unfold, a choice, a new middle's answers, back/forward. Only as far as
  // needed, the zoom kept, never while the picture is being dragged.
  let revealOn = true;
  /** off only to show what happens without it (e2e positive control) */
  export function setReveal(on: boolean) {
    revealOn = on;
  }
  // A change nobody made (the disk changed, the index filled the left side):
  // the screen calls unattended() just before it puts the new answers in. If
  // the whole picture was in view then, it is fitted again once drawn, as a
  // new picture would be; if only a part was (zoomed or moved by the reader),
  // it is left as the reader had it.
  let autoFit: boolean | null = null;
  let autoFitOn = true;
  /** off only to show what happens without it (e2e positive control) */
  export function setAutoFit(on: boolean) {
    autoFitOn = on;
  }
  export function unattended() {
    autoFit = allInView();
  }
  /** every node (and its fold button) inside the drawing area */
  function allInView(): boolean {
    const r = svgBox?.getBoundingClientRect();
    if (!r || !r.width || mode !== "graph") return false;
    const b = nodes.bounds;
    const x0 = (b.minX - 22) * k + tx, x1 = (b.maxX + 22) * k + tx;
    const y0 = (b.minY - 4) * k + ty, y1 = (b.maxY + 4) * k + ty;
    return x0 >= -0.5 && y0 >= -0.5 && x1 <= r.width + 0.5 && y1 <= r.height + 0.5;
  }
  let seen = new Set<string>();
  let seenSel: string | null | undefined;
  let seenRoot = "";
  const padded = (v: VNode): Box => {
    const b = boxOf(v);
    return { x0: b.x0 - 22, x1: b.x1 + 22, y0: b.y0 - 4, y1: b.y1 + 4 };
  };
  $effect(() => {
    const vs = nodes.vs;
    const sel = view.selected;
    const rootKey = JSON.stringify(view.root.location) + view.kind;
    const fresh = vs.filter((v) => !seen.has(v.path));
    const selChanged = sel !== seenSel;
    const newRoot = rootKey !== seenRoot;
    seen = new Set(vs.map((v) => v.path));
    seenSel = sel;
    seenRoot = rootKey;
    const refit = autoFit;
    autoFit = null;
    if (refit && autoFitOn && !newRoot) {
      tick().then(() => {
        if (!drag) fit();
      });
      return;
    }
    if (newRoot || (!fresh.length && !selChanged)) return;
    const chosen = sel !== null ? nodes.byPath.get(sel) : undefined;
    tick().then(() => {
      if (!revealOn || drag || !svgBox) return;
      const r = svgBox.getBoundingClientRect();
      if (!r.width) return;
      const to = reveal(r.width, r.height, { tx, ty, k }, fresh.map(padded), chosen ? padded(chosen) : null);
      tx = to.tx;
      ty = to.ty;
    });
  });
  let drag: { x: number; y: number; tx: number; ty: number } | null = null;
  /** the longest gap between two drawn frames while dragging or zooming (size test) */
  function down(e: PointerEvent) {
    if (e.button !== 0 || (e.target as Element).closest(".node, .edge-hit, .fold")) return;
    drag = { x: e.clientX, y: e.clientY, tx, ty };
    (e.currentTarget as Element).setPointerCapture(e.pointerId);
  }
  function move(e: PointerEvent) {
    if (!drag) return;
    tx = drag.tx + e.clientX - drag.x;
    ty = drag.ty + e.clientY - drag.y;
  }
  function up() {
    drag = null;
  }
  function wheel(e: WheelEvent) {
    e.preventDefault();
    if (e.metaKey || e.ctrlKey) {
      // ⌘ wheel, or a pinch (WebKit sends it as a wheel with ctrl)
      const r = svgBox!.getBoundingClientRect();
      const px = e.clientX - r.left, py = e.clientY - r.top;
      const nk = Math.min(3, Math.max(0.1, k * Math.exp(-e.deltaY * 0.01)));
      tx = px - ((px - tx) * nk) / k;
      ty = py - ((py - ty) * nk) / k;
      k = nk;
    } else {
      tx -= e.deltaX;
      ty -= e.deltaY;
    }
  }
  export function zoomBy(f: number) {
    const r = svgBox!.getBoundingClientRect();
    const px = r.width / 2, py = r.height / 2;
    const nk = Math.min(3, Math.max(0.1, k * f));
    tx = px - ((px - tx) * nk) / k;
    ty = py - ((py - ty) * nk) / k;
    k = nk;
  }
  export function panBy(dx: number, dy: number) {
    tx += dx;
    ty += dy;
  }

  // drawing helpers
  /** There is no room for the numbers of what cannot be seen: they are in the title of the node (hides). */
  const cut = (s: string, n: number) => (s.length > n ? signed(s, 0, cutAt(s, n - 1)) + "…" : signed(s));
  const hides = (v: VNode) => signed(v.node!.name) !== v.node!.name || signed(where(v)) !== where(v);
  function edgePath(v: VNode): string {
    const p = nodes.byPath.get(v.parent ?? "");
    if (!p) return "";
    const dir = v.side === "in" ? -1 : 1;
    const x1 = p.x + (dir * NODE_W) / 2, y1 = p.y;
    const x2 = v.x - (dir * NODE_W) / 2, y2 = v.y;
    const mx = (x1 + x2) / 2;
    return `M${x1},${y1} C${mx},${y1} ${mx},${y2} ${x2},${y2}`;
  }
  const edgeMid = (v: VNode) => {
    const p = nodes.byPath.get(v.parent ?? "")!;
    return { x: (p.x + v.x) / 2, y: (p.y + v.y) / 2 };
  };
  const where = (v: VNode) => v.node?.location.path ? (v.node.container ?? "") : "밖: " + (v.node?.location.source?.label ?? v.node?.location.outside ?? "");
  const kindWord: Record<string, string> = {
    function: "fn", method: "method", class: "class", struct: "struct", interface: "trait", enum: "enum", impl: "impl", constructor: "new",
    file: "", folder: "폴더", module: "모듈",
  };

  // clicks: one selects and goes to the code, two re-centre
  function click(v: VNode, e: MouseEvent) {
    e.stopPropagation();
    if (v.type === "more") return onmore(v);
    if (v.type === "outside") return ontoggle(v);
    if (v.type === "elsewhere") return onedge(v);
    if (v.type === "note") return;
    onselect(v);
  }
  function dbl(v: VNode, e: MouseEvent) {
    e.stopPropagation();
    if (v.type === "symbol" && v.node?.location.path) onrecentre(v);
  }

  // the list: ↑↓ move, ←→ fold/unfold, Enter goes to the code
  const selIndex = $derived(Math.max(0, rows.findIndex((v) => v.path === view.selected)));
  async function listKey(e: KeyboardEvent) {
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    const cur = rows[selIndex];
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      const n = rows[Math.min(rows.length - 1, Math.max(0, selIndex + (e.key === "ArrowDown" ? 1 : -1)))];
      if (n && n.type !== "note") onfocusnode(n);
    } else if ((e.key === "ArrowRight" || e.key === "ArrowLeft") && cur) {
      const opening = (e.key === "ArrowRight") === (cur.side !== "in");
      if ((cur.canExpand && !cur.expanded && opening) || (cur.expanded && !opening && cur.type !== "root")) ontoggle(cur);
    } else if (e.key === "Enter" && cur) {
      if (cur.type === "more") onmore(cur);
      else if (cur.type === "outside") ontoggle(cur);
      else onselect(cur);
    } else if (e.key === "Escape") {
      onclose();
    } else return;
    e.preventDefault();
    e.stopPropagation();
    await tick();
    listBox?.querySelector(".lrow.sel")?.scrollIntoView({ block: "nearest" });
  }
  function graphKey(e: KeyboardEvent) {
    if (e.key === "Escape" && !e.metaKey && !e.ctrlKey && !e.altKey) {
      e.preventDefault();
      e.stopPropagation();
      onclose();
    }
  }

  export function focus() {
    (mode === "list" ? listBox : box)?.focus();
  }
  export function setMode(m: "graph" | "list") {
    mode = m;
    tick().then(focus);
  }
  export function probe() {
    return {
      mode, k, tx, ty, status, rootNote, stale,
      nodes: nodes.vs.map((v) => ({
        path: v.path, type: v.type, side: v.side, depth: v.depth, name: v.node?.name ?? null, container: v.node?.container ?? null,
        path_: v.node?.location.path ?? null, outside: v.node?.location.outside ?? null, line: v.node?.location.start.line ?? null,
        back: !!v.back, canExpand: v.canExpand, expanded: v.expanded, count: v.count ?? null, note: v.note ?? null,
        sites: v.sites?.length ?? 0, x: v.x, y: v.y, foot: !!(v.key && footprints.has(v.key)), lines: v.lines ?? null,
      })),
      selected: view.selected,
      limit,
      kind: view.kind,
      group: !!view.group,
      dirs,
    };
  }

  // resizing the panel by its top edge
  let resizing: number | null = null;
  function resizeDown(e: PointerEvent) {
    resizing = e.clientY;
    (e.currentTarget as Element).setPointerCapture(e.pointerId);
  }
  function resizeMove(e: PointerEvent) {
    if (resizing === null) return;
    onresize(resizing - e.clientY);
    resizing = e.clientY;
  }
</script>

<div class="panel" bind:this={box} tabindex="-1" onkeydown={graphKey} role="region" aria-label="관계 그림" data-testid="relation-panel">
  {#if !maximised}
    <div class="grip" role="separator" aria-orientation="horizontal" onpointerdown={resizeDown} onpointermove={resizeMove}
      onpointerup={() => (resizing = null)}></div>
  {/if}
  <header>
    <span class="kinds" role="group" aria-label="관계 종류">
      {#each ["calls", "types", "modules"] as RelKind[] as k}
        <button class={["kindb", { on: view.kind === k }]} aria-pressed={view.kind === k} disabled={view.kind !== k && !kinds[k]}
          title={k === "modules" ? "지금 파일이 가운데 (⌃⌥M)" : `지금 커서의 심볼이 가운데 (${k === "calls" ? "⌃⌥H" : "⌃H"})`}
          onclick={() => view.kind !== k && onkind(k)} data-testid="relation-kind-{k}">{titles[k]}</button>
      {/each}
    </span>
    <span class="subject">{dotted(view.root.name)}</span>
    {#if view.kind === "modules"}
      <button class="icon" aria-pressed={!!view.group} title="노드를 파일이 든 폴더로 묶기" onclick={ongroup} data-testid="relation-group">폴더로 묶기{view.group ? " ✓" : ""}</button>
    {/if}
    {#if status}<span class={["state", { warn: status.startsWith("확정") || status.startsWith("낡음") }]} data-testid="relation-state">{dotted(status)}</span>{/if}
    {#if rootNote}<span class="state warn" data-testid="relation-root-note">{dotted(rootNote)}</span>{/if}
    <span class="grow"></span>
    <button class="icon" title="시작한 심볼과 그때의 코드 위치로" onclick={onhome} data-testid="relation-home">처음으로</button>
    <button class="icon" title="전체를 화면에 맞춤" onclick={fit} disabled={mode !== "graph"}>맞춤</button>
    <button class="icon" aria-pressed={mode === "list"} title="그림과 목록 바꾸기" onclick={() => setMode(mode === "graph" ? "list" : "graph")}
      data-testid="relation-mode">{mode === "graph" ? "목록" : "그림"}</button>
    <button class="icon" title={maximised ? "원래 크기로" : "코드 면 자리 전체로"} onclick={onmaximise}>{maximised ? "줄이기" : "키우기"}</button>
    <button class="icon" title="닫기 (esc)" onclick={onclose}>닫기</button>
  </header>
  <div class="limit" data-testid="relation-limit">{limit}</div>
  {#if mode === "graph"}
    <!-- outside the drawing area, so no node can go under them; fit and
         keeping in view measure the area below -->
    <div class="dirbar">
      <span class="dir-word" data-testid="relation-dir-left">← {dirs[0]}</span>
      <span class="hint" data-testid="relation-hint">끌어서 옮기기 · ⌘휠이나 두 손가락 벌리기로 확대 · 두 번 누르면 가운데로</span>
      <span class="dir-word" data-testid="relation-dir-right">{dirs[1]} →</span>
    </div>
    <div class="canvas" bind:this={svgBox} onpointerdown={down} onpointermove={move} onpointerup={up} onwheel={wheel} role="presentation">
      <svg width="100%" height="100%">
        <g transform="translate({tx},{ty}) scale({k})">
          {#each nodes.vs as v (v.path)}
            {#if v.parent !== null}
              {@const d = edgePath(v)}
              <path class={["edge", { dashed: v.type === "elsewhere" }]} d={d} />
              {#if (v.type === "symbol" || v.type === "elsewhere") && v.sites?.length && view.kind !== "types"}
                <path class="edge-hit" d={d} role="button" tabindex="-1" aria-label={view.kind === "modules" ? "가져오는 줄로" : "부르는 줄로"}
                  onclick={(e) => { e.stopPropagation(); onedge(v); }} onkeydown={() => {}} data-path={v.path} />
                {#if v.sites.length > 1}
                  {@const m = edgeMid(v)}
                  <g class="count" transform="translate({m.x},{m.y})"><rect x="-11" y="-8" width="22" height="16" rx="8" /><text y="4">{v.sites.length}</text></g>
                {/if}
              {/if}
            {/if}
          {/each}
          {#each nodes.vs as v (v.path)}
            <g class={["node", v.type, {
              sel: view.selected === v.path, same: !!selectedKey && v.key === selectedKey && view.selected !== v.path,
              out: v.type === "symbol" && !v.node?.location.path, back: v.back, foot: !!(v.key && footprints.has(v.key)),
            }]} transform="translate({boxOf(v).x0},{v.y - NODE_H / 2})" role="button" tabindex="-1"
              onclick={(e) => click(v, e)} ondblclick={(e) => dbl(v, e)} onkeydown={() => {}} data-path={v.path}>
              <rect width={v.w ?? NODE_W} height={NODE_H} rx="5" />
              {#if v.type === "symbol" || v.type === "root"}
                {#if hides(v)}<title>{dotted(`${v.node!.name}\n${where(v)}`)}</title>{/if}
                <text class="name" x="10" y="17">{cut(v.node!.name, 22)}<tspan class="kind" dx="6">{kindWord[v.node!.kind] ?? v.node!.kind}</tspan>{#if v.back}<tspan class="backmark" dx="6">↩ 위에 있음</tspan>{/if}</text>
                <text class="where" x="10" y="32">{cut(where(v), 30)}</text>
                {#if v.key && footprints.has(v.key)}<circle class="footmark" cx={NODE_W - 9} cy="9" r="3"><title>지나온 노드</title></circle>{/if}
              {:else if v.type === "more"}
                <text class="name" x="10" y="25">더 보기 (+{v.count})</text>
              {:else if v.type === "outside"}
                <text class="name" x="10" y="25">{v.expanded ? "▾" : "▸"} 밖 {v.count}개 <tspan class="where">(열지 않음)</tspan></text>
              {:else if v.type === "elsewhere"}
                <text class="name" x="10" y="17">함수 밖 {v.count}곳</text>
                <text class="where" x="10" y="32">함수 안이 아닌 사용처 · 누르면 차례로</text>
              {:else}
                {@const ls = v.lines ?? [v.note ?? ""]}
                <text class="where note-text" x="11" y={ls.length > 1 ? 17 : 25}>{#each ls as l, i}<tspan x="11" dy={i ? 14 : 0}>{signed(l)}</tspan>{/each}<title>{dotted(v.note ?? "")}</title></text>
              {/if}
            </g>
            {#if v.canExpand && v.type === "symbol"}
              {@const fx = v.side === "in" ? v.x - NODE_W / 2 - 10 : v.x + NODE_W / 2 + 10}
              <g class="fold" transform="translate({fx},{v.y})" role="button" tabindex="-1" aria-label={v.expanded ? "접기" : "펴기"}
                onclick={(e) => { e.stopPropagation(); ontoggle(v); }} onkeydown={() => {}} data-path={v.path}>
                <circle r="8" /><text y="4">{v.expanded ? "−" : "+"}</text>
              </g>
            {/if}
          {/each}
        </g>
      </svg>
    </div>
  {:else}
    <div class="list" bind:this={listBox} tabindex="0" onkeydown={listKey} role="tree" aria-label="관계 목록" data-testid="relation-list">
      {#each rows as v (v.path)}
        <div class={["lrow", v.type, { sel: view.selected === v.path || (view.selected === null && v.path === ROOT), out: v.type === "symbol" && !v.node?.location.path }]}
          role="treeitem" aria-selected={view.selected === v.path} tabindex="-1" style="padding-left: {12 + v.depth * 18}px"
          onclick={(e) => click(v, e)} ondblclick={(e) => dbl(v, e)} onkeydown={() => {}} data-path={v.path}>
          <span class="dir">{v.side === "in" ? "←" : v.side === "out" ? "→" : "●"}</span>
          {#if v.canExpand}<span class="tw">{v.expanded ? "▾" : "▸"}</span>{:else}<span class="tw"></span>{/if}
          {#if v.type === "symbol" || v.type === "root"}
            <code>{dotted(v.node!.name)}</code> <span class="kind">{kindWord[v.node!.kind] ?? v.node!.kind}</span>
            <span class="where">{dotted(where(v))}</span>
            {#if v.sites && v.sites.length > 1}<span class="kind">×{v.sites.length}</span>{/if}
            {#if v.back}<span class="backmark">↩ 위에 있음</span>{/if}
            {#if v.key && footprints.has(v.key)}<span class="footmark-t">●</span>{/if}
          {:else if v.type === "more"}
            더 보기 (+{v.count})
          {:else if v.type === "outside"}
            밖 {v.count}개 <span class="where">(열지 않음)</span>
          {:else if v.type === "elsewhere"}
            함수 밖 {v.count}곳 <span class="where">(함수 안이 아닌 사용처)</span>
          {:else}
            <span class="where">{dotted(v.note ?? "")}</span>
          {/if}
        </div>
      {/each}
    </div>
  {/if}
</div>

<style>
  .panel {
    position: relative;
    display: flex;
    flex-direction: column;
    height: 100%;
    background: var(--panel);
    border-top: 1px solid #44475a;
    outline: none;
    font-size: 12px;
  }
  .grip {
    position: absolute;
    left: 0;
    right: 0;
    top: -3px;
    height: 6px;
    cursor: ns-resize;
    z-index: 1;
  }
  header {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 4px 8px 4px 12px;
    border-bottom: 1px solid var(--panel-border);
    white-space: nowrap;
  }
  .subject,
  code {
    font-family: var(--code-font-family, ui-monospace, Menlo, monospace);
    color: var(--fg);
  }
  .state {
    color: var(--muted);
  }
  .warn {
    color: var(--warn);
  }
  .grow {
    flex: 1;
  }
  .kinds {
    display: inline-flex;
    gap: 2px;
  }
  .kindb {
    padding: 0 7px;
    font-size: 12px;
    line-height: 18px;
    background: none;
    border-color: transparent;
    color: var(--muted);
  }
  .kindb.on {
    color: var(--fg);
    font-weight: 600;
    border-color: #44475a;
    background: #343746;
  }
  .icon {
    padding: 0 6px;
    font-size: 12px;
    line-height: 18px;
    background: none;
    border-color: transparent;
  }
  .limit {
    padding: 2px 12px;
    color: var(--dim);
  }
  .canvas {
    position: relative;
    flex: 1;
    min-height: 0;
    overflow: hidden;
    cursor: grab;
    touch-action: none;
  }
  svg {
    display: block;
  }
  .dirbar {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 2px 10px;
    font-size: 11px;
    white-space: nowrap;
  }
  .dir-word {
    flex: none;
    color: var(--muted);
  }
  .hint {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    text-align: center;
    color: var(--dim);
  }
  .edge.dashed {
    stroke-dasharray: 4 3;
  }
  .node.elsewhere rect {
    fill: #262731;
    stroke-dasharray: 4 3;
  }
  .edge {
    fill: none;
    stroke: #5b5e75;
    stroke-width: 1.2;
  }
  .edge-hit {
    fill: none;
    stroke: transparent;
    stroke-width: 10;
    cursor: pointer;
  }
  .edge-hit:hover {
    stroke: rgba(139, 233, 253, 0.25);
  }
  .count rect {
    fill: #343746;
    stroke: #5b5e75;
  }
  .count text,
  .fold text {
    fill: var(--fg);
    font-size: 11px;
    text-anchor: middle;
  }
  .node {
    cursor: pointer;
  }
  .node rect {
    fill: #2b2d3a;
    stroke: #44475a;
  }
  .node.root rect {
    fill: #343746;
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .node.same rect {
    stroke: #bd93f9;
    stroke-dasharray: 4 3;
  }
  .node.sel rect {
    stroke: var(--accent);
    stroke-width: 2;
    fill: #3a3c4e;
  }
  .node.out rect,
  .node.outside rect {
    fill: #262731;
    stroke-dasharray: 3 3;
  }
  .node.note rect {
    fill: none;
    stroke: #3b3d4e;
    stroke-dasharray: 2 3;
  }
  .node.more rect {
    fill: #262731;
  }
  .name {
    fill: var(--fg);
    font-family: var(--code-font-family, ui-monospace, Menlo, monospace);
    font-size: 12px;
  }
  .node.out .name {
    fill: var(--muted);
  }
  .kind {
    fill: var(--dim);
    color: var(--dim);
    font-family: -apple-system, sans-serif;
    font-size: 10px;
  }
  .where {
    fill: var(--dim);
    color: var(--dim);
    font-size: 11px;
  }
  .backmark {
    fill: var(--warn);
    color: var(--warn);
    font-size: 10px;
  }
  .footmark {
    fill: #50fa7b;
  }
  .footmark-t {
    color: #50fa7b;
    font-size: 9px;
  }
  .fold {
    cursor: pointer;
  }
  .fold circle {
    fill: #343746;
    stroke: #5b5e75;
  }
  .list {
    flex: 1;
    overflow: auto;
    outline: none;
    padding: 4px 0;
  }
  .lrow {
    display: flex;
    align-items: baseline;
    gap: 6px;
    padding: 1px 12px;
    white-space: nowrap;
    cursor: pointer;
  }
  .lrow.sel {
    background: var(--row-active);
  }
  .list:focus .lrow.sel {
    background: var(--row-focus);
  }
  .lrow.out code {
    color: var(--muted);
  }
  .dir,
  .tw {
    width: 10px;
    color: var(--dim);
  }
</style>

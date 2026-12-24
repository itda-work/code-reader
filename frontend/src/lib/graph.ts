// The relation picture's model (no DOM, unit-tested): which nodes are drawn
// from the answers so far, where they go, and the state that back/forward
// keeps (the centre, the chosen node, the unfolded branches).
//
// The picture is a tree that opens to both sides of the symbol in the middle:
// left ("in") the callers or the types above, right ("out") the callees or
// the types below. Each node is identified by its branch: the side and the
// symbols from the middle to it, so the same symbol can stand on two
// branches. A symbol that already stands higher on its own branch is drawn
// with a "back" mark and not unfolded (recursion, functions that call each
// other).
import type { Location, RelAnswer, RelEdge, RelNode, RelSide } from "./bridge/types";
import { whyShort } from "./nav";
import { cutAt } from "./paint";

export type RelKind = "calls" | "types" | "modules";

/** How many children a node shows before "더 보기". */
export const CHILD_LIMIT = 12;
/** A branch is not unfolded deeper than this (a guard; the back mark stops cycles first). */
export const MAX_DEPTH = 24;

/** What back/forward keeps of a picture. */
export interface GraphView {
  kind: RelKind;
  root: RelNode;
  /** unfolded branches (node paths), and opened "outside" groups */
  expanded: string[];
  /** the chosen node's path ("" is the middle), or null */
  selected: string | null;
  /** extra children shown after "더 보기", by node path */
  more: Record<string, number>;
  /** modules: folders grouped (nodes are folders) */
  group?: boolean;
  /** modules: the language of the picture */
  lang?: string;
}

/**
 * The symbol, without its line (lines move when a file changes): its file,
 * container and name, and which of the symbols of that name in that container
 * it is (a name defined twice, overloads).
 */
export function symKey(n: RelNode): string {
  const where = n.location.path ?? "@" + (n.location.outside ?? "");
  return `${where}#${n.container ?? ""}#${n.name}` + (n.nth ? `#${n.nth}` : "");
}

/** Where an answer is kept: the side and the symbol it unfolds. */
export function answerKey(side: RelSide, n: RelNode): string {
  return `${side}|${symKey(n)}`;
}

const SEP = "\u001f";
export const ROOT = "";
export function childPath(parent: string, side: RelSide, key: string): string {
  return parent === ROOT ? side + SEP + key : parent + SEP + key;
}
export function outsidePath(parent: string, side: RelSide): string {
  return childPath(parent, side, "@outside");
}

export type VKind = "root" | "symbol" | "more" | "outside" | "note" | "elsewhere";

/** One drawn box. */
export interface VNode {
  path: string;
  type: VKind;
  side: RelSide | null; // null: the middle
  depth: number; // 0 middle, 1 next to it, ...
  parent: string | null;
  node?: RelNode;
  key?: string; // symKey
  /** call sites of the edge from its parent */
  sites?: Location[];
  /** already higher on this branch: not unfolded */
  back?: boolean;
  canExpand: boolean;
  expanded: boolean;
  /** unfolded but its answer has not come */
  loading?: boolean;
  /** "more": how many are hidden; "outside": how many are outside; "elsewhere": how many uses */
  count?: number;
  note?: string;
  /** a note's lines and its box's width (a note box grows away from its parent) */
  lines?: string[];
  w?: number;
  // layout (set by layout())
  x: number;
  y: number;
}

export interface BuildOptions {
  limit?: number;
  maxDepth?: number;
  /** off only to show what happens without it (test 4) */
  ancestorCheck?: boolean;
}

/** Why a side has nothing to draw; never an empty side without words. */
export function sideNote(a: RelAnswer | undefined, kind: RelKind, side: RelSide, group = false): string | null {
  if (!a) return "묻는 중…";
  if (a.state === "counting") return "색인 중 — 끝나면 그립니다";
  if (a.state === "collecting") return a.total ? `모으는 중 (${a.seen ?? 0} / ${a.total}) — 다 보면 그립니다` : "모으는 중 (파일 목록을 읽는 중) — 다 보면 그립니다";
  if (a.state === "unavailable") return a.reason || "답이 없습니다";
  if (a.unsupported) return a.unsupported;
  if (a.edges.length === 0) {
    if (kind === "modules") {
      if (side === "in") return group ? "이 폴더를 가져오는 파일을 찾지 못함" : "이 파일을 가져오는 파일을 찾지 못함";
      return group ? "이 폴더가 가져오는 모듈을 찾지 못함" : "이 파일이 가져오는 모듈을 찾지 못함";
    }
    const what = kind === "calls" ? (side === "in" ? "부르는 곳" : "부르는 것")
      : side === "in" ? "위 타입" : "아래 타입";
    return `언어 서버가 찾은 ${what} 없음`;
  }
  return null;
}

/** The drawn nodes, middle first, then each side depth-first. */
export function build(view: GraphView, answers: Map<string, RelAnswer>, o: BuildOptions = {}): VNode[] {
  const limit = o.limit ?? CHILD_LIMIT;
  const maxDepth = o.maxDepth ?? MAX_DEPTH;
  const check = o.ancestorCheck ?? true;
  const expanded = new Set(view.expanded);
  const rootKey = symKey(view.root);
  const out: VNode[] = [
    { path: ROOT, type: "root", side: null, depth: 0, parent: null, node: view.root, key: rootKey, canExpand: false, expanded: true, x: 0, y: 0 },
  ];
  const visit = (parentPath: string, parent: RelNode, side: RelSide, depth: number, ancestors: Set<string>) => {
    const a = answers.get(answerKey(side, parent));
    const elsewhere = side === "in" ? a?.elsewhere ?? [] : [];
    const note = sideNote(a, view.kind, side, !!view.group);
    if (note && (!a || (a.edges.length === 0 && elsewhere.length === 0))) {
      const { lines, w } = wrapNote(note);
      out.push({ path: childPath(parentPath, side, "@note"), type: "note", side, depth, parent: parentPath, note, lines, w, canExpand: false, expanded: false, loading: !a, x: 0, y: 0 });
      return;
    }
    const edges = a!.edges;
    const inside = edges.filter((e) => e.node.location.path);
    const outside = edges.filter((e) => !e.node.location.path);
    const shown = limit + (view.more[parentPath] ?? 0);
    for (const e of inside.slice(0, shown)) child(parentPath, side, depth, ancestors, e);
    if (inside.length > shown) {
      out.push({ path: childPath(parentPath, side, "@more"), type: "more", side, depth, parent: parentPath, count: inside.length - shown, canExpand: false, expanded: false, x: 0, y: 0 });
    }
    if (outside.length) {
      const gp = outsidePath(parentPath, side);
      const open = expanded.has(gp);
      out.push({ path: gp, type: "outside", side, depth, parent: parentPath, count: outside.length, canExpand: true, expanded: open, x: 0, y: 0 });
      if (open) {
        for (const e of outside) {
          const key = symKey(e.node);
          out.push({ path: childPath(gp, side, key), type: "symbol", side, depth: depth + 1, parent: gp, node: e.node, key, sites: e.sites, canExpand: false, expanded: false, x: 0, y: 0 });
        }
      }
    }
    if (elsewhere.length) {
      // the uses no caller holds: with the callers' sites they are the uses list
      out.push({ path: childPath(parentPath, side, "@elsewhere"), type: "elsewhere", side, depth, parent: parentPath, count: elsewhere.length, sites: elsewhere, canExpand: false, expanded: false, x: 0, y: 0 });
    }
  };
  const child = (parentPath: string, side: RelSide, depth: number, ancestors: Set<string>, e: RelEdge) => {
    const key = symKey(e.node);
    const path = childPath(parentPath, side, key);
    const back = check && ancestors.has(key);
    const canExpand = !back && depth < maxDepth;
    const open = canExpand && expanded.has(path);
    const v: VNode = { path, type: "symbol", side, depth, parent: parentPath, node: e.node, key, sites: e.sites, back, canExpand, expanded: open, x: 0, y: 0 };
    out.push(v);
    if (open) {
      v.loading = !answers.has(answerKey(side, e.node));
      const next = new Set(ancestors);
      next.add(key);
      visit(path, e.node, side, depth + 1, next);
    }
  };
  for (const side of ["in", "out"] as RelSide[]) visit(ROOT, view.root, side, 1, new Set([rootKey]));
  return out;
}

/** The answers the picture needs and does not have: [side, node]. */
export function needed(view: GraphView, answers: Map<string, RelAnswer>, nodes = build(view, answers)): [RelSide, RelNode][] {
  const want: [RelSide, RelNode][] = [];
  const seen = new Set<string>();
  const add = (side: RelSide, n: RelNode) => {
    const k = answerKey(side, n);
    if (!answers.has(k) && !seen.has(k)) {
      seen.add(k);
      want.push([side, n]);
    }
  };
  add("in", view.root);
  add("out", view.root);
  for (const v of nodes) if (v.type === "symbol" && v.expanded && v.node && v.side) add(v.side, v.node);
  return want;
}

/** Width of text as drawn in a note (11px): wide letters (Hangul, CJK) about 10.5px, a space 3.5px, others 6.3px. */
export function textWidth(s: string): number {
  let w = 0;
  for (const ch of s) w += /[\u1100-\u11ff\u2e80-\ua4cf\uac00-\ud7af\uf900-\ufaff\uff00-\uffef]/.test(ch) ? 10.5 : ch === " " ? 3.5 : 6.3;
  return w;
}

/** A note in at most two lines, in a box at least NODE_W wide and at most NOTE_MAX. */
export const NOTE_MAX = 440;
export function wrapNote(text: string): { lines: string[]; w: number } {
  const pad = 22;
  const total = textWidth(text);
  if (total + pad <= NODE_W) return { lines: [text], w: NODE_W };
  const w = Math.min(NOTE_MAX, Math.max(NODE_W, Math.ceil(total / 2 + pad + 24)));
  const room = w - pad;
  const words = text.split(" ");
  const lines: string[] = [""];
  for (const word of words) {
    const cur = lines[lines.length - 1];
    const next = cur ? cur + " " + word : word;
    if (textWidth(next) <= room || !cur) lines[lines.length - 1] = next;
    else lines.push(word);
  }
  if (lines.length > 2) {
    // too long for two lines: cut the second (the whole note is in the title)
    let second = lines.slice(1).join(" ");
    while (textWidth(second + "…") > room && second.length) second = second.slice(0, cutAt(second, second.length - 1));
    return { lines: [lines[0], second + "…"], w };
  }
  // the box as wide as its longest line
  return { lines, w: Math.max(NODE_W, Math.ceil(Math.max(...lines.map(textWidth))) + pad) };
}

/** The box of a node: a note grows away from its parent. */
export function boxOf(v: VNode): { x0: number; x1: number; y0: number; y1: number } {
  const w = v.w ?? NODE_W;
  const inner = v.side === "in" ? v.x + NODE_W / 2 : v.x - NODE_W / 2;
  const [x0, x1] = v.side === "in" ? [inner - w, inner] : v.side === "out" ? [inner, inner + w] : [v.x - NODE_W / 2, v.x + NODE_W / 2];
  return { x0, x1, y0: v.y - NODE_H / 2, y1: v.y + NODE_H / 2 };
}

// Layout: columns by depth (left side mirrored), each subtree gets its own
// band of rows, so no two boxes can overlap.
export const NODE_W = 210;
export const NODE_H = 40;
export const COL = 270; // distance between columns
export const ROW = 50; // distance between rows

/** Sets x, y (box centres) of every node and returns the bounds. */
export function layout(nodes: VNode[]): { minX: number; maxX: number; minY: number; maxY: number } {
  const kids = new Map<string, VNode[]>();
  for (const v of nodes) {
    if (v.parent === null) continue;
    const k = v.parent + "|" + v.side;
    if (!kids.has(k)) kids.set(k, []);
    kids.get(k)!.push(v);
  }
  const childrenOf = (v: VNode, side: RelSide) => kids.get(v.path + "|" + side) ?? [];
  const rows = new Map<string, number>();
  const size = (v: VNode, side: RelSide): number => {
    const cs = childrenOf(v, side);
    const n = cs.length ? cs.reduce((s, c) => s + size(c, side), 0) : 1;
    rows.set(v.path + "|" + side, n);
    return n;
  };
  const place = (v: VNode, side: RelSide, top: number) => {
    const cs = childrenOf(v, side);
    let t = top;
    for (const c of cs) {
      const n = rows.get(c.path + "|" + side)!;
      c.x = (side === "in" ? -1 : 1) * c.depth * COL;
      c.y = (t + n / 2 - 0.5) * ROW;
      place(c, side, t);
      t += n;
    }
  };
  const root = nodes[0];
  root.x = 0;
  root.y = 0;
  for (const side of ["in", "out"] as RelSide[]) {
    const n = size(root, side);
    place(root, side, -n / 2 + 0.5);
  }
  let minX = Infinity, maxX = -Infinity, minY = Infinity, maxY = -Infinity;
  for (const v of nodes) {
    const b = boxOf(v);
    minX = Math.min(minX, b.x0);
    maxX = Math.max(maxX, b.x1);
    minY = Math.min(minY, b.y0);
    maxY = Math.max(maxY, b.y1);
  }
  return { minX, maxX, minY, maxY };
}

/** Whether any two boxes overlap (for the tests); wide notes included. */
export function overlaps(nodes: VNode[]): [string, string] | null {
  const bs = nodes.map((v) => ({ v, b: boxOf(v) })).sort((p, q) => p.b.y0 - q.b.y0);
  for (let i = 0; i < bs.length; i++) {
    for (let j = i + 1; j < bs.length && bs[j].b.y0 < bs[i].b.y1; j++) {
      const a = bs[i].b, b = bs[j].b;
      if (a.x0 < b.x1 && b.x0 < a.x1) return [bs[i].v.path, bs[j].v.path];
    }
  }
  return null;
}

// Changes to the view. Each returns a new view (views are kept in history).

export function toggle(view: GraphView, path: string): GraphView {
  const s = new Set(view.expanded);
  if (s.has(path)) {
    // folding a node folds what is under it too
    for (const p of [...s]) if (p === path || p.startsWith(path + SEP)) s.delete(p);
  } else s.add(path);
  return { ...view, expanded: [...s] };
}

export function showMore(view: GraphView, parent: string): GraphView {
  return { ...view, more: { ...view.more, [parent]: (view.more[parent] ?? 0) + CHILD_LIMIT } };
}

export function select(view: GraphView, path: string | null): GraphView {
  return { ...view, selected: path };
}

/** A new picture with n in the middle (modules: grouped or not, and the language). */
export function centre(kind: RelKind, n: RelNode, mod?: { group: boolean; lang: string }): GraphView {
  const v: GraphView = { kind, root: n, expanded: [], selected: ROOT, more: {} };
  return mod ? { ...v, group: mod.group, lang: mod.lang } : v;
}

export function sameView(a: GraphView | undefined, b: GraphView | undefined): boolean {
  return JSON.stringify(a ?? null) === JSON.stringify(b ?? null);
}

/** The words for the picture's state line. */
export function stateLine(answers: (RelAnswer | undefined)[], stale: boolean): string {
  if (stale) return "낡음 — 디스크가 바뀌어 다시 묻는 중";
  if (answers.some((a) => a?.state === "counting")) return "색인 중";
  const c = answers.find((a) => a?.state === "collecting");
  if (c) return c.total ? `모으는 중 (${c.seen ?? 0} / ${c.total})` : "모으는 중";
  const p = answers.find((a) => a?.state === "provisional");
  if (p) return `확정 아님 — ${whyShort(p.reason)}`;
  return "";
}

/** The rows of the list view: the drawn nodes in reading order (left side, middle, right side). */
export function listOrder(nodes: VNode[]): VNode[] {
  const left = nodes.filter((v) => v.side === "in");
  const right = nodes.filter((v) => v.side === "out");
  return [...left, nodes[0], ...right];
}

/** The ancestors' keys of a path's node, middle included (for footprints of a branch). */
export function keysOn(path: string): string[] {
  if (path === ROOT) return [];
  return path.split(SEP).slice(1);
}

export interface Box {
  x0: number;
  x1: number;
  y0: number;
  y1: number;
}

/**
 * Where to move the picture (tx, ty; the zoom k stays) so that the boxes in
 * want are inside the visible area (w × h, less margin). Nothing moves when
 * they already are. When they do not fit at once, first (the chosen node)
 * is shown, and as much of the rest as fits on its side.
 */
export function reveal(
  w: number, h: number, t: { tx: number; ty: number; k: number }, want: Box[], first: Box | null, margin = 24,
): { tx: number; ty: number } {
  const all = first ? [first, ...want] : want;
  if (!all.length) return { tx: t.tx, ty: t.ty };
  const span = (bs: Box[]) => ({
    x0: Math.min(...bs.map((b) => b.x0)) * t.k, x1: Math.max(...bs.map((b) => b.x1)) * t.k,
    y0: Math.min(...bs.map((b) => b.y0)) * t.k, y1: Math.max(...bs.map((b) => b.y1)) * t.k,
  });
  const u = span(all);
  const f = first ? span([first]) : u;
  // one axis: shift so [a0, a1] (screen = a + t) lies in [margin, size - margin]
  const fit = (t0: number, a0: number, a1: number, f0: number, f1: number, size: number) => {
    const lo = margin, hi = size - margin;
    const [b0, b1] = a1 - a0 <= hi - lo ? [a0, a1] : [f0, f1];
    if (b0 + t0 >= lo && b1 + t0 <= hi) return t0;
    if (b1 - b0 > hi - lo) return lo - b0; // even the chosen node is too big: its start
    if (b0 + t0 < lo) return lo - b0;
    return hi - b1;
  };
  return { tx: fit(t.tx, u.x0, u.x1, f.x0, f.x1, w), ty: fit(t.ty, u.y0, u.y1, f.y0, f.y1, h) };
}

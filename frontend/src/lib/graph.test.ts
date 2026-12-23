import { describe, expect, it } from "vitest";
import type { RelAnswer, RelEdge, RelNode, RelSide } from "./bridge/types";
import {
  answerKey, boxOf, build, centre, childPath, CHILD_LIMIT, layout, listOrder, MAX_DEPTH, needed, NODE_H, NODE_W, outsidePath, overlaps,
  reveal, ROOT, select, showMore, sideNote, stateLine, symKey, textWidth, toggle, wrapNote, type Box, type GraphView,
} from "./graph";
import { History } from "./history";

const node = (name: string, path = "a.rs", line = 1): RelNode => ({
  name, kind: "function", container: path, location: { path, start: { line, col: 3 }, end: { line, col: 3 + name.length } },
});
const outside = (name: string): RelNode => ({ name, kind: "function", location: { outside: "~/lib/" + name + ".rs", start: { line: 1, col: 0 }, end: { line: 1, col: 1 } } });
const server = { lang: "rust" as const, server: "fake", state: "ready" as const, restarts: 0, gen: 1 };
const ans = (edges: RelEdge[], extra: Partial<RelAnswer> = {}): RelAnswer => ({ state: "final", server, edges, outside: 0, asked: 1, ...extra });
const e = (n: RelNode, sites = 1): RelEdge => ({ node: n, sites: Array.from({ length: sites }, (_, i) => ({ path: n.location.path, start: { line: 9 + i, col: 0 }, end: { line: 9 + i, col: 1 } })) });

/** A made-up call graph: name -> callees. */
function graph(calls: Record<string, string[]>) {
  const nodes = new Map<string, RelNode>();
  const get = (n: string) => {
    if (!nodes.has(n)) nodes.set(n, n.startsWith("std:") ? outside(n.slice(4)) : node(n, "a.rs", nodes.size + 1));
    return nodes.get(n)!;
  };
  for (const [k, vs] of Object.entries(calls)) {
    get(k);
    vs.forEach(get);
  }
  const answers = new Map<string, RelAnswer>();
  const answer = (side: RelSide, n: RelNode) => {
    const name = [...nodes.entries()].find(([, v]) => v === n)?.[0] ?? n.name;
    const list = side === "out" ? calls[name] ?? [] : Object.entries(calls).filter(([, vs]) => vs.includes(name)).map(([k]) => k);
    const counts = new Map<string, number>();
    for (const x of list) counts.set(x, (counts.get(x) ?? 0) + 1);
    return ans([...counts.entries()].map(([x, c]) => e(get(x), c)));
  };
  /** answer everything the view needs, like the screen does */
  const fill = (v: GraphView) => {
    for (let i = 0; i < 100; i++) {
      const want = needed(v, answers);
      if (!want.length) return;
      for (const [side, n] of want) answers.set(answerKey(side, n), answer(side, n));
    }
  };
  return { get, answers, fill };
}

const names = (vs: ReturnType<typeof build>) => vs.map((v) => (v.type === "symbol" || v.type === "root" ? v.node!.name + (v.back ? "↩" : "") : v.type + ":" + (v.count ?? v.note)));

describe("graph", () => {
  it("opens one step to both sides, then a step per unfold", () => {
    const g = graph({ top: ["mid"], mid: ["low", "low"], low: ["leaf"], other: ["mid"] });
    let v = centre("calls", g.get("mid"));
    g.fill(v);
    let vs = build(v, g.answers);
    expect(names(vs)).toEqual(["mid", "top", "other", "low"]);
    const low = vs.find((x) => x.node?.name === "low")!;
    expect(low.sites?.length).toBe(2);
    expect(low.side).toBe("out");
    v = toggle(v, low.path);
    expect(build(v, g.answers).find((x) => x.path === low.path)?.loading).toBe(true);
    g.fill(v);
    vs = build(v, g.answers);
    expect(names(vs)).toEqual(["mid", "top", "other", "low", "leaf"]);
    expect(vs.at(-1)!.depth).toBe(2);
    // folding folds what is under it
    v = toggle(v, childPath(low.path, "out", symKey(g.get("leaf"))));
    v = toggle(v, low.path);
    expect(v.expanded).toEqual([]);
  });

  it("does not unfold a symbol already on its branch; the same symbol on another branch is drawn", () => {
    const g = graph({ fact: ["fact"], even: ["odd"], odd: ["even"] });
    let v = centre("calls", g.get("fact"));
    g.fill(v);
    let vs = build(v, g.answers);
    expect(names(vs)).toEqual(["fact", "fact↩", "fact↩"]);
    expect(vs[1].canExpand).toBe(false);

    v = centre("calls", g.get("even"));
    g.fill(v);
    const odd = build(v, g.answers).find((x) => x.side === "out")!;
    v = toggle(v, odd.path);
    g.fill(v);
    vs = build(v, g.answers);
    expect(names(vs)).toEqual(["even", "odd", "odd", "even↩"]);
  });

  it("test 4: without the ancestor check a cycle unfolds until the depth limit", () => {
    const g = graph({ even: ["odd"], odd: ["even"] });
    let v = centre("calls", g.get("even"));
    g.fill(v);
    // unfold every node that can be, as a user pressing the button would
    for (let i = 0; i < 100; i++) {
      const vs = build(v, g.answers, { ancestorCheck: false });
      const next = vs.find((x) => x.side === "out" && x.canExpand && !x.expanded);
      if (!next) break;
      v = toggle(v, next.path);
      for (const [side, n] of needed(v, g.answers, build(v, g.answers, { ancestorCheck: false }))) g.answers.set(answerKey(side, n), g.answers.get(answerKey(side, n)) ?? ans([e(g.get(n.name === "even" ? "odd" : "even"))]));
    }
    const vs = build(v, g.answers, { ancestorCheck: false });
    expect(Math.max(...vs.filter((x) => x.side === "out").map((x) => x.depth))).toBe(MAX_DEPTH);
    // with it: one step and the back mark
    const checked = build(centre("calls", g.get("even")), g.answers);
    expect(names(checked.filter((x) => x.side === "out"))).toEqual(["odd"]);
  });

  it("shows 12 children, then more on request; outside nodes are one folded group", () => {
    const callers: Record<string, string[]> = { target: ["std:len", "std:drop"] };
    for (let i = 0; i < 30; i++) callers["c" + i] = ["target"];
    const g = graph(callers);
    let v = centre("calls", g.get("target"));
    g.fill(v);
    let vs = build(v, g.answers);
    const left = vs.filter((x) => x.side === "in");
    expect(left.length).toBe(CHILD_LIMIT + 1);
    expect(left.at(-1)!.type).toBe("more");
    expect(left.at(-1)!.count).toBe(30 - CHILD_LIMIT);
    v = showMore(v, ROOT);
    vs = build(v, g.answers);
    expect(vs.filter((x) => x.side === "in" && x.type === "symbol").length).toBe(24);
    const right = vs.filter((x) => x.side === "out");
    expect(names(right)).toEqual(["outside:2"]);
    v = toggle(v, outsidePath(ROOT, "out"));
    vs = build(v, g.answers);
    const opened = vs.filter((x) => x.side === "out");
    expect(names(opened)).toEqual(["outside:2", "len", "drop"]);
    expect(opened.slice(1).every((x) => !x.canExpand && !x.node!.location.path)).toBe(true);
  });

  it("says why a side is empty, never a bare empty side", () => {
    const n = node("f");
    expect(sideNote(undefined, "calls", "in")).toContain("묻는 중");
    expect(sideNote(ans([], { state: "counting" }), "calls", "in")).toContain("색인 중");
    expect(sideNote(ans([]), "calls", "in")).toBe("언어 서버가 찾은 부르는 곳 없음");
    expect(sideNote(ans([], { unsupported: "이 언어 서버는 이 방향을 알려 주지 않는다." }), "types", "in")).toContain("알려 주지 않는다");
    const answers = new Map([[answerKey("in", n), ans([])], [answerKey("out", n), ans([], { state: "counting" })]]);
    expect(names(build(centre("calls", n), answers))).toEqual(["f", "note:언어 서버가 찾은 부르는 곳 없음", "note:색인 중 — 끝나면 그립니다"]);
  });

  it("lays out without overlapping boxes, left side mirrored", () => {
    // a random tree, every node unfolded
    let seed = 7;
    const rnd = () => ((seed = (seed * 1103515245 + 12345) % 2147483648) / 2147483648);
    const calls: Record<string, string[]> = {};
    for (let i = 0; i < 120; i++) {
      calls["f" + i] = Array.from({ length: Math.floor(rnd() * 4) }, () => "f" + Math.floor(rnd() * 120));
    }
    const g = graph(calls);
    let v = centre("calls", g.get("f0"));
    g.fill(v);
    for (let round = 0; round < 6; round++) {
      for (const x of build(v, g.answers)) if (x.canExpand && !x.expanded && x.type === "symbol") v = toggle(v, x.path);
      g.fill(v);
    }
    const vs = build(v, g.answers);
    expect(vs.length).toBeGreaterThan(100);
    layout(vs);
    expect(overlaps(vs)).toBeNull();
    for (const x of vs) {
      if (x.side === "in") expect(x.x).toBeLessThan(0);
      if (x.side === "out") expect(x.x).toBeGreaterThan(0);
    }
    // positive control: the check finds overlap when two boxes share a place
    vs[2].x = vs[1].x;
    vs[2].y = vs[1].y + 5;
    expect(overlaps(vs)).not.toBeNull();
  });

  it("the list view reads left side, middle, right side", () => {
    const g = graph({ a: ["m"], m: ["z"] });
    const v = centre("calls", g.get("m"));
    g.fill(v);
    expect(listOrder(build(v, g.answers)).map((x) => x.node?.name)).toEqual(["a", "m", "z"]);
  });

  it("history: back brings the code place and the picture's choice back together", () => {
    const g = graph({ a: ["b"], b: ["c"], c: ["leaf"] });
    const h = new History();
    let v = centre("calls", g.get("leaf"));
    h.visit({ path: "a.rs", line: 1 });
    h.jump({ path: "a.rs", line: 1, target: 40 }, 1); // where the picture was opened
    h.setGraph(v);
    const start = v;
    // follow the callers three steps: unfold, choose, go to the code
    const steps: GraphView[] = [];
    let parent = ROOT;
    for (const name of ["c", "b", "a"]) {
      g.fill(v);
      const path = childPath(parent, "in", symKey(g.get(name)));
      const before = v;
      v = select(toggle(v, path), path);
      h.jump({ path: "a.rs", line: 1, target: g.get(name).location.start.line, graph: v }, 1, before);
      steps.push(v);
      parent = path;
    }
    expect(h.back()?.graph).toEqual(steps[1]);
    expect(h.back()?.graph).toEqual(steps[0]);
    const first = h.back()!;
    expect(first.target).toBe(40);
    expect(first.graph?.selected).toBe(ROOT);
    expect(first.graph?.root).toEqual(start.root);
    expect(h.forward()?.graph).toEqual(steps[0]);
    // the same target with another picture (a double click re-centres) is its own step
    const n = h.current!;
    h.jump({ ...n, graph: centre("calls", g.get("c")) }, 1);
    expect(h.back()?.graph).toEqual(steps[0]);
  });
});

describe("graph, review 1", () => {
  it("the uses no caller holds stand as one node on the left; sites and it add up to the uses", () => {
    const n = node("leaf");
    const site = (line: number) => ({ path: "b.rs", start: { line, col: 4 }, end: { line, col: 8 } });
    const answers = new Map([
      [answerKey("in", n), ans([e(node("low")), e(node("mid"), 2)], { uses: 4, elsewhere: [site(1)] })],
      [answerKey("out", n), ans([])],
    ]);
    const vs = build(centre("calls", n), answers);
    expect(names(vs)).toEqual(["leaf", "low", "mid", "elsewhere:1", "note:언어 서버가 찾은 부르는 것 없음"]);
    const left = vs.filter((v) => v.side === "in");
    expect(left.reduce((s, v) => s + (v.sites?.length ?? 0), 0)).toBe(4);
    const el = left.find((v) => v.type === "elsewhere")!;
    expect(el.canExpand).toBe(false);
    expect(el.sites).toEqual([site(1)]);
    // no caller at all, only uses outside functions: the node, not "none"
    const only = new Map([[answerKey("in", n), ans([], { uses: 2, elsewhere: [site(1), site(2)] })], [answerKey("out", n), ans([])]]);
    expect(names(build(centre("calls", n), only)).slice(0, 2)).toEqual(["leaf", "elsewhere:2"]);
  });

  it("a long note wraps into a wider box that overlaps nothing", () => {
    const long = "이 언어 서버는 이 방향을 알려 주지 않는다. (rust-analyzer는 상위 trait을 주지 않는다)";
    const w = wrapNote(long);
    expect(w.lines.length).toBe(2);
    expect(w.w).toBeGreaterThan(NODE_W);
    for (const l of w.lines) expect(textWidth(l)).toBeLessThanOrEqual(w.w - 22);
    expect(w.lines.join(" ")).toBe(long);
    // the note on the left of a trait, two implementations on the right, one unfolded
    const t = node("Shape"), sq = node("Square", "a.rs", 9), ci = node("Circle", "a.rs", 10);
    const answers = new Map([
      [answerKey("in", t), ans([], { unsupported: long })],
      [answerKey("out", t), ans([e(sq), e(ci)])],
      [answerKey("out", sq), ans([], { unsupported: "Rust 타입에는 아래 방향(자식 타입)이 없다." })],
    ]);
    let v = centre("types", t);
    v = toggle(v, build(v, answers).find((x) => x.node?.name === "Square")!.path);
    const vs = build(v, answers);
    const b = layout(vs);
    expect(overlaps(vs)).toBeNull();
    const note = vs.find((x) => x.type === "note" && x.side === "in")!;
    // it grows away from the middle: its inner edge is where the edge ends
    expect(boxOf(note).x1).toBe(note.x + NODE_W / 2);
    expect(boxOf(note).x0).toBe(b.minX);
  });

  it("two symbols of one name in one container are two nodes (nth)", () => {
    const user = node("first_user");
    const t0: RelNode = { ...node("twice", "x.py", 4) };
    const t1: RelNode = { ...node("twice", "x.py", 12), nth: 1 };
    // positive control: without nth the two have one key, so one path
    expect(symKey(t0)).toBe(symKey({ ...t1, nth: undefined }));
    expect(symKey(t0)).not.toBe(symKey(t1));
    const answers = new Map([
      [answerKey("in", user), ans([])],
      [answerKey("out", user), ans([e(t0), e(t1)])],
      [answerKey("in", t0), ans([e(user)])],
      [answerKey("in", t1), ans([e(node("second_user", "x.py", 16))])],
    ]);
    const vs = build(centre("calls", user), answers);
    const right = vs.filter((x) => x.side === "out");
    expect(new Set(right.map((x) => x.path)).size).toBe(2);
    // each is asked and answered on its own
    let v = centre("calls", t0);
    expect(names(build(v, answers)).slice(0, 2)).toEqual(["twice", "first_user"]);
    v = centre("calls", t1);
    expect(names(build(v, answers)).slice(0, 2)).toEqual(["twice", "second_user"]);
  });

  it("the state line gives the reason of the answer that can be short", () => {
    const short = ans([], { state: "provisional", reason: ".svelte 안의 사용처는 빠집니다" });
    expect(stateLine([ans([]), short], false)).toBe("확정 아님 — .svelte 안의 사용처는 빠집니다");
    expect(stateLine([ans([], { state: "provisional" })], false)).toBe("확정 아님 — 이 언어 서버는 색인이 끝났는지 알리지 않습니다");
    expect(stateLine([ans([]), undefined], false)).toBe("");
    expect(stateLine([short, ans([], { state: "counting" })], false)).toBe("색인 중");
  });

  it("reveal moves the picture only as far as needed, the chosen node first", () => {
    const box = (x0: number, y0: number): Box => ({ x0, x1: x0 + NODE_W, y0, y1: y0 + NODE_H });
    const t = { tx: 500, ty: 100, k: 1 };
    // already visible: no move
    expect(reveal(1000, 300, t, [box(-100, 0)], box(0, 0))).toEqual({ tx: 500, ty: 100 });
    // the chosen node off the left edge: brought to the margin, zoom kept
    const r = reveal(1000, 300, t, [], box(-800, 0));
    expect(r.tx + -800).toBe(24);
    expect(r.ty).toBe(100);
    // too much to show at once: the chosen node is shown
    const many = Array.from({ length: 20 }, (_, i) => box(-300, i * 50));
    const r2 = reveal(1000, 300, t, many, box(-300, 900));
    expect(900 + r2.ty).toBeGreaterThanOrEqual(24);
    expect(900 + NODE_H + r2.ty).toBeLessThanOrEqual(276);
    // zoomed: boxes are scaled before they are fitted
    const r3 = reveal(1000, 300, { tx: 0, ty: 0, k: 0.5 }, [], box(2000, 0));
    expect((2000 + NODE_W) * 0.5 + r3.tx).toBe(976);
  });
});

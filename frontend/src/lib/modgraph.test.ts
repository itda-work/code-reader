import { describe, expect, it } from "vitest";
import type { Location, ModAnswer, ModEdge, RelAnswer } from "./bridge/types";
import { answerKey, build, centre, needed, overlaps, layout, select, sideNote, stateLine, toggle, type GraphView } from "./graph";
import { History } from "./history";
import { dirOf, fileNode, folderLang, folderNode, toRel } from "./modgraph";

const server = { lang: "rust" as const, server: "fake", state: "ready" as const, restarts: 0, gen: 1 };
const site = (path: string, line: number): Location => ({ path, start: { line, col: 4 }, end: { line, col: 6 } });
const edge = (from: string, to: string, ...lines: number[]): ModEdge => ({ from, to: { path: to }, sites: lines.map((l) => site(from, l)) });
const out = (from: string, name: string, outside: string, line: number): ModEdge => ({ from, to: { outside, name }, sites: [site(from, line)] });
const mod = (path: string, edges: ModEdge[], extra: Partial<ModAnswer> = {}): ModAnswer => ({
  state: "final", server, lang: "rust", path, dir: false, files: [path], edges, outside: edges.filter((e) => e.to.outside).length, seen: 9, total: 9, asked: 0, ...extra,
});

/** A made-up repository: file -> files it imports. */
const imports: Record<string, string[]> = {
  "src/lib.rs": [],
  "src/a/x.rs": ["src/a/y.rs", "src/b/p.rs", "src/b/q.rs"],
  "src/a/y.rs": ["src/b/p.rs"],
  "src/b/p.rs": ["src/c.rs"],
  "src/b/q.rs": ["src/c.rs", "src/b/p.rs"],
  "src/c.rs": [],
};
const files = Object.keys(imports);

/** What the core answers for a file or a folder (the files directly in it). */
function core(path: string, side: "in" | "out", dir: boolean): ModAnswer {
  const mine = dir ? files.filter((f) => dirOf(f) === path) : [path];
  const edges: ModEdge[] = [];
  for (const [from, tos] of Object.entries(imports)) {
    tos.forEach((to, i) => {
      if ((side === "out" && mine.includes(from)) || (side === "in" && mine.includes(to))) edges.push(edge(from, to, i + 1));
    });
  }
  if (side === "out" && mine.includes("src/c.rs")) edges.push(out("src/c.rs", "collections", "~/rust/std/collections/mod.rs", 7));
  return mod(path, edges, { dir, files: mine });
}

function fill(v: GraphView, answers: Map<string, RelAnswer>) {
  for (let i = 0; i < 50; i++) {
    const want = needed(v, answers);
    if (!want.length) return;
    for (const [side, n] of want) answers.set(answerKey(side, n), toRel(core(n.location.path!, side, n.kind === "folder"), side, n));
  }
}

const names = (v: GraphView, answers: Map<string, RelAnswer>) =>
  build(v, answers).map((x) => (x.side ?? "·") + " " + (x.node ? x.node.name + (x.sites && x.sites.length > 1 ? " ×" + x.sites.length : "") : x.type + ":" + (x.count ?? x.note)));

describe("module picture", () => {
  it("files: the files at the other end, outside folded", () => {
    const answers = new Map<string, RelAnswer>();
    const v = centre("modules", fileNode("src/b/p.rs"), { group: false, lang: "rust" });
    fill(v, answers);
    expect(names(v, answers)).toEqual(["· p.rs", "in x.rs", "in y.rs", "in q.rs", "out c.rs"]);
    const c = centre("modules", fileNode("src/c.rs"), { group: false, lang: "rust" });
    fill(c, answers);
    expect(names(c, answers)).toEqual(["· c.rs", "in p.rs", "in q.rs", "out outside:1"]);
    // the nodes say where they are
    const nodes = build(c, answers);
    expect(nodes[1].node?.container).toBe("src/b");
    expect(nodes[0].node?.container).toBe("src");
  });

  it("grouped by folder: edges of the files taken together, counts summed, a folder's own relations left out", () => {
    const a = toRel(core("src/a", "out", true), "out", folderNode("src/a"));
    // x.rs -> p.rs, q.rs and y.rs -> p.rs: three places into src/b; x.rs -> y.rs is inside src/a
    expect(a.edges.map((e) => [e.node.name, e.sites?.length])).toEqual([["b/", 3]]);
    const b = toRel(core("src/b", "out", true), "out", folderNode("src/b"));
    // p.rs -> c.rs and q.rs -> c.rs: two places into src; q.rs -> p.rs is inside src/b
    expect(b.edges.map((e) => [e.node.name, e.node.location.path, e.sites?.length])).toEqual([["src/", "src", 2]]);
    const bin = toRel(core("src/b", "in", true), "in", folderNode("src/b"));
    expect(bin.edges.map((e) => [e.node.name, e.sites?.length])).toEqual([["a/", 3]]);
    // the places of an edge are those of the files' edges, each once
    expect(a.edges[0].sites?.map((s) => `${s.path}:${s.start.line}`)).toEqual(["src/a/x.rs:2", "src/a/x.rs:3", "src/a/y.rs:1"]);
    // positive control: without leaving out the folder's own relations, b would point at itself
    const all = core("src/b", "out", true).edges.filter((e) => e.to.path && dirOf(e.to.path) === "src/b");
    expect(all.length).toBe(1);
  });

  it("grouped: a picture to both sides, outside modules merged by place", () => {
    const answers = new Map<string, RelAnswer>();
    const v = centre("modules", folderNode("src/b"), { group: true, lang: "rust" });
    fill(v, answers);
    expect(names(v, answers)).toEqual(["· b/", "in a/ ×3", "out src/ ×2"]);
    const s = centre("modules", folderNode("src"), { group: true, lang: "rust" });
    fill(s, answers);
    expect(names(s, answers)).toEqual(["· src/", "in b/ ×2", "out outside:1"]);
    const vs = build(toggle(s, build(s, answers)[1].path), answers);
    layout(vs);
    expect(overlaps(vs)).toBeNull();
  });

  it("while the index collects, the left side says how far and draws nothing", () => {
    const partial = toRel(mod("src/c.rs", [], { state: "collecting", seen: 3, total: 6 }), "in", fileNode("src/c.rs"));
    expect(sideNote(partial, "modules", "in")).toBe("모으는 중 (3 / 6) — 다 보면 그립니다");
    const answers = new Map<string, RelAnswer>();
    const v = centre("modules", fileNode("src/c.rs"), { group: false, lang: "rust" });
    answers.set(answerKey("in", v.root), partial);
    answers.set(answerKey("out", v.root), toRel(core("src/c.rs", "out", false), "out", v.root));
    const vs = build(v, answers);
    expect(vs.filter((x) => x.side === "in").map((x) => x.type)).toEqual(["note"]);
    expect(stateLine([...answers.values()], false)).toBe("모으는 중 (3 / 6)");
    // positive control: the half-made index's turned-around edges, drawn as they are, miss importers
    const half = mod("src/c.rs", [edge("src/b/p.rs", "src/c.rs", 1)]);
    const full = core("src/c.rs", "in", false);
    expect(toRel(half, "in", v.root).edges.length).toBeLessThan(toRel(full, "in", v.root).edges.length);
  });

  it("a gone file has no middle", () => {
    const a = toRel(mod("src/c.rs", [], { gone: true }), "in", fileNode("src/c.rs"));
    expect(a.root).toBeUndefined();
    expect(a.gone).toBe(true);
  });

  it("back/forward keeps file and folder pictures, grouped or not", () => {
    const h = new History();
    h.visit({ path: "src/b/p.rs", line: 1 });
    const answers = new Map<string, RelAnswer>();
    const v0 = centre("modules", fileNode("src/b/p.rs"), { group: false, lang: "rust" });
    fill(v0, answers);
    h.setGraph(v0, { line: 1, col: 0 });
    // step 1: choose x.rs (the code opens it)
    const xPath = build(v0, answers).find((n) => n.node?.name === "x.rs")!.path;
    const v1 = select(v0, xPath);
    h.jump({ path: "src/a/x.rs", line: 1, target: 1, col: 0, graph: v1 }, 1, v1);
    // step 2: group by folder, the code stays
    const v2 = centre("modules", folderNode("src/a"), { group: true, lang: "rust" });
    h.jump({ path: "src/a/x.rs", line: 1, target: 1, col: 0, graph: v2 }, 1, v1);
    // step 3: a folder node in the middle (two clicks), the code stays
    fill(v2, answers);
    const v3 = centre("modules", folderNode("src/b"), { group: true, lang: "rust" });
    h.jump({ path: "src/a/x.rs", line: 1, target: 1, col: 0, graph: v3 }, 1, v2);
    expect(h.back()?.graph?.root.name).toBe("a/");
    const back1 = h.back()!;
    expect(back1.graph?.group).toBe(false);
    expect(back1.graph?.selected).toBe(xPath);
    expect(back1.path).toBe("src/a/x.rs");
    const back0 = h.back()!;
    expect(back0.path).toBe("src/b/p.rs");
    expect(back0.graph?.root.name).toBe("p.rs");
    expect(h.forward()?.graph?.selected).toBe(xPath);
    expect(h.forward()?.graph?.group).toBe(true);
    expect(h.forward()?.graph?.root.location.path).toBe("src/b");
  });

  it("the language of a folder", () => {
    const fs = ["pkg/a.py", "pkg/b.py", "pkg/c.rs", "top/x/y.rs", "README.md"];
    const lang = (p: string) => (p.endsWith(".rs") ? "rust" : p.endsWith(".py") ? "python" : "");
    expect(folderLang(fs, "pkg", lang)).toBe("python");
    expect(folderLang(fs, "top", lang)).toBe("rust");
    expect(folderLang(fs, "none", lang)).toBe("");
  });
});

describe("module picture: the words of an empty side", () => {
  const empty = toRel(mod("src/c.rs", []), "out", fileNode("src/c.rs"));
  it("say which way, file or folder", () => {
    expect(sideNote(empty, "modules", "in")).toBe("이 파일을 가져오는 파일을 찾지 못함");
    expect(sideNote(empty, "modules", "out")).toBe("이 파일이 가져오는 모듈을 찾지 못함");
    expect(sideNote(empty, "modules", "in", true)).toBe("이 폴더를 가져오는 파일을 찾지 못함");
    expect(sideNote(empty, "modules", "out", true)).toBe("이 폴더가 가져오는 모듈을 찾지 못함");
    // calls and types keep theirs
    expect(sideNote(empty, "calls", "in")).toBe("언어 서버가 찾은 부르는 곳 없음");
  });
});

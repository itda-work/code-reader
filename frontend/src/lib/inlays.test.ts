import { describe, expect, it } from "vitest";
import type { CountAnswer, HintAnswer, Location, MarkAnswer, Position, SymbolItem } from "./bridge/types";
import { BLOCK, declsIn, fnv32a, lineOf, OverlayController, previewParts, stillThere, symbolPath, type Shown } from "./inlays";

const loc = (sl: number, sc: number, el: number): Location => ({ path: "a.rs", start: { line: sl, col: sc }, end: { line: el, col: 0 } });
const sym = (name: string, kind: string, sl: number, el: number, children?: SymbolItem[]): SymbolItem =>
  ({ name, kind, location: loc(sl, 4, el), children });

const outline: SymbolItem[] = [
  sym("LIMIT", "constant", 1, 1),
  sym("Point", "struct", 3, 6, [sym("x", "field", 4, 4), sym("y", "field", 5, 5)]),
  sym("impl Shape for Square", "object", 8, 20, [sym("area", "method", 9, 12, [sym("inner", "variable", 10, 10)]), sym("name", "method", 14, 19)]),
  sym("Shape", "interface", 22, 25),
  sym("main", "function", 27, 40),
];

describe("declsIn", () => {
  it("keeps functions, methods and types on the lines asked", () => {
    expect(declsIn(outline, 1, 100).map((p) => p.line)).toEqual([3, 9, 14, 22, 27]);
    expect(declsIn(outline, 9, 22).map((p) => p.line)).toEqual([9, 14, 22]);
    expect(declsIn(outline, 4, 8)).toEqual([]);
  });
});

describe("symbolPath", () => {
  it("is the chain of symbols holding the line", () => {
    expect(symbolPath(outline, 11).map((s) => s.name)).toEqual(["impl Shape for Square", "area"]);
    expect(symbolPath(outline, 13).map((s) => s.name)).toEqual(["impl Shape for Square"]);
    expect(symbolPath(outline, 2)).toEqual([]);
  });
});

/** A fake core that answers when told to. */
function fakeAsker() {
  const waiting: (() => void)[] = [];
  const log: string[] = [];
  let state: "final" | "counting" = "final";
  const asker = {
    useCounts(_p: string, at: Position[]): Promise<CountAnswer> {
      log.push("counts " + at.map((p) => p.line).join(","));
      const s = state;
      return new Promise((res) => waiting.push(() => res({ server: {} as any, asked: at.length, counts: at.map((p) => ({ ...p, state: s, count: s === "final" ? p.line : 0 })) })));
    },
    inlayTypes(_p: string, from: number, to: number): Promise<HintAnswer> {
      log.push(`hints ${from}-${to}`);
      return new Promise((res) => waiting.push(() => res({ state, server: {} as any, hints: [{ line: from, col: 1, label: "u8" }] })));
    },
    semantic(): Promise<MarkAnswer> {
      log.push("marks");
      return new Promise((res) => waiting.push(() => res({ state, server: {} as any, marks: [{ line: 1, col: 0, len: 1, look: "self" }] })));
    },
  };
  const flush = async () => {
    while (waiting.length) waiting.shift()!();
    await new Promise((r) => setTimeout(r, 0));
  };
  return { asker, log, flush, setState: (s: "final" | "counting") => (state = s) };
}

const all = { counts: true, types: true, marks: true };

describe("OverlayController", () => {
  it("asks only for what is on screen, once", async () => {
    const f = fakeAsker();
    let shown: Shown | null = null;
    const c = new OverlayController(f.asker, (s) => (shown = s));
    c.setFile("a.rs");
    c.visible(1, 30, declsIn(outline, 1, 30), all);
    await f.flush();
    expect(f.log).toEqual(["counts 3,9,14,22,27", `hints 1-${BLOCK}`, "marks"]);
    expect([...shown!.counts.entries()]).toEqual([["3:4", 3], ["9:4", 9], ["14:4", 14], ["22:4", 22], ["27:4", 27]]);
    // the same screen again: nothing asked
    c.visible(1, 30, declsIn(outline, 1, 30), all);
    await f.flush();
    expect(f.log.length).toBe(3);
    // scrolled into the next block: only that block
    c.visible(40, 60, declsIn(outline, 40, 60), all);
    await f.flush();
    expect(f.log.slice(3)).toEqual([`hints ${BLOCK + 1}-${2 * BLOCK}`]);
    expect(c.asked).toEqual({ counts: 1, countPlaces: 5, hints: 2, marks: 1 });
  });

  it("does not remember answers that are not final, and hides them", async () => {
    const f = fakeAsker();
    let shown: Shown | null = null;
    const c = new OverlayController(f.asker, (s) => (shown = s));
    c.setFile("a.rs");
    f.setState("counting");
    c.visible(1, 30, declsIn(outline, 1, 30), all);
    await f.flush();
    expect(shown!.counts.size).toBe(0);
    expect(shown!.hints.length).toBe(0);
    f.setState("final");
    c.visible(1, 30, declsIn(outline, 1, 30), all);
    await f.flush();
    expect(f.log.length).toBe(6); // asked again
    expect(shown!.counts.size).toBe(5);
  });

  it("drops an answer that comes after forget() or for another file", async () => {
    const f = fakeAsker();
    let shown: Shown | null = null;
    const c = new OverlayController(f.asker, (s) => (shown = s));
    c.setFile("a.rs");
    c.visible(1, 30, declsIn(outline, 1, 30), all);
    c.forget(); // disk changed while the answers were on their way
    await f.flush();
    expect(shown!.counts.size).toBe(0);
    c.visible(1, 30, declsIn(outline, 1, 30), all);
    c.setFile("b.rs");
    await f.flush();
    expect(shown!.counts.size).toBe(0);
    expect(shown!.marks.length).toBe(0);
    // control: without the change the same answers are used
    c.visible(1, 30, declsIn(outline, 1, 30), all);
    await f.flush();
    expect(shown!.counts.size).toBe(5);
  });

  it("0 is remembered but not shown", async () => {
    const asker = {
      useCounts: async (_p: string, at: Position[]) => ({ server: {} as any, asked: 1, counts: at.map((p) => ({ ...p, state: "final" as const, count: 0 })) }),
      inlayTypes: async () => ({ state: "final" as const, server: {} as any, hints: [] }),
      semantic: async () => ({ state: "final" as const, server: {} as any, marks: [] }),
    };
    let shown: Shown | null = null;
    let n = 0;
    const c = new OverlayController({ ...asker, useCounts: (p, at) => { n++; return asker.useCounts(p, at); } }, (s) => (shown = s));
    c.setFile("a.rs");
    await c.visible(1, 10, [{ line: 3, col: 4 }], all);
    await c.visible(1, 10, [{ line: 3, col: 4 }], all);
    expect(shown!.counts.size).toBe(0);
    expect(n).toBe(1);
  });

  it("switches leave out their questions", async () => {
    const f = fakeAsker();
    const c = new OverlayController(f.asker, () => {});
    c.setFile("a.rs");
    c.visible(1, 30, declsIn(outline, 1, 30), { counts: false, types: false, marks: true });
    await f.flush();
    expect(f.log).toEqual(["marks"]);
  });
});

describe("search results", () => {
  const content = "first\r\nsecond line\nthird 한글🦀\n";
  it("reads a line", () => {
    expect(lineOf(content, 1)).toBe("first");
    expect(lineOf(content, 3)).toBe("third 한글🦀");
    expect(lineOf(content, 9)).toBe("");
  });
  it("is stale when the line changed", () => {
    const m: Location = { path: "a", start: { line: 2, col: 0 }, end: { line: 2, col: 6 }, preview: "second line" };
    expect(stillThere(m, content)).toBe(true);
    expect(stillThere(m, "first\nsecond line changed\n")).toBe(false);
    expect(stillThere(m, "inserted\nfirst\nsecond line\n")).toBe(false);
  });
  it("hashes like the core (FNV-1a 32 over UTF-8)", () => {
    // values from internal/search fnv32a (Go): "" and "a" are the standard FNV-1a vectors
    expect(fnv32a("")).toBe(2166136261);
    expect(fnv32a("a")).toBe(0xe40c292c);
    expect(fnv32a("foobar")).toBe(0xbf9cf968);
  });
  it("compares a long line as a whole, also where the preview left it out", () => {
    const line = "a".repeat(5000) + "needle" + "b".repeat(5000);
    const m: Location = { path: "a", start: { line: 2, col: 5000 }, end: { line: 2, col: 5006 }, preview: "…" + "a".repeat(80) + "needle" + "b".repeat(214) + "…", previewCol: 4920, lineHash: fnv32a(line) };
    expect(stillThere(m, "x\n" + line + "\r\n")).toBe(true);
    // a change far from the preview
    expect(stillThere(m, "x\n" + "c" + line.slice(1) + "\n")).toBe(false);
    expect(stillThere(m, "x\n" + line + "z\n")).toBe(false);
  });
  it("finds the found part in a cut preview", () => {
    const m: Location = { path: "a", start: { line: 2, col: 5000 }, end: { line: 2, col: 5006 }, preview: "…" + "a".repeat(80) + "needle" + "b".repeat(214) + "…", previewCol: 4920 };
    const p = previewParts(m)!;
    expect(p[1]).toBe("needle");
    expect(p[0]).toBe("…" + "a".repeat(80));
    // an uncut line
    expect(previewParts({ path: "a", start: { line: 1, col: 4 }, end: { line: 1, col: 10 }, preview: "  a needle here" })).toEqual(["  a ", "needle", " here"]);
    // a match running past the cut: emphasised up to the ellipsis
    const q = previewParts({ ...m, end: { line: 2, col: 9999 } })!;
    expect(q[2]).toBe("…");
  });
});

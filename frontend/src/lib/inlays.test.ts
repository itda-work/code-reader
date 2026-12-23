import { describe, expect, it } from "vitest";
import type { AuthorAnswer, CountAnswer, Decl, HintAnswer, Location, MarkAnswer, Position, SymbolItem } from "./bridge/types";
import { AuthorController, BLOCK, declRanges, declsIn, fnv32a, lineOf, OverlayController, previewParts, stillThere, symbolPath, type Shown } from "./inlays";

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

describe("functions held in a const (JavaScript, Svelte)", () => {
  const lines = [
    "const plain = () => 1;", "export const held = async (a: number): Promise<number> => {", "const word = function () {", "const one = x => x;", "const gen = <T,>(x: T) => x;",
    "const n = list.filter((x) => x > 1).length;", "const limit = 5;", "const wrapped = memo((p) => p);", "  private onKey = (e: KeyboardEvent) => {", "let sum = (a + b) * 2;",
    "const $on = $derived((x) => x);",
  ];
  const name = (l: string) => /(?:const|let|private) ([\w$]+)/.exec(l)!;
  const syms = lines.map((l, i): SymbolItem => {
    const m = name(l), col = m.index + m[0].length - m[1].length;
    return { name: m[1], kind: l.includes("private") ? "property" : i % 2 ? "variable" : "constant", location: { path: "a.ts", start: { line: i + 1, col }, end: { line: i + 1, col: l.length } } };
  });
  const textOf = (n: number) => lines[n - 1] ?? "";
  it("counts those, not values that have an arrow in them", () => {
    const got = declsIn(syms, 1, 99, textOf).map((p) => syms[p.line - 1].name);
    expect(got).toEqual(["plain", "held", "word", "one", "gen", "onKey"]);
    expect(declRanges(syms, textOf).map((d) => d.line)).toEqual([1, 2, 3, 4, 5, 9]);
  });
  it("not a function without a name, but what is in it", () => {
    const inside: SymbolItem = { ...syms[0], name: "plain", kind: "function" };
    const outer = ["map() callback", "<function>"].map((n): SymbolItem => ({ ...syms[1], name: n, kind: "function", children: [inside] }));
    expect(declsIn(outer, 1, 99, textOf).map((p) => p.line)).toEqual([1, 1]);
    expect(declRanges(outer, textOf).map((d) => d.line)).toEqual([1, 1]);
  });
  it("only where the text is given", () => {
    expect(declsIn(syms, 1, 99)).toEqual([]);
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

  it("shows a count that can be short with its reason, asks for it again, and never shows 0", async () => {
    const answers: CountAnswer["counts"][] = [
      [{ line: 3, col: 4, state: "provisional", count: 2, reason: "여기는 빠집니다" }, { line: 9, col: 4, state: "provisional", count: 0, reason: "여기는 빠집니다" }, { line: 14, col: 4, state: "final", count: 1 }],
      [{ line: 3, col: 4, state: "provisional", count: 5 }, { line: 9, col: 4, state: "final", count: 7 }],
      [{ line: 3, col: 4, state: "final", count: 6 }],
    ];
    const asked: number[][] = [];
    let shown: Shown | null = null;
    const c = new OverlayController({
      useCounts: async (_p: string, at: Position[]) => (asked.push(at.map((p) => p.line)), { server: {} as any, asked: 0, counts: answers.shift()! }),
      inlayTypes: async () => ({ state: "final" as const, server: {} as any, hints: [] }),
      semantic: async () => ({ state: "final" as const, server: {} as any, marks: [] }),
    }, (s) => (shown = s));
    c.setFile("a.ts");
    const at = [3, 9, 14].map((line) => ({ line, col: 4 }));
    const look = async () => {
      await c.visible(1, 20, at, all);
      return [[...shown!.counts], [...shown!.short]];
    };
    expect(await look()).toEqual([[["3:4", 2], ["14:4", 1]], [["3:4", "여기는 빠집니다"]]]);
    expect(await look()).toEqual([[["3:4", 5], ["9:4", 7], ["14:4", 1]], [["3:4", "이 언어 서버는 색인이 끝났는지 알리지 않습니다"]]]);
    expect(await look()).toEqual([[["3:4", 6], ["9:4", 7], ["14:4", 1]], []]);
    expect(asked).toEqual([[3, 9, 14], [3, 9], [3]]);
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

describe("declRanges", () => {
  it("gives every counted declaration with its last line", () => {
    expect(declRanges(outline).map((d) => [d.line, d.end])).toEqual([[3, 5], [9, 11], [14, 18], [22, 24], [27, 39]]); // ends at column 0
    const s = sym("f", "function", 2, 4);
    s.location.end.col = 1;
    expect(declRanges([s])).toEqual([{ line: 2, col: 4, end: 4 }]);
  });
});

describe("AuthorController", () => {
  const decls: Decl[] = [{ line: 1, col: 3, end: 2 }];
  /** Questions wait until answered by hand, in any order. */
  function setup() {
    const waiting: { path: string; hash: string; answer: (name: string, over?: Partial<AuthorAnswer>) => void; fail: () => void }[] = [];
    const drawn: string[] = [];
    const notes: string[] = [];
    const c = new AuthorController({
      lastAuthors: (path, hash) => new Promise<AuthorAnswer>((res, rej) => waiting.push({
        path, hash, fail: () => rej(new Error("x")),
        answer: (name, over) => res({ state: "final", hash, items: [{ line: 1, col: 3, name }], ...over }),
      })),
    }, (items, note) => { drawn.push(items.map((i) => i.name).join()); notes.push(note); });
    const tick = () => new Promise((r) => setTimeout(r, 0));
    return { c, waiting, drawn, notes, tick, last: () => drawn[drawn.length - 1] };
  }

  it("drops an answer for another file, for other content, and for an earlier HEAD", async () => {
    const t = setup();
    t.c.setText("a.rs", "h1");
    t.c.ask(decls);
    t.waiting[0].answer("Ann");
    await t.tick();
    expect(t.last()).toBe("Ann"); // control: in time, it is used
    t.c.ask(decls);
    t.c.setText("b.rs", "h2");
    t.waiting[1].answer("Late");
    await t.tick();
    expect(t.last()).toBe("");
    t.c.ask(decls);
    t.c.setText("b.rs", "h3");
    t.waiting[2].answer("Late");
    await t.tick();
    expect(t.last()).toBe("");
    // HEAD moved: asked again; the first answer comes after the second
    t.c.ask(decls);
    t.c.ask(decls);
    t.waiting[4].answer("New");
    await t.tick();
    t.waiting[3].answer("Old");
    await t.tick();
    expect(t.last()).toBe("New");
    expect(t.drawn.includes("Late") || t.drawn.includes("Old")).toBe(false);
  });

  it("keeps the names while HEAD's answer is on its way, and drops them with forget()", async () => {
    const t = setup();
    t.c.setText("a.rs", "h1");
    t.c.ask(decls);
    t.waiting[0].answer("Ann");
    await t.tick();
    const n = t.drawn.length;
    t.c.ask(decls);
    await t.tick();
    expect(t.drawn.length).toBe(n);
    t.c.forget();
    expect(t.last()).toBe("");
    t.waiting[1].answer("Late");
    await t.tick();
    expect(t.last()).toBe("");
  });

  it("says why only when history could not be read", async () => {
    const t = setup();
    t.c.setText("a.rs", "h1");
    for (const state of ["none", "untrusted", "stale", "canceled"] as const) {
      t.c.ask(decls);
      t.waiting[t.waiting.length - 1].answer("x", { state, reason: "까닭" });
      await t.tick();
      expect([t.last(), t.notes[t.notes.length - 1]]).toEqual(["", ""]);
    }
    t.c.ask(decls);
    t.waiting[t.waiting.length - 1].answer("x", { state: "failed", reason: "까닭" });
    await t.tick();
    expect([t.last(), t.notes[t.notes.length - 1]]).toEqual(["", "까닭"]);
    t.c.ask(decls);
    t.waiting[t.waiting.length - 1].fail();
    await t.tick();
    expect(t.notes[t.notes.length - 1]).not.toBe("");
  });

  it("asks nothing without a file", () => {
    const t = setup();
    t.c.ask(decls);
    expect(t.c.asked).toBe(0);
  });

  it("is not waited for by the counts", async () => {
    const f = fakeAsker();
    const t = setup();
    let shown: Shown | null = null;
    const o = new OverlayController(f.asker, (s) => (shown = s));
    o.setFile("a.rs");
    t.c.setText("a.rs", "h1");
    t.c.ask(decls); // never answered
    o.visible(1, 30, declsIn(outline, 1, 30), all);
    await f.flush();
    expect(shown!.counts.size).toBe(5);
    expect(t.last()).toBe("");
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

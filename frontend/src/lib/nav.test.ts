import { describe, expect, it } from "vitest";
import type { Answer, Location, SymbolItem } from "./bridge/types";
import { folderLang } from "./modgraph";
import {
  answerNote, canOpen, currentSymbol, flatOrder, flattenOutline, groupByFile, isAt, isOutside, LANGS, langOf, noPicture, PICTURED, picturedLang,
  placeOf, whyShort, wordAtText,
} from "./nav";

const loc = (path: string | undefined, line: number, col = 0, outside?: string): Location => ({
  path, outside, start: { line, col }, end: { line, col: col + 3 },
});

describe("groupByFile", () => {
  it("groups by file, inside first, order kept", () => {
    const g = groupByFile([loc("b.rs", 3), loc(undefined, 1, 0, "~/x.rs"), loc("a.rs", 9), loc("b.rs", 7)]);
    expect(g.map((x) => [x.path, x.outside, x.items.length])).toEqual([
      ["b.rs", false, 2], ["a.rs", false, 1], ["~/x.rs", true, 1],
    ]);
    expect(flatOrder(g).map((l) => l.start.line)).toEqual([3, 7, 9, 1]);
  });
});

describe("outline", () => {
  const sym = (name: string, s: number, e: number, children: SymbolItem[] = []): SymbolItem => ({
    name, kind: "function", location: { path: "a.rs", start: { line: s, col: 0 }, end: { line: e, col: 1 } }, children,
  });
  const tree = [sym("A", 1, 10, [sym("m1", 2, 4), sym("m2", 6, 9)]), sym("f", 12, 12)];
  const flat = flattenOutline(tree);
  it("flattens with depth", () => {
    expect(flat.map((f) => `${f.depth}${f.sym.name}`)).toEqual(["0A", "1m1", "1m2", "0f"]);
  });
  it("finds the deepest symbol holding the line", () => {
    expect(currentSymbol(flat, 7)).toBe(2);
    expect(currentSymbol(flat, 5)).toBe(0);
    expect(currentSymbol(flat, 12)).toBe(3);
    expect(currentSymbol(flat, 11)).toBe(-1);
  });
});

describe("misc", () => {
  it("langOf", () => {
    expect([langOf("a/b.rs"), langOf("x.PY"), langOf("t.pyi"), langOf("r.md")]).toEqual(["rust", "python", "python", ""]);
  });
  it("langOf: every ending of every language", () => {
    const of = (list: string) => [...new Set(list.split(" ").map((x) => langOf(`src/a.${x}`)))];
    expect(of("go GO")).toEqual(["go"]);
    expect(of("ts tsx mts cts js jsx mjs cjs d.ts TS")).toEqual(["typescript"]);
    expect(of("svelte")).toEqual(["svelte"]);
    expect(of("json css html vue mod go.txt tsv jsonl ctsx mjsx rst")).toEqual([""]);
    expect(["go", "ts", "Makefile", ""].map(langOf)).toEqual(["", "", "", ""]);
  });
  it("LANGS: a note for every list, and words for a picture that is not there", () => {
    for (const w of Object.values(LANGS)) expect(w.label && w.uses && w.calls).toBeTruthy();
    expect(noPicture("rust", "modules") + noPicture("python", "types") + noPicture("go", "types")).toBe("");
    expect(noPicture("go", "modules")).toBe("Go의 모듈 그림은 아직 없습니다.");
    expect(noPicture("svelte", "types")).toBe("Svelte의 타입 그림은 아직 없습니다.");
    expect(noPicture("", "types")).not.toBe("");
  });
  it("a folder of several languages shows the picture there is", () => {
    const files = ["a.ts", "b.ts", "c.svelte", "core/x.go", "core/y.rs"];
    expect(folderLang(files, ".", langOf)).toBe("typescript"); // control: the most files, and no picture
    expect(folderLang(files, ".", picturedLang)).toBe("rust");
    expect(folderLang(["a.ts"], ".", picturedLang)).toBe("");
    expect(PICTURED).toBe("Rust, Python");
  });
  it("places outside: named only, or to be opened", () => {
    const named = loc(undefined, 4, 7, "~/x/lib.rs");
    const source = { path: "/home/x/lib.rs", label: "x 1.0.0", rel: "lib.rs", lang: "rust" };
    const open = { ...named, source };
    expect([loc("a.rs", 1), named, open].map(placeOf)).toEqual(["a.rs", "", "/home/x/lib.rs"]);
    expect([loc("a.rs", 1), named, open].map(canOpen)).toEqual([true, false, true]);
    expect(["a.rs", "", "/home/x/lib.rs"].map(isOutside)).toEqual([false, false, true]);
    expect([isAt(open, "/home/x/lib.rs", 4, 8), isAt(named, "", 4, 8), isAt(open, "lib.rs", 4, 8)]).toEqual([true, false, false]);
    expect(groupByFile([open, loc("a.rs", 1)]).map((g) => [g.path, g.outside, g.source])).toEqual([["a.rs", false, undefined], ["~/x/lib.rs", true, source]]);
  });
  it("isAt", () => {
    const l = loc("a.rs", 4, 7);
    expect(isAt(l, "a.rs", 4, 8)).toBe(true);
    expect(isAt(l, "a.rs", 4, 11)).toBe(false);
    expect(isAt(l, "b.rs", 4, 8)).toBe(false);
  });
  it("answerNote", () => {
    const a = (state: Answer["state"], n = 0): Answer => ({ state, server: { lang: "rust", server: "x", state: "ready", restarts: 0, gen: 0 }, items: Array(n).fill(loc("a", 1)), outside: 0 });
    expect(answerNote(a("counting"), "사용처")).toMatch(/세는 중/);
    expect(answerNote(a("final", 3), "사용처")).toBe("사용처 3곳");
    expect(answerNote(a("provisional", 2), "사용처")).toMatch(/확정 아님: 이 언어 서버는/);
    expect(whyShort("")).toBe(whyShort());
    expect(answerNote({ ...a("provisional", 2), reason: ".svelte 안의 사용처는 빠집니다" }, "사용처")).toBe("사용처 2곳 (확정 아님: .svelte 안의 사용처는 빠집니다)");
  });
});

describe("wordAtText", () => {
  const text = "fn a() {}\nlet s = \"한글🦀\"; helper_2() + 1\r\nlast";
  it("finds the word after Korean and emoji (UTF-16 columns)", () => {
    const col = "let s = \"한글🦀\"; ".length; // 🦀 counts 2
    expect(wordAtText(text, 2, col, "rust")).toBe("helper_2");
    expect(wordAtText(text, 2, col + 3, "rust")).toBe("helper_2");
  });
  it("first and last lines, outside", () => {
    expect(wordAtText(text, 1, 3, "rust")).toBe("a");
    expect(wordAtText(text, 3, 4, "rust")).toBe("last");
    expect(wordAtText(text, 9, 0, "rust")).toBe("");
  });
  it("a $ is part of a name in JavaScript only", () => {
    const line = "let n = $state(0), {$a}";
    for (const col of [8, 9, 14]) expect(wordAtText(line, 1, col, "svelte")).toBe("$state");
    expect(wordAtText(line, 1, 20, "typescript")).toBe("$a");
    expect(wordAtText("($x:expr) => { $x }", 1, 2, "rust")).toBe("x"); // the $ of a macro is not
  });
});

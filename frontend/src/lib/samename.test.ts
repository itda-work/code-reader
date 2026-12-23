import { javascript } from "@codemirror/lang-javascript";
import { rust } from "@codemirror/lang-rust";
import { ensureSyntaxTree } from "@codemirror/language";
import { EditorState, type Extension, Text } from "@codemirror/state";
import { describe, expect, it } from "vitest";
import type { HighlightAnswer } from "./bridge/types";
import { isKeyword, isKeywordAt, letterNames, LONGEST, MOST, namesText, sameWords, serverNames, wordAt } from "./samename";

const doc = (s: string) => Text.of(s.split("\n"));
const word = (s: string, pos: number, side?: -1 | 0 | 1) => wordAt(doc(s), pos, side)?.text ?? null;

describe("the word at a place", () => {
  it("is whole from any place in it, also at both ends", () => {
    for (const pos of [4, 6, 9]) expect(word("let total = 1", pos)).toBe("total");
    expect(word("a + b", 2)).toBeNull();
  });
  it("with a side: only when the character on that side is of it", () => {
    expect([word("(ab)", 1, 1), word("(ab)", 1, -1), word("(ab)", 3, 1), word("(ab)", 3, -1)]).toEqual(["ab", null, null, "ab"]);
  });
  it("reads letters of any script, also those of two units", () => {
    expect(word("let 주전자 = 1", 5)).toBe("주전자");
    expect(word("a 𝒳𝒴 b", 4)).toBe("𝒳𝒴");
  });
  it("stays on its line and gives up on one too long", () => {
    expect(word("ab\ncd", 2)).toBe("ab");
    expect(word("ab\ncd", 3)).toBe("cd");
    expect(word("x".repeat(LONGEST), 5)?.length).toBe(LONGEST);
    expect(word("x".repeat(LONGEST + 1), 5)).toBeNull();
    // and reads no more of a long line than that
    const long = doc("x".repeat(600_000)), read: number[] = [];
    const counting = { lineAt: (p: number) => long.lineAt(p), sliceString: (a: number, b: number) => (read.push(b - a), long.sliceString(a, b)) } as unknown as Text;
    expect(wordAt(counting, 300_000)).toBeNull();
    expect(read).toEqual([2 * LONGEST + 2]);
  });
});

describe("words of the language are no names", () => {
  const parsed = (doc: string, extensions: Extension) => {
    const s = EditorState.create({ doc, extensions });
    ensureSyntaxTree(s, doc.length, 5000);
    return s.update({}).state; // the state itself keeps the tree it was made with
  };
  const kw = (state: EditorState, w: string, lang: "rust" | "typescript", nth = 0) => {
    let from = -1;
    for (let i = 0; i <= nth; i++) from = state.doc.toString().indexOf(w, from + 1);
    return isKeywordAt(state, { from, to: from + w.length, text: w }, lang);
  };
  it("asks the syntax tree first: `type` and `get` can be names", () => {
    const s = parsed("type A = 1;\nconst o = { type: 1, get: 2 };\no.get;\nreturn type;", javascript({ typescript: true }));
    expect(kw(s, "type", "typescript", 0)).toBe(true);
    expect(kw(s, "type", "typescript", 1)).toBe(false);
    expect(kw(s, "get", "typescript", 0)).toBe(false);
    expect(kw(s, "get", "typescript", 1)).toBe(false);
    // the list alone does not know them apart
    expect(isKeyword("type", "typescript")).toBe(true);
  });
  it("asks at self and Self, not at return", () => {
    const s = parsed("impl A { fn f(&self) -> Self { return self.g(); } }", rust());
    expect([kw(s, "self", "rust"), kw(s, "Self", "rust"), kw(s, "return", "rust"), kw(s, "fn", "rust"), kw(s, "g", "rust")]).toEqual([false, false, true, true, false]);
  });
});

describe("the same letters", () => {
  it("whole words only, whatever letters stand beside them", () => {
    const s = "pot pots 주pot pot. _pot (pot) pot𝒳"; // the 1st, 4th and 6th
    expect(sameWords(s, "pot").map((r) => r.from)).toEqual([0, 14, 25]);
    // control: a plain search finds more
    expect(s.split("pot").length - 1).toBe(7);
  });
  it("no marks for a word that is alone, too short, a number or self", () => {
    expect(letterNames("ab cd", "ab")).toBeNull();
    expect(letterNames("a a a", "a")).toBeNull();
    expect(letterNames("12 12", "12")).toBeNull();
    expect(letterNames("self self", "self")).toBeNull();
    expect(letterNames("ab ab", "ab")?.items.length).toBe(2);
  });
  it("stops at the most that are drawn, and says so", () => {
    const m = letterNames("ab ".repeat(MOST + 1), "ab")!;
    expect([m.items.length, m.more]).toEqual([MOST, true]);
    expect(namesText(m)).toBe("같은 글자 5,000곳이 넘음 (이름만 같을 수 있음)");
    expect(letterNames("ab ".repeat(MOST), "ab")!.more).toBe(false);
  });
});

describe("the server's answer", () => {
  const hl = (line: number, kind: "read" | "write" | "text" = "read") => ({ start: { line, col: 0 }, end: { line, col: 2 }, kind });
  const a = (more: Partial<HighlightAnswer> = {}) => ({ state: "final", hash: "h", items: [hl(1, "write"), hl(2), hl(3)], truncated: false, ...more }) as HighlightAnswer;
  const offset = (line: number, col: number) => line * 10 + col;

  it("is used when it is ready and of this text", () => {
    const m = serverNames(a(), "h", offset)!;
    expect(m.items).toEqual([{ from: 10, to: 12, kind: "write" }, { from: 20, to: 22, kind: "read" }, { from: 30, to: 32, kind: "read" }]);
    expect(namesText(m)).toBe("같은 이름 3곳 (쓰기 1)");
    expect(namesText(serverNames(a({ items: [hl(1), hl(2)] }), "h", offset))).toBe("같은 이름 2곳");
  });
  it("is not used for another text, half way, or when it is empty", () => {
    expect(serverNames(a({ hash: "other" }), "h", offset)).toBeNull();
    expect(serverNames(a({ state: "indexing" as never }), "h", offset)).toBeNull();
    expect(serverNames(a({ items: [] }), "h", offset)).toBeNull();
    expect(serverNames(null, "h", offset)).toBeNull();
  });
  it("letters never speak of the same name", () => {
    expect(namesText(letterNames("ab ab", "ab"))).not.toContain("같은 이름");
    expect(namesText(null)).toBe("");
  });
});

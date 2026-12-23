import { matchBrackets } from "@codemirror/language";
import { rust } from "@codemirror/lang-rust";
import { EditorState } from "@codemirror/state";
import type { DecorationSet } from "@codemirror/view";
import { describe, expect, it } from "vitest";
import type { Problem } from "../bridge/types";
import { nameField, placeProblem, problemField, problemLines, problemsAt, readingMarks, renderMatch, setNames, setProblems } from "./marks";

const text = "let a = MAX;   \n\nfn f() {\n  x\n}\nend";
const state = EditorState.create({ doc: text, extensions: [rust(), readingMarks] });
const p = (l1: number, c1: number, l2: number, c2: number, more: Partial<Problem> = {}): Problem =>
  ({ path: "a.rs", start: { line: l1, col: c1 }, end: { line: l2, col: c2 }, severity: "error", message: "m", ...more });
const drawn = (d: DecorationSet) => {
  const out: [string, string][] = [];
  d.between(0, 1e9, (from, to, v) => void out.push([text.slice(from, to), v.spec.class]));
  return out;
};

describe("where an error is drawn", () => {
  const under = (x: Problem) => {
    const r = placeProblem(state, x);
    return text.slice(r.from, r.to);
  };
  it("on its place, over many lines on the first, never over the line's end", () => {
    expect(under(p(1, 8, 1, 11))).toBe("MAX");
    expect(under(p(3, 0, 5, 1))).toBe("fn f() {");
    expect(under(p(1, 8, 2, 0))).toBe("MAX;"); // not the blanks at the end
    expect(under(p(1, 8, 1, 900))).toBe("MAX;   ");
  });
  it("without a width it takes one character, and nothing on an empty line", () => {
    expect(under(p(1, 4, 1, 4))).toBe("a");
    expect(under(p(6, 3, 6, 3))).toBe("d"); // the end of the text: the one before
    expect(under(p(2, 0, 2, 0))).toBe("");
  });
  it("a place that is not in this text does no harm", () => {
    expect(under(p(0, -5, 0, -1))).toBe("l");
    expect(under(p(999, 7, 999, 9))).toBe("d");
  });
});

describe("the marks of errors", () => {
  const module = p(1, 4, 1, 5, { missingModule: true, message: "module" }), warn = p(1, 8, 1, 11, { severity: "warning", message: "warn" });
  const s = state.update({ effects: setProblems.of([module, warn, p(1, 0, 1, 3, { message: "err" }), p(2, 0, 2, 0)]) }).state;
  it("each look has its own, and a line has the worst of its own", () => {
    expect(drawn(s.field(problemField).deco)).toEqual([["let", "cm-problem-error"], ["a", "cm-problem-module"], ["MAX", "cm-problem-warning"]]);
    expect([...problemLines(s)]).toEqual([[1, "error"], [2, "error"]]);
    expect([...problemLines(state.update({ effects: setProblems.of([module, warn]) }).state)]).toEqual([[1, "warning"]]);
  });
  it("found under the pointer's side, and at the cursor on both", () => {
    const at = (pos: number, side?: -1 | 0 | 1) => problemsAt(s, pos, side).map((i) => i.problem.message);
    expect([at(8, 1), at(8, -1), at(11, 1), at(11, -1), at(11), at(6)]).toEqual([["warn"], [], [], ["warn"], ["warn"], []]);
  });
  it("go when they are taken back and when the text is another", () => {
    expect(problemLines(s.update({ effects: setProblems.of([]) }).state).size).toBe(0);
    expect(problemLines(s.update({ changes: { from: 0, insert: "x" } }).state).size).toBe(0);
  });
});

describe("the marks of a name", () => {
  it("the server's are backgrounds by kind, letters have one of their own", () => {
    const items = [{ from: 0, to: 3, kind: "write" as const }, { from: 8, to: 11, kind: "read" as const }, { from: 4, to: 5, kind: "text" as const }, { from: 40, to: 4000, kind: "read" as const }];
    const of = (by: "server" | "letters") => drawn(state.update({ effects: setNames.of({ by, items, more: false }) }).state.field(nameField));
    expect(of("server")).toEqual([["let", "cm-name-write"], ["a", "cm-name-read"], ["MAX", "cm-name-read"]]);
    expect(new Set(of("letters").map((m) => m[1]))).toEqual(new Set(["cm-name-letters"]));
  });
});

describe("brackets", () => {
  const marks = (doc: string, pos: number) => {
    const m = matchBrackets(EditorState.create({ doc }), pos, 1);
    return m && [m.matched, renderMatch(m).map((r) => `${doc.slice(r.from, r.to)}:${r.value.spec.class}`)];
  };
  // that the view asks renderMatch, and how it is without it, is seen in the real view
  it("a pair is marked; one alone is not, and is never called wrong", () => {
    expect(marks("f(a)", 1)).toEqual([true, ["(:cm-bracket-pair", "):cm-bracket-pair"]]);
    expect(marks("f(a", 1)).toEqual([false, []]);
    expect(marks("f(a]", 1)).toEqual([false, []]);
  });
});

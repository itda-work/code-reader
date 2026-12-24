import { rust } from "@codemirror/lang-rust";
import { codeFolding, foldedRanges, foldEffect } from "@codemirror/language";
import { EditorState, type TransactionSpec } from "@codemirror/state";
import { EditorView as View, type EditorView } from "@codemirror/view";
import { beforeAll, describe, expect, it } from "vitest";
import { fakeDocument } from "../fakedom";
import { lineChanges } from "../linediff";

let ed: typeof import("./editor"), keep: typeof import("./keepTop"), doc: typeof import("./docTypeset"), target: typeof import("./target"), field: typeof import("./target").targetField;
beforeAll(async () => {
  fakeDocument();
  ed = await import("./editor");
  keep = await import("./keepTop");
  doc = await import("./docTypeset");
  target = await import("./target");
  field = target.targetField;
});

const text = "/// 하나\nfn a() {\n    1\n}\n\n/// 둘\nfn b() {\n    2\n}\n";
/** Of a view only what showLines asks for: its state. */
function made() {
  const v = {
    state: EditorState.create({ doc: text, extensions: [rust(), field, doc.docField, codeFolding()] }),
    dispatch(t: TransactionSpec) { v.state = v.state.update(t).state; },
    requestMeasure() {},
  };
  return v as typeof v & EditorView;
}
/** The reader selects. */
const select = (anchor: number, head: number): TransactionSpec => ({ selection: { anchor, head }, userEvent: "select" });
const painted = (s: EditorState) => {
  const out: string[] = [];
  s.field(field).between(0, 1e9, (a, b, d) => void out.push(d.spec.class === "cm-target" ? s.sliceDoc(a, b) : s.doc.lineAt(a).text));
  return out;
};
const typeset = (s: EditorState) => { const b = doc.blocksOf(s)!; return b.blocks.map((x) => !b.raw(x)); };
const at = (s: EditorState) => [s.selection.main.anchor, s.selection.main.head];

describe("lines that are shown without being selected", () => {
  it("are painted whole, with the caret at their head when nothing is selected", () => {
    const v = made();
    ed.showLines(v, 7, 8, { paint: true, scroll: true });
    expect([painted(v.state), at(v.state)]).toEqual([["fn b() {", "    2"], [text.indexOf("fn b"), text.indexOf("fn b")]]);
  });
  it("leave a selection as it is; a jump makes one (control)", () => {
    const v = made();
    v.dispatch(select(12, 20));
    ed.showLines(v, 7, 8, { paint: true, scroll: true });
    expect(at(v.state)).toEqual([12, 20]);
    ed.reveal(v, 0, 5);
    expect(at(v.state)).toEqual([0, 5]);
  });
  it("are painted as lines, an empty one too, under what is drawn on letters; what is selected changes nothing of it", () => {
    const v = made();
    const onLetters = () => v.state.facet(View.decorations).filter((d) => {
      let found = false;
      if (typeof d !== "function") d.between(0, 1e9, (_a, _b, x) => void (found ||= /picked/.test(x.spec.class ?? "")));
      return found;
    });
    ed.showLines(v, 4, 7, { paint: true, scroll: false });
    expect(painted(v.state)).toEqual(["}", "", "/// 둘", "fn b() {"]);
    const was = v.state.field(field);
    was.between(0, 1e9, (from, to, d) => expect([from, d.spec.class]).toEqual([to, "cm-target cm-target-only"]));
    v.dispatch(select(0, text.length));
    expect(v.state.field(field)).toBe(was);
    expect(onLetters()).toEqual([]);
    ed.reveal(v, 0, 5); // a jump marks its letters
    expect(painted(v.state)).toEqual([text.slice(0, 5)]);
  });
  it("stay with their lines when the file changes: one that is gone takes its paint along", () => {
    const v = made();
    ed.showLines(v, 7, 9, { paint: true, scroll: false });
    v.dispatch({ changes: [{ from: 0, insert: "// new\n" }, { from: text.indexOf("    2\n"), to: text.indexOf("    2\n") + 6 }] });
    expect(painted(v.state)).toEqual(["fn b() {", "}"]);
  });
  it("are followed by their ends when the file changes: a line put in above, or taken out, takes no paint", () => {
    const paintedAfter = (from: number, to: number, a: string, b: string) => {
      const v = made();
      ed.showLines(v, from, to, { paint: true, scroll: false });
      expect(text.split(a).length).toBe(2);
      ed.replaceDoc(v, text.replace(a, b)); // as the app does it: only what differs
      return painted(v.state);
    };
    expect([
      paintedAfter(8, 8, "    2\n", "    0\n    2\n"), paintedAfter(7, 7, "fn b", "// new\nfn b"), paintedAfter(7, 8, "    2\n", "    0\n    2\n"),
      paintedAfter(5, 5, "\n\n", "\n// new\n\n"), paintedAfter(8, 8, "fn b() {\n", ""), paintedAfter(8, 8, "    2\n", ""), paintedAfter(8, 8, "    2", "    22"),
    ]).toEqual([["    2"], ["fn b() {"], ["fn b() {", "    2"], [""], ["    2"], [], ["    22"]]);
  });
  it("a jump's mark goes when something else is selected, and stays at a click", () => {
    const v = made();
    ed.reveal(v, 0, 5);
    v.dispatch({ selection: { anchor: 9 } });
    expect(painted(v.state)).toEqual([text.slice(0, 5)]);
    v.dispatch(select(5, 9));
    expect(painted(v.state)).toEqual([]);
  });
  it("take the paint off when they are not to be painted", () => {
    const v = made();
    ed.showLines(v, 2, 2, { paint: true, scroll: false });
    ed.showLines(v, 3, 3, { paint: false, scroll: false });
    expect(painted(v.state)).toEqual([]);
  });
  it("are drawn as lines in a doc comment while painted, whatever is selected", () => {
    const v = made();
    const x = text.indexOf("1");
    v.dispatch(select(x, x + 1));
    expect(typeset(v.state)).toEqual([true, true]);
    ed.showLines(v, 6, 7, { paint: true, scroll: false });
    expect(typeset(v.state)).toEqual([true, false]);
    ed.showLines(v, 2, 2, { paint: true, scroll: false });
    expect(typeset(v.state)[1]).toBe(true);
  });
  it("take not even the caret when all is to stay still: a comment open for it stays open", () => {
    const v = made();
    v.dispatch({ selection: { anchor: 3 } });
    ed.showLines(v, 7, 8, { paint: true, scroll: false, still: true });
    expect([at(v.state), typeset(v.state)[0], painted(v.state).length]).toEqual([[3, 3], false, 2]);
    ed.showLines(v, 7, 8, { paint: true, scroll: false }); // control
    expect([at(v.state)[0], typeset(v.state)[0]]).toEqual([text.indexOf("fn b"), true]);
  });
  it("leave the mark of a doc comment its use: it closes the comment and opens it, and the paint stays", () => {
    const v = made(), b = text.indexOf("/// 둘");
    ed.showLines(v, 6, 7, { paint: true, scroll: false }); // the caret is in it, too
    const press = () => { v.dispatch({ effects: doc.toggleRaw.of(b) }); return typeset(v.state)[1]; };
    expect([typeset(v.state)[1], press(), press(), press(), painted(v.state).length]).toEqual([false, true, false, true, 2]);
    v.dispatch({ selection: { anchor: text.indexOf("1") } }); // a click elsewhere does not open it again
    expect(typeset(v.state)[1]).toBe(true);
    ed.showLines(v, 6, 6, { paint: true, scroll: false });
    expect(typeset(v.state)[1]).toBe(false);
  });
  it("are unfolded; a fold that begins after them stays", () => {
    const folds = (s: EditorState) => { const out: number[] = []; foldedRanges(s).between(0, 1e9, (a) => void out.push(a)); return out; };
    const v = made();
    const a = text.indexOf("fn a() {") + 8, b = text.indexOf("}", a);
    v.dispatch({ ...select(0, 2), effects: foldEffect.of({ from: a, to: b }) });
    ed.showLines(v, 2, 2, { paint: true, scroll: false });
    expect(folds(v.state)).toEqual([a]);
    ed.showLines(v, 3, 3, { paint: true, scroll: false });
    expect(folds(v.state)).toEqual([]);
  });
});

describe("a file that changed in two places at once", () => {
  const code = "// top\nfn f() {\n    one();\n    two();\n    three();\n    four();\n}\n\nfn g() {\n    5\n}\n// end\n";
  const lines = (from: number, to: number) => code.split("\n").slice(from - 1, to);
  /** Lines from..to are painted and what is between a and b is selected; then the disk has now. */
  function after(from: number, to: number, now: string, was = code) {
    const v = made();
    v.state = EditorState.create({ doc: was, extensions: [rust(), field, doc.docField, codeFolding()] });
    ed.showLines(v, from, to, { paint: true, scroll: false });
    const d = v.state.doc;
    v.dispatch(select(d.line(from).from, d.line(to).to));
    ed.replaceDoc(v, now);
    expect(v.state.doc.eq(EditorState.create({ doc: now }).doc)).toBe(true);
    const { from: a, to: b } = v.state.selection.main;
    return [painted(v.state), v.state.sliceDoc(a, b).split("\n")];
  }
  it("keeps the paint and the selection of the lines between and around, and paints no line that came in", () => {
    const now = code.replace("    one();\n", "    one();\n    new_a();\n").replace("    four();\n", "    four();\n    new_b();\n");
    const [paint, selected] = after(2, 7, now);
    expect(paint).toEqual(lines(2, 7));
    expect(selected).toEqual(now.split("\n").slice(1, 9));
  });
  it("keeps the paint of lines of which a word changed", () => {
    const now = code.replace("one()", "one(1)").replace("four()", "for_()");
    expect(after(2, 7, now)).toEqual([now.split("\n").slice(1, 7), now.split("\n").slice(1, 7)]);
  });
  it("leaves alone what is between the two", () => {
    expect(after(2, 7, code.replace("// top", "// begin\n// new").replace("// end", "// over"))).toEqual([lines(2, 7), lines(2, 7)]);
  });
  it("is no other file for having \\r\\n or \\r at its line ends", () => {
    for (const end of ["\r\n", "\r"]) {
      const crlf = code.replaceAll("\n", end);
      expect(after(2, 7, crlf.replace("    5", "    6"), crlf)).toEqual([lines(2, 7), lines(2, 7)]);
      expect(after(2, 7, crlf)).toEqual([lines(2, 7), lines(2, 7)]);
    }
  });
  it("leaves the line that is read at the top: it goes by its first letter, else to the first line in its place", () => {
    /** The line at the top once the text is another one, from the one that reads was. */
    const top = (was: string, now: string) => {
      const v = made();
      v.state = EditorState.create({ doc: code });
      const changes = v.state.changes(lineChanges(code.split("\n"), now.split("\n"))), doc = changes.apply(v.state.doc);
      return doc.lineAt(keep.lineAfter(code.indexOf(was), changes, doc)).text;
    };
    const far = (s: string) => s.replace("// top", "// top\n// new");
    const g = "fn g() {", three = "    three();";
    expect([
      top(g, far(code.replace(g, "fn new() {\n}\n\n" + g))), top(g, code.replace(g, "#[inline]\n" + g)), top(three, far(code.replace(three, "    three(3);"))),
      top(three, far(code.replace(three, "    three(\n        3,\n    );"))), top(three, far(code.replace(three, "    a();\n    b();\n    c();"))),
      top(three, code.replace(/ {4}two[^}]*/, "x\ny\n")), top(three, far(code.replace(three + "\n", ""))), top("// top", "// first\n" + code),
    ]).toEqual([g, g, "    three(3);", "    three(", "    a();", "x", "    four();", "// top"]);
  });
});

describe("lines in sight", () => {
  /** A view as high as the whole file, every line 20 px. */
  const all = () => {
    const v = made();
    Object.assign(v, {
      scrollDOM: { scrollTop: 0, clientHeight: 1000 }, documentPadding: { top: 0 }, defaultLineHeight: 20, dom: { querySelectorAll: () => [] },
      lineBlockAt: (pos: number) => { const n = v.state.doc.lineAt(pos).number; return { top: (n - 1) * 20, bottom: n * 20 }; },
    });
    return v;
  };
  it("are not those of a comment drawn as prose; they are once it is open", () => {
    const v = all(), seen = (a: number, b: number) => ed.inSight(v, a, b);
    expect(typeset(v.state)).toEqual([true, true]);
    expect([seen(6, 6), seen(6, 8), seen(5, 6), seen(1, 9), seen(7, 9), seen(2, 5)]).toEqual([false, false, false, false, true, true]);
    v.dispatch({ effects: doc.toggleRaw.of(text.indexOf("/// 둘")) });
    expect([seen(6, 6), seen(6, 8), seen(1, 2)]).toEqual([true, true, false]);
  });
});

describe("a doc comment while the button is held for a drag", () => {
  const b = text.indexOf("/// 둘"), code = text.indexOf("    2");
  const hold = (v: EditorView, on: boolean) => v.dispatch({ effects: doc.holdBlocks.of(on) });
  /** The second one is painted, and closed by its mark. */
  function shut() {
    const v = made();
    ed.showLines(v, 6, 7, { paint: true, scroll: false });
    v.dispatch({ effects: doc.toggleRaw.of(b) });
    v.dispatch({ selection: { anchor: code } });
    expect(typeset(v.state)[1]).toBe(true);
    return v;
  }
  it("closed by its mark, stays closed on the way over it, and opens when let go in it", () => {
    const v = shut();
    hold(v, true);
    v.dispatch(select(code, b + 2));
    expect(typeset(v.state)[1]).toBe(true);
    hold(v, false);
    expect(typeset(v.state)[1]).toBe(false);
  });
  it("closed by its mark, stays closed when the drag has left it again, or nothing was selected", () => {
    const v = shut();
    hold(v, true);
    v.dispatch(select(code, b + 2));
    v.dispatch(select(code, code + 3));
    hold(v, false);
    expect(typeset(v.state)[1]).toBe(true);
    const w = made();
    ed.showLines(w, 6, 7, { paint: true, scroll: false }); // the caret is in it
    w.dispatch({ effects: doc.toggleRaw.of(b) });
    hold(w, true); // ⌘-click
    hold(w, false);
    expect(typeset(w.state)[1]).toBe(true);
  });
  it("does not open for lines that are painted meanwhile, until it is let go", () => {
    const v = made();
    v.dispatch({ selection: { anchor: code } });
    hold(v, true);
    ed.showLines(v, 6, 7, { paint: true, scroll: false, still: true });
    expect(typeset(v.state)).toEqual([true, true]);
    hold(v, false);
    expect(typeset(v.state)).toEqual([true, false]);
  });
});

describe("whose a selection is", () => {
  const hand = (v: EditorView) => v.state.field(target.byHand);
  it("the reader's when it comes from the mouse or the keys; not a caret, not what is found, not what a jump selects", () => {
    const v = made(), got: boolean[] = [];
    for (const [head, userEvent] of [[4, "select.pointer"], [5, "select"], [0, "select.pointer"], [4, "select.search"], [6, undefined]] as const) {
      v.dispatch({ selection: { anchor: 0, head }, userEvent });
      got.push(hand(v));
    }
    ed.reveal(v, 3, 4);
    got.push(hand(v));
    expect(got).toEqual([true, true, false, false, false, false]);
  });
  it("the reader's when ⌘D takes the word at the caret; what is selected already stays as it is", () => {
    const v = made(), b = text.indexOf("fn b");
    v.dispatch({ selection: { anchor: b + 1 } });
    expect([ed.selectWord(v), at(v.state), hand(v)]).toEqual([true, [b, b + 2], true]);
    ed.reveal(v, 3, 4);
    expect([ed.selectWord(v), at(v.state), hand(v)]).toEqual([true, [3, 4], false]);
  });
  it("stays whose it was when the text changes or lines are painted", () => {
    const v = made();
    v.dispatch(select(3, 4));
    v.dispatch({ changes: { from: 0, insert: "x" } });
    ed.showLines(v, 7, 8, { paint: true, scroll: true });
    expect([hand(v), at(v.state)]).toEqual([true, [4, 5]]);
  });
  it("a jump's name gives way to a place that is gone to, and not to one that is only painted", () => {
    const v = made(), b = text.indexOf("fn b");
    ed.reveal(v, 3, 4);
    ed.showLines(v, 7, 8, { paint: true, scroll: false, still: true });
    expect(at(v.state)).toEqual([3, 4]);
    ed.showLines(v, 7, 8, { paint: true, scroll: true });
    expect(at(v.state)).toEqual([b, b]);
  });
  it("nobody's when its text is gone from the file: a place gone to takes the caret along", () => {
    const v = made(), a = text.indexOf("    1");
    v.dispatch(select(a, a + 5));
    v.dispatch({ changes: { from: a - 1, to: a + 5 } });
    expect([v.state.selection.main.empty, hand(v)]).toEqual([true, false]);
    ed.showLines(v, 6, 7, { paint: true, scroll: true });
    expect(v.state.doc.lineAt(v.state.selection.main.head).number).toBe(6);
  });
});

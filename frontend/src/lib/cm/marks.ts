// Marks that come and go while one reads: the other places of a name, errors,
// and the bracket that goes with the one at the cursor. None may move a letter:
// only backgrounds, underlines and inner shadows, no border, padding or margin,
// and no new gutter (the dot of an error is a background of the line number).
import { bracketMatching, type MatchResult } from "@codemirror/language";
import { type EditorState, type Range, RangeSet, StateEffect, StateField } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, gutterLineClass, GutterMarker } from "@codemirror/view";
import type { Problem } from "../bridge/types";
import type { NameMarks } from "../samename";
import { lookOf, type ProblemLook } from "./hoverRender";

// ---- the same name ----

export const setNames = StateEffect.define<NameMarks | null>();

const nameMark = {
  read: Decoration.mark({ class: "cm-name-read" }),
  write: Decoration.mark({ class: "cm-name-write" }),
  text: Decoration.mark({ class: "cm-name-read" }), // the server does not say which
  letters: Decoration.mark({ class: "cm-name-letters" }),
};

export const nameField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(d, tr) {
    if (tr.docChanged) d = Decoration.none;
    for (const e of tr.effects) {
      if (!e.is(setNames)) continue;
      const len = tr.state.doc.length, m = e.value;
      d = m ? Decoration.set(m.items.filter((i) => i.from < i.to && i.to <= len)
        .map((i) => (m.by === "letters" ? nameMark.letters : nameMark[i.kind]).range(i.from, i.to)), true) : Decoration.none;
    }
    return d;
  },
  provide: (f) => EditorView.decorations.from(f),
});

// ---- errors ----

/** An error on this text: from..to is what is underlined, on one line. */
export interface PlacedProblem {
  from: number;
  to: number;
  look: ProblemLook;
  problem: Problem;
}

interface Problems {
  items: PlacedProblem[];
  deco: DecorationSet;
  dots: RangeSet<GutterMarker>;
  /** the worst of each line, by line number */
  lines: Map<number, ProblemLook>;
}

const none: Problems = { items: [], deco: Decoration.none, dots: RangeSet.empty, lines: new Map() };
/** Errors of the text on screen; those of another text must not be given here. */
export const setProblems = StateEffect.define<Problem[]>();

const looks: ProblemLook[] = ["module", "warning", "error"];
const underline = Object.fromEntries(looks.map((l) => [l, Decoration.mark({ class: `cm-problem-${l}` })])) as Record<ProblemLook, Decoration>;
class Dot extends GutterMarker {
  constructor(readonly elementClass: string) {
    super();
  }
  eq(o: Dot) {
    return o.elementClass === this.elementClass;
  }
}
const dot = Object.fromEntries(looks.map((l) => [l, new Dot(`cm-dot-${l}`)])) as Record<ProblemLook, Dot>;

/**
 * Where to draw p. An error over many lines is underlined on its first, as far
 * as there is text; one without width takes the character it is at (or before).
 */
export function placeProblem(state: EditorState, p: Problem): { from: number; to: number } {
  const doc = state.doc;
  const line = doc.line(Math.max(1, Math.min(p.start.line, doc.lines)));
  let from = Math.min(line.to, line.from + Math.max(0, p.start.col));
  let to = p.end.line > p.start.line ? line.from + line.text.trimEnd().length : Math.min(line.to, line.from + Math.max(0, p.end.col));
  if (to <= from) {
    if (from === line.to && from > line.from) from--;
    to = Math.min(line.to, from + 1);
  }
  return { from, to };
}

function place(state: EditorState, problems: Problem[]): Problems {
  const items = problems.map((problem) => ({ ...placeProblem(state, problem), look: lookOf(problem), problem }));
  const lines = new Map<number, ProblemLook>();
  for (const i of items) {
    const n = state.doc.lineAt(i.from).number;
    if (looks.indexOf(i.look) > looks.indexOf(lines.get(n) ?? "module") || !lines.has(n)) lines.set(n, i.look);
  }
  const marks: Range<Decoration>[] = items.filter((i) => i.to > i.from).map((i) => underline[i.look].range(i.from, i.to));
  return {
    items, lines, deco: Decoration.set(marks, true),
    dots: RangeSet.of([...lines].map(([n, l]) => dot[l].range(state.doc.line(n).from)), true),
  };
}

export const problemField = StateField.define<Problems>({
  create: () => none,
  update(v, tr) {
    if (tr.docChanged) v = none;
    for (const e of tr.effects) if (e.is(setProblems)) v = e.value.length ? place(tr.state, e.value) : none;
    return v;
  },
  provide: (f) => [EditorView.decorations.from(f, (v) => v.deco), gutterLineClass.from(f, (v) => v.dots)],
});

/** The errors at pos. side 1 or -1: those under the character on that side; 0: also those pos only touches. */
export function problemsAt(state: EditorState, pos: number, side: -1 | 0 | 1 = 0): PlacedProblem[] {
  const all = state.field(problemField, false)?.items ?? [];
  return all.filter((i) => (side > 0 ? i.from <= pos && pos < i.to : side < 0 ? i.from < pos && pos <= i.to : i.from <= pos && pos <= i.to));
}

/** The worst error of each line (the minimap's marks). */
export const problemLines = (state: EditorState): ReadonlyMap<number, ProblemLook> => state.field(problemField, false)?.lines ?? none.lines;

export const problemColor: Record<ProblemLook, string> = { error: "#ff5555", warning: "#d8a657", module: "#8b8da3" };

// ---- brackets ----

const pair = Decoration.mark({ class: "cm-bracket-pair" });
/**
 * Only a bracket that has its other one is marked. One without it may be the
 * parser's fault (syntax it does not know), and red would say it is the code's.
 */
export const renderMatch = (m: MatchResult): Range<Decoration>[] =>
  m.matched && m.end ? [pair.range(m.start.from, m.start.to), pair.range(m.end.from, m.end.to)] : [];

const wavy = (color: string) => ({
  textDecoration: `underline wavy ${color} 1px`, textUnderlineOffset: "3px", textDecorationSkipInk: "none",
});
const spot = (color: string) => ({ backgroundImage: `radial-gradient(circle at 7px 50%, ${color} 3px, transparent 3.5px)` });

export const readingMarks = [
  nameField,
  problemField,
  bracketMatching({ renderMatch }),
  EditorView.theme({
    ".cm-name-read": { backgroundColor: "#3b4a63" },
    ".cm-name-write": { backgroundColor: "#5f4249" },
    // letters only: a line under the word, not a background
    ".cm-name-letters": { boxShadow: "inset 0 -1px 0 #7d86a8" },
    ".cm-bracket-pair": { backgroundColor: "#4c4a68", boxShadow: "inset 0 0 0 1px #9a93c9" },
    ".cm-problem-error": wavy(problemColor.error),
    ".cm-problem-warning": wavy(problemColor.warning),
    ".cm-problem-module": { textDecoration: `underline dotted ${problemColor.module} 1px`, textUnderlineOffset: "3px" },
    // a line's class goes to every gutter: only the numbers' gets the dot
    ".cm-lineNumbers .cm-dot-error": spot(problemColor.error),
    ".cm-lineNumbers .cm-dot-warning": spot(problemColor.warning),
    ".cm-lineNumbers .cm-dot-module": spot(problemColor.module),
  }),
];

// Marks that come and go while one reads: the other places of a name, errors,
// and the bracket that goes with the one at the cursor. None may move a letter:
// only backgrounds, underlines and inner shadows, no border, padding or margin,
// and no new gutter (the dot of an error is a background of the line number).
import { bracketMatching, foldedRanges, foldState, type MatchResult } from "@codemirror/language";
import { type EditorState, type Range, RangeSet, StateEffect, StateField } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, gutterLineClass, GutterMarker, gutterWidgetClass } from "@codemirror/view";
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
  /** the worst of each line, by line number */
  lines: Map<number, ProblemLook>;
}

const none: Problems = { items: [], deco: Decoration.none, lines: new Map() };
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

/**
 * What is underlined. Of one look, the places that overlap are one: a mark for
 * each would lie inside the others, and WebKit draws no text 500 elements deep.
 */
function underlines(items: PlacedProblem[]): Range<Decoration>[] {
  type Run = { look: ProblemLook; from: number; to: number };
  const out: Run[] = [];
  for (const look of looks) {
    let last: Run | null = null;
    for (const { from, to } of items.filter((i) => i.look === look && i.to > i.from).sort((a, b) => a.from - b.from)) {
      if (last && from < last.to) last.to = Math.max(last.to, to);
      else out.push((last = { look, from, to }));
    }
  }
  return out.map((i) => underline[i.look].range(i.from, i.to));
}

function place(state: EditorState, problems: Problem[]): Problems {
  const items = problems.map((problem) => ({ ...placeProblem(state, problem), look: lookOf(problem), problem }));
  const lines = new Map<number, ProblemLook>();
  for (const i of items) {
    const n = state.doc.lineAt(i.from).number;
    if (looks.indexOf(i.look) > looks.indexOf(lines.get(n) ?? "module") || !lines.has(n)) lines.set(n, i.look);
  }
  return { items, lines, deco: Decoration.set(underlines(items), true) };
}

export const problemField = StateField.define<Problems>({
  create: () => none,
  update(v, tr) {
    if (tr.docChanged) v = none;
    for (const e of tr.effects) if (e.is(setProblems)) v = e.value.length ? place(tr.state, e.value) : none;
    return v;
  },
  provide: (f) => EditorView.decorations.from(f, (v) => v.deco),
});

/** The errors at pos. side 1 or -1: those under the character on that side; 0: also those pos only touches. */
export function problemsAt(state: EditorState, pos: number, side: -1 | 0 | 1 = 0): PlacedProblem[] {
  const all = state.field(problemField, false)?.items ?? [];
  return all.filter((i) => (side > 0 ? i.from <= pos && pos < i.to : side < 0 ? i.from < pos && pos <= i.to : i.from <= pos && pos <= i.to));
}

/** The errors that begin in from..to: those of a typeset comment or a fold, which draw no underline. */
export const problemsIn = (state: EditorState, from: number, to: number): PlacedProblem[] =>
  (state.field(problemField, false)?.items ?? []).filter((i) => from <= i.from && i.from <= to);

/** The worst error of each line (the minimap's marks). */
export const problemLines = (state: EditorState): ReadonlyMap<number, ProblemLook> => state.field(problemField, false)?.lines ?? none.lines;

/** The worst of the lines from..to (offsets) are on, null for none. */
export function worstIn(state: EditorState, from: number, to: number): ProblemLook | null {
  const first = state.doc.lineAt(from).number, last = state.doc.lineAt(to).number;
  let worst = -1;
  for (const [n, l] of problemLines(state)) if (n >= first && n <= last) worst = Math.max(worst, looks.indexOf(l));
  return looks[worst] ?? null;
}

/** The dot of a line is of the lines folded into it too, and a typeset comment has one for all of its own. */
const dots = [
  gutterLineClass.compute([problemField, foldState], (state) => {
    if (!problemLines(state).size) return RangeSet.empty;
    const at = new Map(problemLines(state));
    foldedRanges(state).between(0, state.doc.length, (from, to) => {
      const worst = worstIn(state, from, to);
      if (worst) at.set(state.doc.lineAt(from).number, worst);
    });
    return RangeSet.of([...at].map(([n, l]) => dot[l].range(state.doc.line(n).from)), true);
  }),
  gutterWidgetClass.of((v, _w, b) => {
    const worst = b.to > b.from ? worstIn(v.state, b.from, b.to) : null; // the peek stands between two lines
    return worst && dot[worst];
  }),
];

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
// beside the number, which stands in the first row of a line that wraps or of a typeset comment
const spot = (color: string) => ({ backgroundImage: `radial-gradient(circle at 7px calc(var(--code-line-height) / 2), ${color} 3px, transparent 3.5px)` });

export const readingMarks = [
  nameField,
  problemField,
  dots,
  bracketMatching({ renderMatch }),
  EditorView.theme({
    // #3b4a63 and #5f4249 over the background; what is selected is seen through them
    ".cm-name-read": { backgroundColor: "rgba(77, 106, 145, 0.5)" },
    ".cm-name-write": { backgroundColor: "rgba(149, 90, 93, 0.5)" },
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
    // clear of the mark that opens the comment
    ".cm-lineNumbers .cm-gutterElement:has(.cm-doc-num)": { backgroundPositionX: "-3px" },
  }),
];

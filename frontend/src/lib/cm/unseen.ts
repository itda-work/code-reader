// Shows the characters of the code that cannot be seen, or that turn the text
// around them (lib/paint.ts has the list), in every editor. CodeMirror has the
// same (highlightSpecialChars), with a list of its own that leaves some of them
// out and no way to leave a joined emoji whole.
import { type Line, RangeSetBuilder } from "@codemirror/state";
import { Decoration, type DecorationSet, type EditorView, ViewPlugin, type ViewUpdate, WidgetType } from "@codemirror/view";
import { cutAt, letter, signed, unseen } from "../paint";

/** Stands in the place of one, so that it turns nothing. A copy is made from the text, which still has it. */
class Sign extends WidgetType {
  constructor(readonly c: string) {
    super();
  }
  eq(o: Sign) {
    return o.c === this.c;
  }
  toDOM() {
    const e = document.createElement("span");
    e.className = "cm-specialChar";
    e.textContent = letter(this.c);
    e.title = `보이지 않는 문자 U+${this.c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, "0")}`;
    e.setAttribute("aria-label", e.title);
    return e;
  }
  ignoreEvent() {
    return false;
  }
}

const signs = new Map<string, Decoration>();
function signOf(c: string): Decoration {
  let d = signs.get(c);
  if (!d) signs.set(c, (d = Decoration.replace({ widget: new Sign(c) })));
  return d;
}

/** A stretch of a line with too many of them for an element each: one element, with their signs among its letters. */
class Stretch extends WidgetType {
  /** text: with the signs already in it */
  constructor(readonly text: string, readonly n: number) {
    super();
  }
  eq(o: Stretch) {
    return o.text === this.text && o.n === this.n;
  }
  toDOM() {
    const e = document.createElement("span");
    e.className = "cm-specialChar cm-unseen-many";
    e.textContent = this.text;
    e.title = `보이지 않는 문자 ${this.n.toLocaleString()}개가 섞인 부분`;
    return e;
  }
  ignoreEvent() {
    return false;
  }
}
/**
 * With more than EACH of them in the lines that are drawn, stretches this long
 * with more than FEW are one element each: a mark of what is searched for is
 * not seen there, nor a colour. The line of the cursor always has all of them,
 * so the place that a search or a jump goes to is seen.
 */
const EACH = 5000;
const STRETCH = 50;
const FEW = 5;
/** CodeMirror draws a line up to this long as a whole. */
const WHOLE = 4000;

interface Found {
  line: Line;
  /** of the line, the part that is drawn */
  from: number;
  to: number;
  signs: [at: number, c: string][];
}

/** The signs in the lines that are drawn (of a long line, in the part that is), and whether there are too many. */
function find(view: EditorView): { deco: DecorationSet; many: boolean } {
  const found: Found[] = [], head = view.state.selection.main.head, own = view.state.doc.lineAt(head);
  let n = 0;
  // The line of the cursor stays in the page when it is scrolled away. It keeps
  // its signs: put back into it one by one, 4,000 of them held the screen for
  // most of a second.
  const away = own.length <= WHOLE && !view.visibleRanges.some((r) => r.from <= own.to && r.to >= own.from);
  for (const { from, to } of away ? [...view.visibleRanges, own].sort((a, b) => a.from - b.from) : view.visibleRanges) {
    for (let at = from; at <= to; ) {
      const line = view.state.doc.lineAt(at);
      const f = { line, from: at - line.from, to: Math.min(line.to, to) - line.from };
      const signs = [...unseen(line.text, f.from, f.to)];
      if (signs.length) found.push({ ...f, signs });
      if (!away || line.from !== own.from) n += signs.length;
      at = line.to + 1;
    }
  }
  const out = new RangeSetBuilder<Decoration>(), many = n > EACH;
  for (const f of found) {
    const { line, signs } = f;
    const each = (s: Found["signs"]) => {
      for (const [i, c] of s) out.add(line.from + i, line.from + i + c.length, signOf(c));
    };
    if (many && (head < line.from || head > line.to)) stretches(f, each, (a, b, k) => out.add(line.from + a, line.from + b, Decoration.replace({ widget: new Stretch(signed(line.text, a, b), k) })));
    else each(signs);
  }
  return { deco: out.finish(), many };
}

/** They begin at the same places wherever the line is scrolled to. */
function stretches({ line, from, to, signs }: Found, each: (s: Found["signs"]) => void, one: (from: number, to: number, n: number) => void) {
  const { text } = line;
  // not in the middle of a character, or of an emoji of several
  const edge = (i: number) => {
    if (!/[\u200d\ufe0e\ufe0f\ud800-\udfff]/.test(text.slice(Math.max(0, i - 1), i + 1))) return i;
    const a = Math.max(0, i - 64);
    return a + cutAt(text.slice(a, i + 64), i - a);
  };
  for (let i = 0; i < signs.length; ) {
    let no = Math.floor(signs[i][0] / STRETCH), a = edge(no * STRETCH), b = edge(++no * STRETCH);
    while (signs[i][0] >= b) (a = b), (b = edge(++no * STRETCH));
    let j = i;
    while (j < signs.length && signs[j][0] < b) j++;
    if (j - i > FEW) one(Math.max(from, a), Math.min(to, b), j - i);
    else each(signs.slice(i, j));
    i = j;
  }
}

export const unseenSigns = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet;
    private many: boolean;
    constructor(view: EditorView) {
      ({ deco: this.decorations, many: this.many } = find(view));
    }
    update(u: ViewUpdate) {
      if (u.docChanged || u.viewportChanged || (this.many && u.selectionSet)) ({ deco: this.decorations, many: this.many } = find(u.view));
    }
  },
  { decorations: (v) => v.decorations },
);

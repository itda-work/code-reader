// Indentation guides: a thin vertical line at each enclosing indentation step.
// Drawn as backgrounds on the line element, so they add no DOM nodes and no
// width, and do not change glyph metrics.
import { type Line, RangeSetBuilder, type Text } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, ViewPlugin, type ViewUpdate } from "@codemirror/view";
import { getIndentUnit } from "@codemirror/language";

/** Indentation width in columns, or -1 for a blank line. */
export function indentColumns(text: string, tabSize: number): number {
  let col = 0;
  for (let i = 0; i < text.length; i++) {
    const c = text.charCodeAt(i);
    if (c === 32) col++;
    else if (c === 9) col += tabSize - (col % tabSize);
    else return col;
  }
  return -1;
}

/** Guide columns for each line; blank lines take the smaller of their neighbours. */
export function guideLevels(lines: string[], unit: number, tabSize: number): number[] {
  const cols = lines.map((l) => indentColumns(l, tabSize));
  const res = new Array<number>(lines.length).fill(0);
  let i = 0;
  while (i < lines.length) {
    if (cols[i] >= 0) {
      res[i] = Math.floor(cols[i] / unit);
      i++;
      continue;
    }
    let j = i;
    while (j < lines.length && cols[j] < 0) j++;
    const before = i > 0 ? cols[i - 1] : 0;
    const after = j < lines.length ? cols[j] : 0;
    const lvl = Math.floor(Math.min(before, after) / unit);
    for (let k = i; k < j; k++) res[k] = lvl;
    i = j;
  }
  return res;
}

const cache = new Map<number, Decoration>();
function deco(levels: number, unit: number): Decoration {
  const key = levels * 100 + unit;
  let d = cache.get(key);
  if (!d) {
    const imgs: string[] = [];
    const pos: string[] = [];
    for (let k = 0; k < levels; k++) {
      imgs.push("linear-gradient(var(--indent-guide), var(--indent-guide))");
      pos.push(`calc(var(--line-pad-left) + ${k * unit}ch) 0`);
    }
    d = Decoration.line({
      attributes: {
        class: "cm-indent-guides",
        style: `background-image:${imgs.join(",")};background-position:${pos.join(",")}`,
      },
    });
    cache.set(key, d);
  }
  return d;
}

function linesAround(doc: Text, from: Line, to: Line): string[] {
  const out: string[] = [];
  for (let n = from.number; n <= to.number; n++) out.push(doc.line(n).text);
  return out;
}

function build(view: EditorView): DecorationSet {
  const b = new RangeSetBuilder<Decoration>();
  const { state } = view;
  const unit = getIndentUnit(state);
  const doc = state.doc;
  for (const { from, to } of view.visibleRanges) {
    // look a little beyond the visible range so blank lines at the edge get neighbours
    const first = doc.lineAt(from);
    const last = doc.lineAt(to);
    const lo = doc.line(Math.max(1, first.number - 50));
    const hi = doc.line(Math.min(doc.lines, last.number + 50));
    const levels = guideLevels(linesAround(doc, lo, hi), unit, state.tabSize);
    for (let n = first.number; n <= last.number; n++) {
      const lvl = levels[n - lo.number];
      if (lvl > 0) {
        const line = doc.line(n);
        b.add(line.from, line.from, deco(lvl, unit));
      }
    }
  }
  return b.finish();
}

export const indentGuides = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet;
    constructor(view: EditorView) {
      this.decorations = build(view);
    }
    update(u: ViewUpdate) {
      if (u.docChanged || u.viewportChanged) this.decorations = build(u.view);
    }
  },
  { decorations: (v) => v.decorations },
);

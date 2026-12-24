// Line-end hints and semantic marks on the code. Neither may change the
// glyph grid: a hint is one inline-block after the last character, exactly one
// line tall, so it adds no line and moves no character; a mark is a class on
// existing text (an underline or a colour), which changes no metric.
import { RangeSetBuilder, StateEffect, StateField, type Text } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, WidgetType } from "@codemirror/view";
import type { Hint, LastAuthor, Mark } from "../bridge/types";
import { dotted } from "../paint";
import { colors } from "./theme";

export interface LineEnd {
  /** inferred types on this line, in order */
  types: string[];
  /** use count of the declaration on this line, where its name is, and why there can be more */
  uses?: { count: number; col: number; short?: string };
  /** last author of the declaration on this line */
  author?: { text: string; title: string; col: number };
}

/** What an author's place shows, and what appears with the mouse over it. */
export function authorText(a: LastAuthor): { text: string; title: string } {
  if (a.uncommitted) return { text: "커밋 안 됨", title: "이 선언에 아직 커밋하지 않은 줄이 있습니다" };
  return { text: a.name ?? "", title: [a.commit, a.date, a.subject].filter(Boolean).join(" · ") };
}

class LineEndWidget extends WidgetType {
  constructor(readonly line: number, readonly end: LineEnd) {
    super();
  }
  eq(o: LineEndWidget) {
    return o.line === this.line && o.end.uses?.count === this.end.uses?.count && o.end.uses?.col === this.end.uses?.col &&
      o.end.uses?.short === this.end.uses?.short &&
      o.end.types.join("\u0000") === this.end.types.join("\u0000") &&
      o.end.author?.text === this.end.author?.text && o.end.author?.title === this.end.author?.title;
  }
  toDOM() {
    const box = document.createElement("span");
    box.className = "cm-inlay";
    box.setAttribute("aria-hidden", "true");
    for (const t of this.end.types) {
      const s = document.createElement("span");
      s.className = "cm-inlay-type";
      s.textContent = dotted(t);
      box.append(s);
    }
    if (this.end.uses) {
      const s = document.createElement("span");
      s.className = "cm-inlay-uses";
      const { count, short } = this.end.uses;
      s.textContent = `사용처 ${count}${short ? "+" : ""}`;
      s.title = short ? `더 있을 수 있습니다: ${dotted(short)}. 누르면 사용처 목록을 엽니다.` : "사용처 목록 열기";
      s.dataset.line = String(this.line);
      s.dataset.col = String(this.end.uses.col);
      box.append(s);
    }
    if (this.end.author) {
      if (this.end.uses) {
        const dot = document.createElement("span");
        dot.className = "cm-inlay-dot";
        dot.textContent = " · ";
        box.append(dot);
      }
      // the repository chose this text: only ever text
      const s = document.createElement("span");
      s.className = "cm-inlay-author";
      s.textContent = dotted(this.end.author.text);
      s.title = dotted(this.end.author.title);
      s.dataset.line = String(this.line);
      box.append(s);
    }
    return box;
  }
  ignoreEvent() {
    return false; // clicks reach CodeView, which opens the list
  }
}

export const setLineEnds = StateEffect.define<Map<number, LineEnd>>();
export const setMarks = StateEffect.define<Mark[]>();

function lineEndDecos(doc: Text, ends: Map<number, LineEnd>): DecorationSet {
  const b = new RangeSetBuilder<Decoration>();
  for (const n of [...ends.keys()].sort((a, c) => a - c)) {
    if (n < 1 || n > doc.lines) continue;
    const e = ends.get(n)!;
    if (!e.types.length && !e.uses && !e.author) continue;
    b.add(doc.line(n).to, doc.line(n).to, Decoration.widget({ widget: new LineEndWidget(n, e), side: 1 }));
  }
  return b.finish();
}

const lookClass: Record<string, string> = { mutable: "cm-sem-mutable", self: "cm-sem-self" };

function markDecos(doc: Text, marks: Mark[]): DecorationSet {
  const ranges = [];
  for (const m of marks) {
    // a mark may name more than one look ("mutable self")
    const cls = m.look.split(" ").map((l) => lookClass[l]).filter(Boolean).join(" ");
    if (!cls || m.line < 1 || m.line > doc.lines) continue;
    const l = doc.line(m.line);
    const from = l.from + m.col;
    const to = Math.min(l.to, from + m.len);
    if (from >= to || from > l.to) continue;
    ranges.push(Decoration.mark({ class: cls }).range(from, to));
  }
  return Decoration.set(ranges, true);
}

/** Hints are dropped on any change of the text: they are asked again for the new text. */
export const lineEndField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(d, tr) {
    if (tr.docChanged) d = Decoration.none;
    for (const e of tr.effects) if (e.is(setLineEnds)) d = lineEndDecos(tr.state.doc, e.value);
    return d;
  },
  provide: (f) => EditorView.decorations.from(f),
});

export const markField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(d, tr) {
    if (tr.docChanged) d = Decoration.none;
    for (const e of tr.effects) if (e.is(setMarks)) d = markDecos(tr.state.doc, e.value);
    return d;
  },
  provide: (f) => EditorView.decorations.from(f),
});

/** The identifier that ends at UTF-16 column col of text ("" if none). */
export function nameBefore(text: string, col: number): string {
  let s = Math.min(col, text.length);
  while (s > 0) {
    // step back one code point (a surrogate pair is one)
    const lo = text.charCodeAt(s - 1);
    const step = lo >= 0xdc00 && lo <= 0xdfff && s > 1 ? 2 : 1;
    if (!/[\p{L}\p{N}_]/u.test(text.slice(s - step, s))) break;
    s -= step;
  }
  return text.slice(s, col);
}

/**
 * Gather counts (by "line:col") and hints into one entry per line. A type
 * hint sits right after its variable's name. One type on a line is shown
 * alone; with more than one, each gets its name (`a: i32, b: String`), read
 * from the line's text, so one can tell which is which.
 */
export function lineEnds(
  counts: Map<string, number>, hints: Hint[], lineText?: (n: number) => string, authors: LastAuthor[] = [], short: Map<string, string> = new Map(),
): Map<number, LineEnd> {
  const out = new Map<number, LineEnd>();
  const at = (n: number) => {
    let e = out.get(n);
    if (!e) out.set(n, (e = { types: [] }));
    return e;
  };
  const byLine = new Map<number, Hint[]>();
  for (const h of [...hints].sort((a, b) => a.line - b.line || a.col - b.col)) {
    if (!byLine.has(h.line)) byLine.set(h.line, []);
    byLine.get(h.line)!.push(h);
  }
  for (const [n, hs] of byLine) {
    if (hs.length === 1 || !lineText) {
      at(n).types.push(...hs.map((h) => h.label));
      continue;
    }
    const text = lineText(n);
    const named = hs.map((h) => {
      const name = nameBefore(text, h.col);
      return name ? `${name}: ${h.label}` : h.label;
    });
    at(n).types.push(named.join(", "));
  }
  for (const [k, count] of counts) {
    const [line, col] = k.split(":").map(Number);
    const e = at(line);
    if (!e.uses || col < e.uses.col) e.uses = short.has(k) ? { count, col, short: short.get(k) } : { count, col };
  }
  for (const a of authors) {
    const t = authorText(a);
    if (!t.text) continue;
    const e = at(a.line);
    if (!e.author || a.col < e.author.col) e.author = { ...t, col: a.col };
  }
  return out;
}

export const overlayTheme = EditorView.theme({
  // One line tall and aligned to the line box's top: the line box keeps its height.
  ".cm-inlay": {
    display: "inline-block",
    height: "var(--code-line-height)",
    lineHeight: "var(--code-line-height)",
    verticalAlign: "top",
    marginLeft: "2.5ch",
    fontFamily: "-apple-system, sans-serif",
    fontSize: "calc(11px * var(--code-scale, 1))",
    color: "#7a7c93",
    whiteSpace: "pre",
    userSelect: "none",
    WebkitUserSelect: "none",
  },
  ".cm-inlay > span + span": { marginLeft: "1.5ch" },
  ".cm-inlay > .cm-inlay-dot, .cm-inlay > .cm-inlay-dot + span": { marginLeft: "0" },
  ".cm-inlay-uses": { cursor: "pointer" },
  ".cm-inlay-uses:hover": { color: "#b7b9d0", textDecoration: "underline" },
  ".cm-sem-mutable": { textDecoration: "underline", textDecorationColor: "#8b8da3", textUnderlineOffset: "3px", textDecorationThickness: "1px" },
  ".cm-sem-self, .cm-sem-self *": { color: `${colors.self} !important` },
});

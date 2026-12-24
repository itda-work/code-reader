// Doc comments drawn as prose. A StateField finds the doc comment blocks in
// the syntax tree and replaces each one's whole lines with a block widget.
// A block is shown as it is written (raw) when
//   - the reader opened it by the mark next to its line number, or
//   - lines in it are painted (target.ts), until that mark closes it, or
//   - the selection (a click, a jump, a search result, back/forward) is in it.
//     While the mouse button is held for a drag, no block changes; the blocks
//     the selection reached open once the button is let go.
// The code lines keep their height and width; only the block's own height
// differs, and the editor keeps the line at the top of the screen where it was
// when a block opens or closes (CodeMirror's scroll anchor).
import { Facet, RangeSet, StateEffect, StateField, type EditorState, type Range } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, GutterMarker, lineNumberMarkers, lineNumberWidgetMarker, ViewPlugin, WidgetType } from "@codemirror/view";
import { syntaxTree } from "@codemirror/language";
import { docRanges } from "./docComments";
import { columns, docstringBody, groupRustLines, stripRustBlock, stripRustLines, trimDocstring, type DocBlock, type SourceLine } from "../doctext";
import { unseen } from "../paint";
import { renderPython, renderRust, UNSEEN_MAX } from "./docRender";
import { setTarget } from "./target";
import { colors } from "./theme";

/** Is from..to (offsets) alone on its lines (only spaces before and after)? */
function wholeLines(state: EditorState, from: number, to: number): boolean {
  const a = state.doc.lineAt(from), b = state.doc.lineAt(to);
  return !state.sliceDoc(a.from, from).trim() && !state.sliceDoc(to, b.to).trim();
}

function lines(state: EditorState, first: number, last: number): SourceLine[] {
  const out: SourceLine[] = [];
  for (let n = first; n <= last; n++) {
    const l = state.doc.line(n);
    out.push({ number: n, from: l.from, text: l.text });
  }
  return out;
}

/** Not to be typeset: nothing is in it, or more letters that cannot be seen than a drawing gives a number; the code surface draws only those in sight. */
function asWritten(text: string): boolean {
  if (!text.trim()) return true;
  let n = 0;
  for (const _ of unseen(text)) if (++n > UNSEEN_MAX) return true;
  return false;
}

/** The doc comment blocks of the whole document (as far as it is parsed). */
export function findBlocks(state: EditorState): DocBlock[] {
  const doc = state.doc;
  const out: DocBlock[] = [];
  const lineDocs: { line: number; marker: string }[] = [];
  const flushLines = () => {
    for (const g of groupRustLines(lineDocs)) {
      const ls = lines(state, g.first, g.last);
      const { text, map } = stripRustLines(ls);
      if (asWritten(text)) continue;
      out.push({ from: ls[0].from, to: doc.line(g.last).to, firstLine: g.first, lastLine: g.last, lang: "rust", indent: columns(ls[0].text, state.tabSize), text, map });
    }
    lineDocs.length = 0;
  };
  for (const r of docRanges(state)) {
    if (!wholeLines(state, r.from, r.to)) continue;
    const head = state.sliceDoc(r.from, r.from + 3);
    const first = doc.lineAt(r.from).number, last = doc.lineAt(r.to).number;
    if (head === "///" || head === "//!") {
      lineDocs.push({ line: first, marker: head });
      continue;
    }
    flushLines();
    const ls = lines(state, first, last);
    if (head === "/**" || head === "/*!") {
      const { text, map } = stripRustBlock(ls);
      if (asWritten(text)) continue;
      out.push({ from: ls[0].from, to: doc.line(last).to, firstLine: first, lastLine: last, lang: "rust", indent: columns(ls[0].text, state.tabSize), text, map });
    } else {
      const text = trimDocstring(docstringBody(state.sliceDoc(r.from, r.to)));
      if (asWritten(text)) continue;
      const map = text.split("\n").map((_, i) => ({ line: Math.min(last, first + i), col: 0 }));
      out.push({ from: ls[0].from, to: doc.line(last).to, firstLine: first, lastLine: last, lang: "python", indent: columns(ls[0].text, state.tabSize), text, map });
    }
  }
  flushLines();
  return out.sort((a, b) => a.from - b.from);
}

/** Asks the language server where a code link goes (CodeView provides it). */
export interface LinkResolver {
  /** Mark the code links under el that are known; ask for the others. */
  apply(el: HTMLElement): void;
}
export const linkResolver = Facet.define<LinkResolver | null, LinkResolver | null>({ combine: (v) => v[0] ?? null });

/** Counters for the size test. */
export const docStats = { renders: 0, renderMs: 0, finds: 0, findMs: 0, blocks: 0 };

/** A block's height before it is measured: a row of prose is about a line of code. Every view has the same letters. */
const guess = { row: 19 };

class DocWidget extends WidgetType {
  constructor(readonly block: DocBlock) {
    super();
  }
  eq(o: DocWidget) {
    const a = this.block, b = o.block;
    return a.text === b.text && a.indent === b.indent && a.firstLine === b.firstLine && a.lang === b.lang && a.map[0]?.col === b.map[0]?.col;
  }
  toDOM(view: EditorView) {
    const t0 = performance.now();
    const box = document.createElement("div");
    box.className = "cm-doc-block";
    box.style.paddingLeft = `calc(var(--line-pad-left) + ${this.block.indent}ch)`;
    box.dataset.line = String(this.block.firstLine);
    box.dataset.last = String(this.block.lastLine);
    box.append(this.block.lang === "rust" ? renderRust(this.block) : renderPython(this.block));
    view.state.facet(linkResolver)?.apply(box);
    docStats.renders++;
    docStats.renderMs += performance.now() - t0;
    return box;
  }
  get estimatedHeight() {
    return Math.max(1, this.block.text.split("\n").length) * guess.row + 8;
  }
  ignoreEvent() {
    return true; // clicks on the prose do not move the selection; CodeView handles code links
  }
}

/** Open (raw) or close a block by hand: the effect carries the block's start offset. */
export const toggleRaw = StateEffect.define<number>({ map: (v, ch) => ch.mapPos(v) });

/** The mouse button went down in the code (true) or up again (false). */
export const holdBlocks = StateEffect.define<boolean>();

interface DocState {
  blocks: DocBlock[];
  /** start offsets of blocks opened by hand */
  manual: number[];
  /** a selection was ever set (the empty one at offset 0 of a new state does not count) */
  placed: boolean;
  /** while a drag holds the button: the blocks raw when it went down, and whether something was selected since */
  held: { raw: number[]; moved: boolean } | null;
  /** start offsets of blocks closed by hand while painted lines hold them open */
  shut: number[];
  /** lines that are painted without being selected (target.ts) */
  aimed: { from: number; to: number } | null;
  deco: DecorationSet;
  marks: RangeSet<GutterMarker>;
  widgets: Map<string, DocWidget>;
}

class NumberMark extends GutterMarker {
  constructor(readonly line: number, readonly from: number, readonly raw: boolean) {
    super();
  }
  eq(o: NumberMark) {
    return o.line === this.line && o.from === this.from && o.raw === this.raw;
  }
  toDOM() {
    const box = document.createElement("span");
    box.className = "cm-doc-num";
    const t = document.createElement("span");
    t.className = this.raw ? "cm-doc-toggle cm-doc-toggle-raw" : "cm-doc-toggle";
    t.textContent = "¶";
    t.title = this.raw ? "조판해 보이기" : "이 주석을 원문으로 보이기";
    t.dataset.from = String(this.from);
    box.append(t, document.createTextNode(String(this.line)));
    return box;
  }
}

function touches(state: EditorState, b: DocBlock): boolean {
  return state.selection.ranges.some((r) => r.from <= b.to && r.to >= b.from);
}

function aims(s: Pick<DocState, "aimed">, b: DocBlock): boolean {
  return !!s.aimed && s.aimed.from <= b.to && s.aimed.to >= b.from;
}

function isRaw(state: EditorState, s: Omit<DocState, "deco" | "marks">, b: DocBlock): boolean {
  if (s.manual.includes(b.from)) return true;
  if (s.held) return s.held.raw.includes(b.from);
  return !s.shut.includes(b.from) && (aims(s, b) || (s.placed && touches(state, b)));
}

function build(state: EditorState, s: Omit<DocState, "deco" | "marks">): Pick<DocState, "deco" | "marks"> {
  const decos: Range<Decoration>[] = [];
  const marks: Range<GutterMarker>[] = [];
  const widgets = new Map<string, DocWidget>();
  for (const b of s.blocks) {
    const raw = isRaw(state, s, b);
    marks.push(new NumberMark(b.firstLine, b.from, raw).range(b.from));
    if (raw) continue;
    const key = `${b.from}:${b.text}`;
    const w = s.widgets.get(key) ?? new DocWidget(b);
    widgets.set(key, w);
    decos.push(Decoration.replace({ widget: w, block: true }).range(b.from, b.to));
  }
  s.widgets.clear();
  for (const [k, w] of widgets) s.widgets.set(k, w);
  return { deco: Decoration.set(decos, true), marks: RangeSet.of(marks, true) };
}

function find(state: EditorState): DocBlock[] {
  const t0 = performance.now();
  const b = findBlocks(state);
  docStats.finds++;
  docStats.findMs += performance.now() - t0;
  docStats.blocks = b.length;
  return b;
}

export const docField = StateField.define<DocState>({
  create(state) {
    const base = { blocks: find(state), manual: [], placed: false, held: null, shut: [], aimed: null, widgets: new Map<string, DocWidget>() };
    return { ...base, ...build(state, base) };
  },
  update(v, tr) {
    let { blocks, manual, placed, held, shut, aimed } = v;
    let changed = false;
    if (tr.docChanged) {
      manual = manual.map((p) => tr.changes.mapPos(p));
      if (held) held = { ...held, raw: held.raw.map((p) => tr.changes.mapPos(p)) };
      shut = shut.map((p) => tr.changes.mapPos(p));
      if (aimed) aimed = { from: tr.changes.mapPos(aimed.from), to: tr.changes.mapPos(aimed.to) };
    }
    // what is selected in a block by now is to be seen
    const reached = () => {
      shut = shut.filter((p) => !blocks.some((b) => b.from === p && touches(tr.state, b)));
    };
    for (const e of tr.effects) {
      if (e.is(holdBlocks)) {
        // what is drawn when the button goes down stays until it is let go
        if (held?.moved) reached();
        held = e.value ? { raw: blocks.filter((b) => isRaw(tr.startState, v, b)).map((b) => b.from), moved: false } : null;
        changed = true;
      }
      if (e.is(setTarget)) {
        const to = e.value?.only ? e.value : null;
        if (to || aimed) changed = true;
        aimed = to;
        shut = [];
      }
      if (!e.is(toggleRaw)) continue;
      changed = true;
      const b = blocks.find((x) => x.from === e.value);
      if (b && aims({ aimed }, b)) {
        // open for the painted lines (and maybe by hand, too): the mark closes it, and opens it again
        const open = manual.includes(b.from) || !shut.includes(b.from);
        manual = manual.filter((p) => p !== b.from);
        shut = open ? [...shut.filter((p) => p !== b.from), b.from] : shut.filter((p) => p !== b.from);
        continue;
      }
      manual = manual.includes(e.value) ? manual.filter((p) => p !== e.value) : [...manual, e.value];
    }
    if (tr.selection) {
      placed = true;
      changed = true;
      if (held) held = { ...held, moved: true };
      else reached();
    }
    if (tr.docChanged || syntaxTree(tr.startState) !== syntaxTree(tr.state)) {
      blocks = find(tr.state);
      manual = manual.filter((p) => blocks.some((b) => b.from === p));
      shut = shut.filter((p) => blocks.some((b) => b.from === p));
      changed = true;
    }
    if (!changed) return v;
    const next = { blocks, manual, placed, held, shut, aimed, widgets: v.widgets };
    const built = build(tr.state, next);
    // keep the old sets when nothing drawn differs (no needless redraw)
    return { ...next, ...built };
  },
  provide: (f) => [EditorView.decorations.from(f, (v) => v.deco), lineNumberMarkers.from(f, (v) => v.marks)],
});

/** A typeset block shows its first line's number, with the mark that opens it. */
const widgetNumber = lineNumberWidgetMarker.of((_v, w) => (w instanceof DocWidget ? new NumberMark(w.block.firstLine, w.block.from, false) : null));

/**
 * Clicks on the mark next to a block's line number; and the width prose may
 * take: what is visible of the code, so a paragraph wraps on screen however
 * long the widest code line is (the block itself adds no width to the code).
 */
const toggleClicks = ViewPlugin.fromClass(
  class {
    constructor(readonly view: EditorView) {
      view.dom.addEventListener("mousedown", this.down);
      this.width();
    }
    update(u: { geometryChanged: boolean }) {
      if (u.geometryChanged) this.width();
    }
    width() {
      this.view.requestMeasure({
        read: (v) => v.scrollDOM.clientWidth - (v.dom.querySelector<HTMLElement>(".cm-gutters")?.offsetWidth ?? 0),
        write: (w, v) => {
          guess.row = v.defaultLineHeight;
          v.contentDOM.style.setProperty("--doc-visible", `${Math.max(200, w)}px`);
        },
      });
    }
    down = (e: MouseEvent) => {
      const t = (e.target as HTMLElement).closest<HTMLElement>(".cm-doc-toggle");
      if (!t && e.button === 0 && this.view.contentDOM.contains(e.target as Node) && !(e.target as HTMLElement).closest(".cm-doc-block, .cm-peek-wrap")) this.hold();
      if (!t || e.button !== 0) return;
      e.preventDefault();
      e.stopPropagation();
      this.view.dispatch({ effects: toggleRaw.of(Number(t.dataset.from)) });
    };
    /**
     * A press in the code may start a drag: hold the blocks as they are until
     * the button is let go (after CodeMirror's own last selection step).
     */
    holding = false;
    hold() {
      if (this.holding) return;
      this.holding = true;
      this.view.dispatch({ effects: holdBlocks.of(true) });
      const win = this.view.dom.ownerDocument.defaultView ?? window;
      const up = () => {
        win.removeEventListener("mouseup", up, true);
        win.removeEventListener("blur", up);
        setTimeout(() => {
          this.holding = false;
          if (this.view.dom.isConnected) this.view.dispatch({ effects: holdBlocks.of(false) });
        });
      };
      win.addEventListener("mouseup", up, true);
      win.addEventListener("blur", up);
    }
    destroy() {
      this.view.dom.removeEventListener("mousedown", this.down);
    }
  },
);

export const docTheme = EditorView.theme({
  ".cm-doc-block": {
    contain: "inline-size",
    maxWidth: "var(--doc-visible, 100%)",
    boxSizing: "border-box",
    fontFamily: "var(--code-font-family)",
    fontSize: "var(--code-font-size)",
    paddingTop: "3px",
    paddingBottom: "5px",
    paddingRight: "16px",
    whiteSpace: "normal",
  },
  ".cm-doc-prose": {
    fontFamily: '-apple-system, "Apple SD Gothic Neo", sans-serif',
    fontSize: "calc(var(--code-font-size) * 0.875)",
    lineHeight: "1.55",
    color: "#c9d0f5",
    borderLeft: "2px solid #4a4f78",
    paddingLeft: "10px",
    // rows break between words, Korean too; a word wider than the block still breaks
    wordBreak: "keep-all",
    overflowWrap: "anywhere",
    WebkitUserSelect: "text",
    userSelect: "text",
  },
  ".cm-doc-prose p": { margin: "0 0 0.45em" },
  ".cm-doc-prose > :last-child": { marginBottom: "0" },
  ".cm-doc-prose .cm-doc-keep": { whiteSpace: "pre-wrap" },
  ".cm-doc-prose .cm-doc-raw": { whiteSpace: "pre-wrap", color: "#a9b1d6" },
  ".cm-doc-h": { fontWeight: "600", color: "#e1e5fb", margin: "0.3em 0 0.25em", fontSize: "1.02em" },
  ".cm-doc-prose ul, .cm-doc-prose ol": { margin: "0 0 0.45em", paddingLeft: "1.4em" },
  ".cm-doc-prose li > p": { margin: "0" },
  ".cm-doc-prose blockquote": { margin: "0 0 0.45em", paddingLeft: "0.8em", borderLeft: "2px solid #3c4060", color: "#aab2dc" },
  ".cm-doc-prose hr": { border: "none", borderTop: "1px solid #3c4060", margin: "0.4em 0" },
  ".cm-doc-prose table": { borderCollapse: "collapse", margin: "0 0 0.45em" },
  ".cm-doc-prose th, .cm-doc-prose td": { border: "1px solid #3c4060", padding: "1px 8px", textAlign: "left" },
  ".cm-doc-code, .cm-doc-pre": {
    fontFamily: "var(--code-font-family)",
    fontSize: "var(--code-font-size)",
    WebkitFontSmoothing: "var(--code-smoothing)",
    fontVariantLigatures: "var(--code-ligatures)",
    color: colors.fg,
  },
  ".cm-doc-code": { fontSize: "0.92em", backgroundColor: "#343647", borderRadius: "3px", padding: "0 3px" },
  ".cm-doc-pre": {
    lineHeight: "var(--code-line-height)",
    whiteSpace: "pre",
    overflowX: "auto",
    margin: "0.2em 0 0.45em",
    padding: "2px 8px",
    backgroundColor: "#2f3040",
    borderRadius: "3px",
  },
  ".cm-doc-codelink": { color: "#d6dbfa" },
  ".cm-doc-codelink.cm-doc-live": { color: "#8be9fd", cursor: "pointer", textDecoration: "underline", textDecorationColor: "#5c6a90", textUnderlineOffset: "3px" },
  ".cm-doc-codelink.cm-doc-live:hover": { textDecorationColor: "#8be9fd" },
  ".cm-doc-ext, .cm-doc-other": { color: "#d6dbfa" },
  ".cm-doc-url, .cm-doc-img": { color: "#7f86ad" },
  ".cm-doc-num": { position: "relative", display: "inline-block" },
  ".cm-doc-toggle": {
    position: "absolute",
    right: "calc(100% + 3px)",
    top: "0",
    color: "#5d6188",
    cursor: "pointer",
    fontFamily: "-apple-system, sans-serif",
    fontSize: "calc(11px * var(--code-scale, 1))",
  },
  ".cm-doc-toggle:hover": { color: colors.fg },
  ".cm-doc-toggle-raw": { color: "#8b8fb8" },
});

export const docTypeset = [docField, widgetNumber, toggleClicks, docTheme];

/** The blocks of a state (empty when typesetting is off). */
export function blocksOf(state: EditorState): { blocks: DocBlock[]; raw: (b: DocBlock) => boolean } | null {
  const v = state.field(docField, false);
  if (!v) return null;
  const typeset = new Set<number>();
  v.deco.between(0, state.doc.length, (from) => {
    typeset.add(from);
  });
  return { blocks: v.blocks, raw: (b) => !typeset.has(b.from) };
}

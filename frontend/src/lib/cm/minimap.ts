// The minimap right of the code: one row per source line, character cells as
// small bars in the highlighting colours, and a translucent box over what is
// on screen. The file's text is used only as coloured rectangles on a canvas;
// nothing of it goes into the DOM. Only the rows the map shows are drawn, so
// a redraw costs the same for 100 lines and for 10 000.
import { syntaxTree } from "@codemirror/language";
import { EditorView, ViewPlugin, type ViewUpdate } from "@codemirror/view";
import { highlightTree, tagHighlighter } from "@lezer/highlight";
import { bars, boxRect, dragTo, lineAtY, MAP_WIDTH, mapOffset, PAD, ROW, COL, rowsShown, type MapGeom } from "../minimap";
import { docRanges } from "./docComments";
import { problemColor, problemLines } from "./marks";
import { colors, highlightSpec } from "./theme";

// a highlighter whose "class" is the colour itself
const colorOf = tagHighlighter(highlightSpec.map((s) => ({ tag: s.tag, class: s.color })));

/** Counters for the size test (window.__minimapStats). */
export const minimapStats = { draws: 0, lastMs: 0, maxMs: 0, rows: 0 };

class Minimap {
  dom: HTMLDivElement;
  canvas: HTMLCanvasElement;
  box: HTMLDivElement;
  private frame = 0;
  private dirty = true;
  private drawnOffset = -1;
  private drawnH = 0;
  private drag: { y: number; scroll: number; boxH: number } | null = null;
  private onScroll = () => this.schedule(false);

  constructor(readonly view: EditorView) {
    this.dom = document.createElement("div");
    this.dom.className = "cm-minimap";
    this.dom.setAttribute("aria-hidden", "true");
    this.dom.dataset.testid = "minimap";
    this.canvas = document.createElement("canvas");
    this.box = document.createElement("div");
    this.box.className = "cm-minimap-box";
    this.dom.append(this.canvas, this.box);
    view.dom.append(this.dom);
    view.scrollDOM.addEventListener("scroll", this.onScroll, { passive: true });
    this.dom.addEventListener("mousedown", this.down);
    this.schedule(true);
  }

  update(u: ViewUpdate) {
    const tree = syntaxTree(u.startState) !== syntaxTree(u.state);
    if (u.docChanged || tree || problemLines(u.startState) !== problemLines(u.state)) this.schedule(true);
    else if (u.viewportChanged || u.geometryChanged || u.heightChanged) this.schedule(false);
  }

  schedule(dirty: boolean) {
    if (dirty) this.dirty = true;
    if (this.frame) return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      this.render();
    });
  }

  geom(): MapGeom {
    const s = this.view.scrollDOM;
    return { lines: this.view.state.doc.lines, mapH: s.clientHeight, scrollTop: s.scrollTop, scrollMax: Math.max(0, s.scrollHeight - s.clientHeight) };
  }

  /** First and last source line on screen (1-based). */
  visible(): { first: number; last: number } {
    const v = this.view;
    const top = v.scrollDOM.getBoundingClientRect().top - v.documentTop;
    const h = v.scrollDOM.clientHeight;
    const doc = v.state.doc;
    const first = doc.lineAt(v.lineBlockAtHeight(Math.max(0, top)).from).number;
    const lastBlock = v.lineBlockAtHeight(Math.max(0, top + h - 1));
    const last = doc.lineAt(Math.max(lastBlock.from, lastBlock.to)).number;
    return { first, last };
  }

  render() {
    const v = this.view;
    const s = v.scrollDOM;
    this.dom.style.top = `${s.offsetTop}px`;
    this.dom.style.height = `${s.clientHeight}px`;
    const g = this.geom();
    const offset = mapOffset(g);
    if (this.dirty || offset !== this.drawnOffset || g.mapH !== this.drawnH) this.draw(g, offset);
    const { first, last } = this.visible();
    const r = boxRect(first, last, offset);
    this.box.style.top = `${r.top}px`;
    this.box.style.height = `${r.height}px`;
    this.box.dataset.first = String(first);
    this.box.dataset.last = String(last);
  }

  private draw(g: MapGeom, offset: number) {
    const t0 = performance.now();
    this.dirty = false;
    this.drawnOffset = offset;
    this.drawnH = g.mapH;
    const dpr = window.devicePixelRatio || 1;
    const c = this.canvas;
    const w = Math.round(MAP_WIDTH * dpr), h = Math.round(g.mapH * dpr);
    if (c.width !== w || c.height !== h) {
      c.width = w;
      c.height = h;
      c.style.width = `${MAP_WIDTH}px`;
      c.style.height = `${g.mapH}px`;
    }
    const ctx = c.getContext("2d");
    if (!ctx) return;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, MAP_WIDTH, g.mapH);
    const state = this.view.state;
    const doc = state.doc;
    if (!doc.length) return;
    const { first, last } = rowsShown(offset, g.mapH, doc.lines);
    const from = doc.line(first).from, to = doc.line(last).to;
    // colour spans of the shown rows, by line
    type Span = { from: number; to: number; color: string };
    const spans = new Map<number, Span[]>();
    const docs = new Map<number, Span[]>();
    const put = (into: Map<number, Span[]>, a: number, b: number, color: string) => {
      for (let pos = a; pos < b; ) {
        const line = doc.lineAt(pos);
        const end = Math.min(b, line.to);
        if (end > pos) {
          let list = into.get(line.number);
          if (!list) into.set(line.number, (list = []));
          list.push({ from: pos - line.from, to: end - line.from, color });
        }
        pos = line.to + 1;
      }
    };
    highlightTree(syntaxTree(state), colorOf, (a, b, cls) => put(spans, a, b, cls.split(" ").pop()!), from, to);
    for (const r of docRanges(state, from, to)) put(docs, Math.max(r.from, from), Math.min(r.to, to), colors.doc);
    const tab = state.tabSize;
    const barH = Math.max(1, ROW - 0.5);
    let rows = 0;
    for (let n = first; n <= last; n++) {
      const text = doc.line(n).text;
      if (!text) continue;
      // a doc comment's colour wins over the comment colour under it
      const list = [...(docs.get(n) ?? []), ...(spans.get(n) ?? [])].sort((a, b) => a.from - b.from);
      const flat = flatten(list);
      const y = (n - 1) * ROW - offset;
      for (const b of bars(text.length > 400 ? text.slice(0, 400) : text, flat, colors.fg, tab)) {
        ctx.globalAlpha = 0.75;
        ctx.fillStyle = b.color;
        ctx.fillRect(PAD + b.col * COL, y, b.len * COL, barH);
      }
      rows++;
    }
    ctx.globalAlpha = 1;
    // errors at the right edge, where no code is drawn over them
    for (const [n, look] of problemLines(state)) {
      if (n < first || n > last) continue;
      ctx.fillStyle = problemColor[look];
      ctx.fillRect(MAP_WIDTH - 4, (n - 1) * ROW - offset - 0.5, 3, ROW + 1);
    }
    const ms = performance.now() - t0;
    minimapStats.draws++;
    minimapStats.lastMs = ms;
    minimapStats.maxMs = Math.max(minimapStats.maxMs, ms);
    minimapStats.rows = rows;
  }

  private down = (e: MouseEvent) => {
    if (e.button !== 0) return;
    e.preventDefault();
    const v = this.view;
    const rect = this.dom.getBoundingClientRect();
    const y = e.clientY - rect.top;
    const g = this.geom();
    const top = parseFloat(this.box.style.top) || 0;
    const boxH = parseFloat(this.box.style.height) || ROW;
    if (y < top || y > top + boxH) {
      // jump: the clicked line to the middle of the screen
      const n = lineAtY(y, mapOffset(g), g.lines);
      const block = v.lineBlockAt(v.state.doc.line(n).from);
      const s = v.scrollDOM;
      const docOffset = v.documentTop - s.getBoundingClientRect().top + s.scrollTop;
      s.scrollTop = Math.max(0, Math.min(g.scrollMax, block.top + docOffset - s.clientHeight / 2 + block.height / 2));
    }
    this.drag = { y, scroll: v.scrollDOM.scrollTop, boxH };
    window.addEventListener("mousemove", this.move);
    window.addEventListener("mouseup", this.up);
    this.schedule(false);
  };

  private move = (e: MouseEvent) => {
    if (!this.drag) return;
    const y = e.clientY - this.dom.getBoundingClientRect().top;
    this.view.scrollDOM.scrollTop = dragTo(this.drag.scroll, y - this.drag.y, this.geom(), this.drag.boxH);
  };

  private up = () => {
    this.drag = null;
    window.removeEventListener("mousemove", this.move);
    window.removeEventListener("mouseup", this.up);
  };

  destroy() {
    cancelAnimationFrame(this.frame);
    this.up();
    this.view.scrollDOM.removeEventListener("scroll", this.onScroll);
    this.dom.remove();
  }
}

/** Overlapping spans sorted by start: the earlier-listed one wins where they overlap. */
function flatten(list: { from: number; to: number; color: string }[]): { from: number; to: number; color: string }[] {
  const out: { from: number; to: number; color: string }[] = [];
  let at = 0;
  for (const s of list) {
    const from = Math.max(s.from, at);
    if (from >= s.to) continue;
    out.push({ from, to: s.to, color: s.color });
    at = s.to;
  }
  return out;
}

export const minimap = [
  ViewPlugin.fromClass(Minimap),
  EditorView.editorAttributes.of({ class: "cm-with-minimap" }),
  EditorView.theme({
    "&.cm-with-minimap .cm-scroller": { marginRight: `${MAP_WIDTH}px` },
    ".cm-minimap": {
      position: "absolute",
      right: "0",
      width: `${MAP_WIDTH}px`,
      zIndex: "260",
      overflow: "hidden",
      cursor: "default",
      borderLeft: "1px solid #33354a",
      boxSizing: "border-box",
    },
    ".cm-minimap canvas": { display: "block" },
    ".cm-minimap-box": {
      position: "absolute",
      left: "0",
      right: "0",
      backgroundColor: "rgba(200, 204, 230, 0.12)",
      borderTop: "1px solid rgba(200, 204, 230, 0.18)",
      borderBottom: "1px solid rgba(200, 204, 230, 0.18)",
      boxSizing: "border-box",
    },
    ".cm-minimap:hover .cm-minimap-box": { backgroundColor: "rgba(200, 204, 230, 0.18)" },
  }),
];

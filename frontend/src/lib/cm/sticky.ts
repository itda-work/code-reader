// Sticky scopes: the declaration lines that hold the line at the top of the
// code stay on top while one scrolls down. Made from the syntax tree only, so
// it works with no language server, in a folder not trusted, and in any
// language whose grammar names its scopes below. The rows are an overlay over
// the code: they cover the top lines and move nothing.
import type { EditorState } from "@codemirror/state";
import { EditorView, ViewPlugin, type ViewUpdate } from "@codemirror/view";
import { syntaxTree } from "@codemirror/language";
import { highlightTree } from "@lezer/highlight";
import { cutAt, LINE_DRAWN, signed } from "../paint";
import { colors, highlight } from "./theme";

/** Syntax nodes that are scopes (Rust, Python, and a few other grammars). */
export const SCOPE_NODES = new Set([
  // Rust
  "FunctionItem", "ImplItem", "TraitItem", "StructItem", "EnumItem", "UnionItem", "ModItem", "ForeignModItem",
  // Python
  "FunctionDefinition", "ClassDefinition",
  // JavaScript, TypeScript, Go, and others with the same names
  "FunctionDeclaration", "ClassDeclaration", "MethodDeclaration", "InterfaceDeclaration", "EnumDeclaration",
  "ModuleDeclaration", "NamespaceDeclaration", "FunctionDecl", "MethodDecl",
  // Go: one type, also inside type ( ... )
  "TypeSpec",
]);

export const MAX_ROWS = 5;

/** 1-based first lines of the scopes holding the start of 1-based line `line`
 * and starting above it, outermost first; at most MAX_ROWS (the innermost). */
export function scopesAt(state: EditorState, line: number): number[] {
  const doc = state.doc;
  if (line < 1 || line > doc.lines) return [];
  const l = doc.line(line);
  // the first non-space character, so that the indentation of a line counts as inside
  const text = l.text;
  const lead = text.length - text.trimStart().length;
  const pos = l.from + Math.min(lead, text.length);
  const out: number[] = [];
  for (let n: any = syntaxTree(state).resolveInner(pos, 1); n; n = n.parent) {
    if (!SCOPE_NODES.has(n.name)) continue;
    const start = doc.lineAt(n.from).number;
    if (start < line && n.to > l.from) out.unshift(start);
  }
  return out.slice(-MAX_ROWS);
}

/**
 * How much of the top the sticky rows would cover with 1-based `line` at the
 * top (0 when sticky scopes are not shown): a line put "at the top" for the
 * reader goes this far down, so the rows do not hide it.
 */
export function stickyCover(view: EditorView, line: number): number {
  if (!view.dom.querySelector(".cm-sticky")) return 0;
  return scopesAt(view.state, line).length * view.defaultLineHeight;
}

class Sticky {
  dom: HTMLDivElement;
  rows: number[] = [];
  private frame = 0;
  private onScroll = () => this.schedule();

  constructor(readonly view: EditorView) {
    this.dom = document.createElement("div");
    this.dom.className = "cm-sticky";
    this.dom.setAttribute("aria-hidden", "true");
    this.dom.addEventListener("mousedown", (e) => {
      const row = (e.target as HTMLElement).closest<HTMLElement>(".cm-sticky-row");
      if (!row || e.button !== 0) return;
      e.preventDefault();
      const n = Number(row.dataset.line);
      const line = view.state.doc.line(Math.min(n, view.state.doc.lines));
      view.dispatch({ selection: { anchor: line.from }, effects: EditorView.scrollIntoView(line.from, { y: "start", yMargin: 0 }) });
    });
    view.dom.append(this.dom);
    view.scrollDOM.addEventListener("scroll", this.onScroll, { passive: true });
    this.schedule();
  }

  update(u: ViewUpdate) {
    if (u.docChanged || u.viewportChanged || u.geometryChanged || u.heightChanged ||
        syntaxTree(u.startState) !== syntaxTree(u.state)) this.schedule();
  }

  schedule() {
    if (this.frame) return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      this.render();
    });
  }

  /** The 1-based line drawn k line heights below the top of the scroller. */
  private lineBelow(k: number): number {
    const v = this.view;
    const lh = v.defaultLineHeight;
    const y = v.scrollDOM.getBoundingClientRect().top - v.documentTop + k * lh + lh / 2;
    const block = v.lineBlockAtHeight(Math.max(0, y));
    return v.state.doc.lineAt(block.from).number;
  }

  render() {
    const v = this.view;
    let rows: number[] = [];
    // The rows cover the top lines, so the scopes are those of the first line
    // below them; settle on a count that agrees with itself.
    for (let k = 0, i = 0; i < MAX_ROWS + 2; i++) {
      rows = scopesAt(v.state, this.lineBelow(k));
      if (rows.length === k) break;
      k = rows.length;
    }
    const same = rows.length === this.rows.length && rows.every((r, i) => r === this.rows[i]);
    this.rows = rows;
    this.dom.style.display = rows.length ? "" : "none";
    if (!rows.length) return;
    // place over the scroller (below any top panel), leaving the scrollbar free
    const s = v.scrollDOM;
    this.dom.style.top = `${s.offsetTop}px`;
    this.dom.style.right = `${v.dom.clientWidth - (s.offsetLeft + s.clientWidth)}px`;
    const gutters = v.dom.querySelector<HTMLElement>(".cm-gutters");
    const gw = gutters?.offsetWidth ?? 0;
    const firstLine = v.contentDOM.querySelector<HTMLElement>(".cm-line");
    const pad = firstLine ? parseFloat(getComputedStyle(firstLine).paddingLeft) : 0;
    const left = v.contentDOM.getBoundingClientRect().left - v.dom.getBoundingClientRect().left + pad;
    // the number sits where the line numbers are; the fold column stays blank
    const nums = v.dom.querySelector<HTMLElement>(".cm-lineNumbers");
    const numRight = nums ? nums.getBoundingClientRect().right - v.dom.getBoundingClientRect().left : gw;
    this.dom.style.setProperty("--sticky-gutter", `${gw}px`);
    this.dom.style.setProperty("--sticky-num-pad", `${Math.max(0, gw - numRight) + 8}px`);
    this.dom.style.setProperty("--sticky-left", `${left}px`);
    if (same && this.dom.childElementCount === rows.length) return;
    this.dom.replaceChildren(...rows.map((n) => this.row(n)));
  }

  private row(n: number): HTMLElement {
    const v = this.view;
    const line = v.state.doc.line(n);
    const row = document.createElement("div");
    row.className = "cm-sticky-row";
    row.dataset.line = String(n);
    row.title = `${n}번 줄로 가기`;
    const num = document.createElement("span");
    num.className = "cm-sticky-num";
    num.textContent = String(n);
    const code = document.createElement("span");
    code.className = "cm-sticky-code";
    // the same highlighting classes as the code itself, and the same signs
    let at = line.from;
    const end = line.from + cutAt(line.text, LINE_DRAWN);
    const text = (from: number, to: number) => signed(line.text, from - line.from, to - line.from);
    const put = (from: number, to: number, cls: string) => {
      if (from > at) code.append(text(at, from));
      const s = document.createElement("span");
      if (cls) s.className = cls;
      s.textContent = text(from, to);
      code.append(s);
      at = to;
    };
    highlightTree(syntaxTree(v.state), highlight, (from, to, cls) => put(Math.max(from, line.from), Math.min(to, end), cls), line.from, end);
    if (at < end) code.append(text(at, end));
    row.append(code, num);
    return row;
  }

  destroy() {
    cancelAnimationFrame(this.frame);
    this.view.scrollDOM.removeEventListener("scroll", this.onScroll);
    this.dom.remove();
  }
}

export const stickyScopes = [
  ViewPlugin.fromClass(Sticky),
  EditorView.theme({
    ".cm-sticky": {
      position: "absolute",
      left: "0",
      zIndex: "250", // above the gutters (200)
      backgroundColor: colors.bg,
      borderBottom: "1px solid #3a3c4e",
      boxShadow: "0 2px 4px rgba(0, 0, 0, 0.25)",
      overflow: "hidden",
      // the code face's metrics (they are set on .cm-scroller, not on the editor)
      fontFamily: "var(--code-font-family)",
      fontSize: "var(--code-font-size)",
      lineHeight: "var(--code-line-height)",
      WebkitFontSmoothing: "var(--code-smoothing)",
      fontVariantLigatures: "var(--code-ligatures)",
      fontKerning: "none",
      letterSpacing: "normal",
    },
    ".cm-sticky-row": {
      position: "relative",
      height: "var(--code-line-height)",
      whiteSpace: "pre",
      cursor: "pointer",
      color: colors.fg,
    },
    ".cm-sticky-row:hover": { backgroundColor: "#323444" },
    ".cm-sticky-code": { position: "absolute", left: "var(--sticky-left)", top: "0" },
    ".cm-sticky-num": {
      position: "absolute",
      left: "0",
      top: "0",
      width: "var(--sticky-gutter)",
      boxSizing: "border-box",
      paddingRight: "var(--sticky-num-pad)",
      textAlign: "right",
      color: colors.gutter,
    },
    ".cm-sticky-row .cm-sticky-num": { backgroundColor: colors.bg },
    ".cm-sticky-row:hover .cm-sticky-num": { backgroundColor: "#323444" },
  }),
];

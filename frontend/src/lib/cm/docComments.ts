// Doc comments get their own colour, apart from ordinary comments:
// Rust `///`, `//!`, `/** */`, `/*! */`, and Python docstrings (a string that is
// the first statement of a module, class or function body).
import { syntaxTree } from "@codemirror/language";
import type { EditorState, Range } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, ViewPlugin, type ViewUpdate } from "@codemirror/view";
import type { SyntaxNode } from "@lezer/common";

export function isRustDoc(text: string): boolean {
  if (text.startsWith("//!")) return true;
  if (text.startsWith("///")) return !text.startsWith("////");
  if (text.startsWith("/*!")) return true;
  if (text.startsWith("/**")) return !text.startsWith("/***") && text !== "/**/";
  return false;
}

const SKIP = new Set([":", "Comment", "newline", "indent"]);

export function isDocstring(node: SyntaxNode): boolean {
  const stmt = node.parent;
  if (!stmt || stmt.name !== "ExpressionStatement" || stmt.firstChild?.name !== "String") return false;
  if (stmt.firstChild.to !== stmt.to) return false; // "a" + b is not a docstring
  const body = stmt.parent;
  if (!body || (body.name !== "Body" && body.name !== "Script")) return false;
  // back from the string, not from the start: a body may begin with any number of comments
  for (let c = stmt.prevSibling; c; c = c.prevSibling) if (!SKIP.has(c.name)) return false;
  return true;
}

/** Ranges of doc comments between from and to. */
export function docRanges(state: EditorState, from = 0, to = state.doc.length): { from: number; to: number }[] {
  const out: { from: number; to: number }[] = [];
  syntaxTree(state).iterate({
    from,
    to,
    enter(n) {
      if (n.name === "LineComment" || n.name === "BlockComment") {
        if (isRustDoc(state.sliceDoc(n.from, Math.min(n.to, n.from + 4)))) out.push({ from: n.from, to: n.to });
        return false;
      }
      if (n.name === "String" && isDocstring(n.node)) {
        out.push({ from: n.from, to: n.to });
        return false;
      }
    },
  });
  return out;
}

const mark = Decoration.mark({ class: "cm-doc-comment" });

function build(view: EditorView): DecorationSet {
  const ranges: Range<Decoration>[] = [];
  for (const { from, to } of view.visibleRanges) {
    for (const r of docRanges(view.state, from, to)) ranges.push(mark.range(r.from, r.to));
  }
  return Decoration.set(ranges, true);
}

export const docComments = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet;
    constructor(view: EditorView) {
      this.decorations = build(view);
    }
    update(u: ViewUpdate) {
      if (u.docChanged || u.viewportChanged || syntaxTree(u.startState) !== syntaxTree(u.state)) {
        this.decorations = build(u.view);
      }
    }
  },
  { decorations: (v) => v.decorations },
);

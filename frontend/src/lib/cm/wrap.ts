// Wrapping long lines of prose files at the window width. Only prose files get
// it (CodeView decides from the file name); code keeps one line per row. A
// wrapped continuation has no line number (CodeMirror numbers lines, not rows)
// and, for list items and quotes, starts under the text after the bullet.
import { RangeSetBuilder } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, ViewPlugin, type ViewUpdate } from "@codemirror/view";
import { hangingIndent } from "../prose";

const cache = new Map<number, Decoration>();
function hang(cols: number): Decoration {
  let d = cache.get(cols);
  if (!d) {
    d = Decoration.line({
      attributes: { style: `padding-left:calc(var(--line-pad-left) + ${cols}ch);text-indent:-${cols}ch` },
    });
    cache.set(cols, d);
  }
  return d;
}

function build(view: EditorView): DecorationSet {
  const b = new RangeSetBuilder<Decoration>();
  const doc = view.state.doc;
  const tab = view.state.tabSize;
  for (const { from, to } of view.visibleRanges) {
    for (let pos = from; pos <= to; ) {
      const line = doc.lineAt(pos);
      // a bullet is within the first few hundred characters; do not scan a 200 KB line
      const cols = hangingIndent(line.text.slice(0, 200), tab);
      if (cols) b.add(line.from, line.from, hang(cols));
      pos = line.to + 1;
    }
  }
  return b.finish();
}

const hanging = ViewPlugin.fromClass(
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

/**
 * Rows break between words, also in Korean (whose syllables the browser
 * would otherwise break between); a word or address wider than the window
 * still breaks where it must.
 */
const wordRows = EditorView.theme({
  "& .cm-content.cm-lineWrapping": { wordBreak: "keep-all", overflowWrap: "anywhere" },
});

export const proseWrap = [EditorView.lineWrapping, hanging, wordRows];

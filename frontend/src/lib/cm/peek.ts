// The peek: a block under the caret's line that shows a definition or the
// uses without leaving the place. The block is a widget whose DOM the peek
// box (lib/peek.ts) owns; this field only says under which line it sits.
// Lines above it, the caret's line included, do not move.
import { StateEffect, StateField } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, WidgetType } from "@codemirror/view";

export interface PeekHost {
  id: number;
  dom: HTMLElement;
  /** expected height in px (before it is measured) */
  height(): number;
}

class PeekWidget extends WidgetType {
  constructor(readonly host: PeekHost) {
    super();
  }
  eq(o: PeekWidget) {
    return o.host.id === this.host.id;
  }
  toDOM() {
    return this.host.dom;
  }
  get estimatedHeight() {
    return this.host.height();
  }
  ignoreEvent() {
    return true;
  }
  destroy() {}
}

/** Open a peek under the 1-based line (null closes it). */
export const setPeek = StateEffect.define<{ line: number; host: PeekHost } | null>();

export const peekField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(d, tr) {
    d = d.map(tr.changes);
    for (const e of tr.effects) {
      if (!e.is(setPeek)) continue;
      if (!e.value) d = Decoration.none;
      else {
        const line = tr.state.doc.line(Math.max(1, Math.min(e.value.line, tr.state.doc.lines)));
        d = Decoration.set([Decoration.widget({ widget: new PeekWidget(e.value.host), block: true, side: 1 }).range(line.to)]);
      }
    }
    return d;
  },
  provide: (f) => EditorView.decorations.from(f),
});

export const peekTheme = EditorView.theme({
  ".cm-peek": {
    contain: "inline-size",
    margin: "2px 16px 4px var(--line-pad-left)",
    border: "1px solid #4a4f78",
    borderRadius: "4px",
    backgroundColor: "#22232d",
    overflow: "hidden",
    outline: "none",
    whiteSpace: "normal",
  },
  ".cm-peek:focus": { borderColor: "#6d74b0" },
  ".cm-peek-head": {
    height: "var(--code-line-height)",
    lineHeight: "var(--code-line-height)",
    padding: "0 10px",
    fontFamily: "-apple-system, sans-serif",
    fontSize: "12px",
    color: "#c9d0f5",
    backgroundColor: "#2d2f3f",
    cursor: "pointer",
    overflow: "hidden",
    textOverflow: "ellipsis",
    whiteSpace: "nowrap",
  },
  ".cm-peek-head:hover": { textDecoration: "underline" },
  ".cm-peek-head.stale": { color: "#ffb86c" },
  ".cm-peek-body": { display: "flex", overflow: "hidden" },
  ".cm-peek-list": {
    width: "240px",
    flexShrink: "0",
    overflowY: "auto",
    borderRight: "1px solid #3a3c4e",
    fontFamily: "-apple-system, sans-serif",
    fontSize: "12px",
  },
  ".cm-peek-row": { padding: "2px 8px", whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis", cursor: "pointer", color: "#a3a4b7" },
  ".cm-peek-row.on": { backgroundColor: "#44475a", color: "#f8f8f3" },
  ".cm-peek-code": { flex: "1", minWidth: "0", height: "100%" },
  ".cm-peek-note": { padding: "0 10px", fontFamily: "-apple-system, sans-serif", fontSize: "12px", color: "#a3a4b7", lineHeight: "var(--code-line-height)" },
});

// The peek: a block under the caret's line that shows a definition or the
// uses without leaving the place. The block is a widget whose DOM the peek
// box (lib/peek.ts) owns; this field only says under which line it sits.
// Lines above it, the caret's line included, do not move.
import { StateEffect, StateField } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, WidgetType } from "@codemirror/view";
import { stickyCover } from "./sticky";

export interface PeekHost {
  id: number;
  dom: HTMLElement;
  /** expected height in px (before it is measured) */
  height(): number;
}

/**
 * Space between the box and the code above and below it. It is padding of an
 * outer element, not the box's margin: CodeMirror measures a block widget by
 * its border box, so a vertical margin is height it never counts, and every
 * line number under the box would sit that much above its line.
 */
const SPACE_ABOVE = 2, SPACE_BELOW = 4;

class PeekWidget extends WidgetType {
  private seen = new WeakMap<HTMLElement, ResizeObserver>();
  constructor(readonly host: PeekHost) {
    super();
  }
  eq(o: PeekWidget) {
    return o.host.id === this.host.id;
  }
  toDOM(view: EditorView) {
    const wrap = document.createElement("div");
    wrap.className = "cm-peek-wrap";
    wrap.append(this.host.dom);
    // The box's content is drawn after it is placed (the answer and the small
    // code view come later) and CodeMirror does not see size changes inside a
    // widget: measure again, and show the box if it grew past the bottom.
    let last = -1;
    const ro = new ResizeObserver(() => {
      const h = wrap.offsetHeight;
      if (h === last || !wrap.isConnected) return;
      last = h;
      view.requestMeasure();
      reveal(view, wrap);
    });
    ro.observe(wrap);
    this.seen.set(wrap, ro);
    return wrap;
  }
  get estimatedHeight() {
    return this.host.height() + SPACE_ABOVE + SPACE_BELOW;
  }
  ignoreEvent() {
    return true;
  }
  destroy(dom: HTMLElement) {
    this.seen.get(dom)?.disconnect();
  }
}

/**
 * When the box runs past the bottom of the screen, scroll by the least that
 * shows its bottom; the caret line (just above the box) stays on screen, at
 * the top when the box is taller than the screen. Done with a scroll effect,
 * so the reading-line hold (keepTop) takes the new place as the reader's.
 */
function reveal(view: EditorView, wrap: HTMLElement) {
  view.requestMeasure({
    read(v) {
      // the caret line: the one the peek sits under
      let at = -1;
      v.state.field(peekField).between(0, v.state.doc.length, (from) => {
        at = from;
      });
      if (at < 0) return null;
      const from = v.state.doc.lineAt(at).from;
      const c = v.coordsAtPos(from, 1);
      if (!c) return null;
      const s = v.scrollDOM.getBoundingClientRect();
      const over = wrap.getBoundingClientRect().bottom - (s.top + v.scrollDOM.clientHeight);
      if (over <= 0.5) return null;
      // the caret line stays below the sticky rows that would hold it
      return { from, margin: Math.max(stickyCover(v, v.state.doc.lineAt(at).number), c.top - s.top - over) };
    },
    write(m, v) {
      if (!m) return;
      setTimeout(() => v.dispatch({ effects: EditorView.scrollIntoView(m.from, { y: "start", yMargin: m.margin }) }));
    },
  });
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
  ".cm-peek-wrap": {
    padding: `${SPACE_ABOVE}px 16px ${SPACE_BELOW}px var(--line-pad-left)`,
  },
  ".cm-peek": {
    contain: "inline-size",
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
    fontSize: "calc(12px * var(--code-scale, 1))",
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
    width: "calc(240px * var(--code-scale, 1))",
    flexShrink: "0",
    overflowY: "auto",
    borderRight: "1px solid #3a3c4e",
    fontFamily: "-apple-system, sans-serif",
    fontSize: "calc(12px * var(--code-scale, 1))",
  },
  ".cm-peek-row": { padding: "2px 8px", whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis", cursor: "pointer", color: "#a3a4b7" },
  ".cm-peek-row.on": { backgroundColor: "#44475a", color: "#f8f8f3" },
  ".cm-peek-code": { flex: "1", minWidth: "0", height: "100%" },
  ".cm-peek-note": { padding: "0 10px", fontFamily: "-apple-system, sans-serif", fontSize: "calc(12px * var(--code-scale, 1))", color: "#a3a4b7", lineHeight: "var(--code-line-height)" },
});

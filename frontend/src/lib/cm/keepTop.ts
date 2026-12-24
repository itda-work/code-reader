// Keep the line at the top of the screen where it is, to the pixel, when the
// heights above it change: a doc comment block opens, closes or is redrawn
// from new text, typesetting or wrapping is switched, a peek opens or closes.
// CodeMirror keeps a scroll anchor itself but lets differences up to one
// pixel pass, and a block's height is first a guess that is corrected once
// it is measured; this plugin holds the anchor through those corrections.
// It does nothing when the reader or a jump scrolled.
import { type ChangeDesc, MapMode, type Text } from "@codemirror/state";
import { EditorView, ViewPlugin, type ViewUpdate } from "@codemirror/view";

const scrollEffect = (EditorView.scrollIntoView(0) as unknown as { type: unknown }).type;
const HOLD_MS = 700;

/**
 * Where the line that begins at pos begins once the text is now. It goes by
 * its first letter, so what comes in right before it pushes it down, and when
 * it becomes several lines it is the first of them. When that letter is gone,
 * it is the first line of what took its place.
 */
export function lineAfter(pos: number, changes: ChangeDesc, now: Text): number {
  return now.lineAt(changes.mapPos(pos, 1, MapMode.TrackAfter) ?? changes.mapPos(pos, -1)).from;
}

class KeepTop {
  private anchor: { pos: number; off: number; h: number } | null = null;
  /** the letters change size: what is hidden of the top line grows with it */
  private scaled = false;
  private holdUntil = 0;
  private stop = () => {
    this.holdUntil = 0;
  };
  private onScroll = () => {
    if (performance.now() >= this.holdUntil) this.record();
  };

  /** Every height is about to change with the size of the letters: hold the line at the top. */
  hold() {
    this.holdUntil = performance.now() + HOLD_MS;
    this.scaled = true;
    this.correct();
  }

  constructor(readonly view: EditorView) {
    const s = view.scrollDOM;
    s.addEventListener("scroll", this.onScroll, { passive: true });
    for (const t of ["wheel", "mousedown", "keydown", "touchstart"]) s.addEventListener(t, this.stop, { passive: true });
    this.record();
  }

  update(u: ViewUpdate) {
    if (this.anchor && u.docChanged) this.anchor = { ...this.anchor, pos: lineAfter(this.anchor.pos, u.changes, u.state.doc) };
    const scrolled = u.transactions.some((tr) => tr.scrollIntoView || tr.effects.some((e) => (e as unknown as { type: unknown }).type === scrollEffect));
    if (scrolled) {
      this.holdUntil = 0;
      this.record();
      return;
    }
    const layout = u.docChanged || u.transactions.some((tr) => tr.reconfigured || tr.effects.length > 0);
    if (layout && u.heightChanged) this.holdUntil = performance.now() + HOLD_MS;
    if (performance.now() < this.holdUntil && (u.heightChanged || u.geometryChanged || layout)) this.correct();
    else if (u.heightChanged || u.geometryChanged) this.record();
  }

  /** The document height at the top of the scroller. */
  private docY(v: EditorView) {
    return v.scrollDOM.scrollTop - v.documentPadding.top;
  }

  private frame = 0;
  private want: "record" | "correct" = "record";

  /**
   * Work in an animation frame registered after the update, so it runs after
   * CodeMirror's own measure (and its own anchor step) in the same frame, when
   * the layout may be read and the height map is current.
   */
  private later(what: "record" | "correct") {
    if (what === "correct" || !this.frame) this.want = what;
    if (this.frame) return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      const v = this.view;
      if (this.want === "correct" && this.anchor && this.anchor.pos <= v.state.doc.length) {
        const a = this.anchor;
        const b = v.lineBlockAt(a.pos);
        const d = b.top - (this.scaled && a.h ? a.off * (b.height / a.h) : a.off) - this.docY(v);
        if (Math.abs(d) > 0.01) v.scrollDOM.scrollTop += d;
        return;
      }
      const y = this.docY(v);
      const b = v.lineBlockAtHeight(Math.max(0, y));
      this.scaled = false;
      this.anchor = { pos: b.from, off: b.top - y, h: b.height };
    });
  }

  record() {
    this.later("record");
  }

  private correct() {
    if (!this.anchor) return this.record();
    this.later("correct");
  }

  destroy() {
    cancelAnimationFrame(this.frame);
    const s = this.view.scrollDOM;
    s.removeEventListener("scroll", this.onScroll);
    for (const t of ["wheel", "mousedown", "keydown", "touchstart"]) s.removeEventListener(t, this.stop);
  }
}

export const keepTop = ViewPlugin.fromClass(KeepTop);

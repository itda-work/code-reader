// The place on screen that was gone to: a background, no change to metrics.
//   - A jump marks the letters it selects (cm-target).
//   - Lines an answer led to are painted as lines (cm-target-only), under all
//     that is drawn on letters: what the reader selects, what is found, the
//     same name. So nothing here has to know what is selected, and neither can
//     hide the other.
import { MapMode, type Range, StateEffect, StateField, type Transaction } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, layer, RectangleMarker } from "@codemirror/view";
import type { Question } from "../bridge/types";

/** What is selected on screen; hand: by the reader (byHand). */
export type Picked = NonNullable<Question["selection"]> & { hand: boolean };

export interface Target {
  from: number;
  to: number;
  /**
   * It is only painted, in a colour of its own (theme.ts), and the selection
   * stays where it is. A doc comment
   * drawn as prose (docTypeset.ts) shows its lines while they are painted, as it
   * does for a selection that touches it.
   */
  only?: boolean;
}

export const setTarget = StateEffect.define<Target | null>({
  map: (t, ch) => t && { ...t, from: ch.mapPos(t.from), to: ch.mapPos(t.to) },
});

/**
 * Whether the reader selected what is selected: with the mouse, the keys, ⌘A, the menu. What a jump selects (the name
 * it comes to) and what ⌘F finds only point: they go along with a question while they are in sight, do not keep a
 * place of an answer from opening, and give way to one that does. What is not known to be the reader's, only points.
 */
export const byHand = StateField.define<boolean>({
  create: () => false,
  update: (was, tr) => (tr.selection ? !tr.selection.main.empty && tr.isUserEvent("select") && !tr.isUserEvent("select.search") : was && !tr.newSelection.main.empty),
});

const letters = Decoration.mark({ class: "cm-target" });
const whole = Decoration.line({ class: "cm-target cm-target-only" });

/**
 * Each painted line goes by its end when the file changes: at its start another
 * line can be put in, or the one before it taken out. With its end it is gone.
 */
function moved(deco: DecorationSet, tr: Transaction): DecorationSet {
  if (deco.iter().value !== whole) return deco.map(tr.changes);
  const { doc } = tr.startState, at: Range<Decoration>[] = [];
  deco.between(0, doc.length, (from) => {
    const l = doc.lineAt(from), end = tr.changes.mapPos(l.to, l.length ? -1 : 1, MapMode.TrackAfter);
    if (end !== null) at.push(whole.range(tr.state.doc.lineAt(end).from));
  });
  return Decoration.set(at);
}

export const targetField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(deco, tr) {
    if (tr.docChanged) deco = moved(deco, tr);
    // a jump's mark is as grey as what is selected: it goes when the reader selects something else
    if (tr.selection && !tr.newSelection.main.empty && deco.iter().value === letters) deco = Decoration.none;
    for (const e of tr.effects) {
      if (!e.is(setTarget)) continue;
      const t = e.value, at: Range<Decoration>[] = [];
      if (t?.only) {
        const { doc } = tr.state, last = doc.lineAt(t.to).number;
        for (let n = doc.lineAt(t.from).number; n <= last; n++) at.push(whole.range(doc.line(n).from));
      } else if (t && t.to > t.from) at.push(letters.range(t.from, t.to));
      deco = Decoration.set(at);
    }
    return deco;
  },
  provide: (f) => [byHand, EditorView.decorations.from(f)],
});

/**
 * What is selected, behind the lines and their letters. The page draws no
 * selection in the code (app.css: user-select), and what is selected goes along
 * with a question typed elsewhere.
 */
export const picked = layer({
  above: false,
  class: "cm-picked-layer",
  markers: (view) => view.state.selection.ranges.flatMap((r) => (r.empty ? [] : RectangleMarker.forRange(view, "cm-picked", r))),
  update: (u) => u.docChanged || u.selectionSet || u.viewportChanged,
});

// Marks the other places of the name at the cursor, a moment after the
// selection came to rest. The language server is asked; until it answers, and
// where it has no answer, only the letters are compared.
import { EditorView } from "@codemirror/view";
import type { HighlightAnswer } from "../bridge/types";
import type { Lang, Spot } from "../nav";
import { isKeywordAt, letterNames, type NameMarks, namesText, serverNames, type Word, wordAt } from "../samename";
import { setNames } from "./marks";

export interface NameHooks {
  /** null: there is no server to ask */
  ask(at: Spot): Promise<HighlightAnswer | null>;
  on(): boolean;
  lang(): Lang;
  /** Words of prose are no names: do not compare letters. */
  prose(): boolean;
  /** the hash of the text on screen */
  hash(): string;
  /** what the status bar is to say, "" for nothing */
  say(text: string): void;
}

/** ms the selection rests before anything is looked for. */
const REST = 150;
/** ms the server has before the letters are shown in its place. */
const PATIENCE = 500;

export class SameNames {
  view: EditorView | null = null;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private slow: ReturnType<typeof setTimeout> | undefined;
  private gen = 0;
  private said = "";
  private marked = false;
  /** the reader put the cursor somewhere (a new file has it at its start) */
  private placed = false;

  constructor(private readonly hooks: NameHooks) {}

  readonly extension = EditorView.updateListener.of((u) => {
    if (u.selectionSet) this.placed = true;
    if (u.selectionSet || u.docChanged) this.later();
  });

  /** Another file: nothing is marked in it yet. */
  reset() {
    this.stop();
    this.placed = this.marked = false;
    this.tell("");
  }

  /** Ask again: the server's state or the setting changed. */
  refresh() {
    if (this.placed) this.later();
  }

  stop() {
    this.gen++;
    clearTimeout(this.timer);
    clearTimeout(this.slow);
  }

  private later() {
    this.stop();
    this.timer = setTimeout(() => this.look(), REST);
  }

  /** The name the selection is on: around the cursor, or the whole of what is selected. */
  private word(view: EditorView): Word | null {
    const s = view.state.selection.main;
    if (s.empty) return wordAt(view.state.doc, s.head);
    const w = wordAt(view.state.doc, s.from, 1);
    return w && w.from === s.from && w.to === s.to ? w : null;
  }

  private async look() {
    const view = this.view, my = this.gen;
    if (!view) return;
    const w = this.hooks.on() ? this.word(view) : null;
    if (!w || isKeywordAt(view.state, w, this.hooks.lang())) return this.mark(null);
    const doc = view.state.doc;
    const letters = () => this.mark(this.hooks.prose() ? null : letterNames(doc.toString(), w.text));
    this.slow = setTimeout(letters, PATIENCE);
    const l = doc.lineAt(w.from);
    const a = await this.hooks.ask({ line: l.number, col: w.from - l.from }).catch(() => null);
    if (my !== this.gen) return;
    clearTimeout(this.slow);
    const found = serverNames(a, this.hooks.hash(), (line, col) => {
      const at = doc.line(Math.max(1, Math.min(line, doc.lines)));
      return Math.min(at.to, at.from + Math.max(0, col));
    });
    if (found) this.mark(found);
    else letters();
  }

  private mark(m: NameMarks | null) {
    if (m || this.marked) this.view?.dispatch({ effects: setNames.of(m) });
    this.marked = !!m;
    this.tell(namesText(m));
  }

  private tell(text: string) {
    if (text === this.said) return;
    this.said = text;
    this.hooks.say(text);
  }
}

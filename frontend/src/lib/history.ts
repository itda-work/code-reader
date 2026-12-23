// Back/forward over (file, line) like a browser: going somewhere new drops the
// forward entries. The current entry's line is refreshed before leaving it, so
// coming back returns to where reading stopped. An entry can also carry the
// relation picture as it was (lib/graph.ts): going back brings the code place
// and the picture's centre, choice and unfolded branches back together.
import { sameView, type GraphView } from "./graph";

export interface Place {
  path: string;
  line: number; // 1-based top visible line
  target?: number; // for jumps: the line jumped to
  col?: number; // and its column
  graph?: GraphView; // the relation picture at this step, when one was open
}

export class History {
  private entries: Place[] = [];
  private index = -1;
  constructor(private readonly max = 200) {}

  get current(): Place | null {
    return this.entries[this.index] ?? null;
  }
  get canBack(): boolean {
    return this.index > 0;
  }
  get canForward(): boolean {
    return this.index < this.entries.length - 1;
  }

  /** Record that we went to `to`; `fromLine` is where the current entry was left. */
  visit(to: Place, fromLine?: number) {
    this.touch(fromLine);
    const cur = this.current;
    if (cur && cur.path === to.path) {
      cur.line = to.line;
      return;
    }
    this.entries.splice(this.index + 1);
    this.entries.push({ ...to });
    if (this.entries.length > this.max) this.entries.shift();
    this.index = this.entries.length - 1;
  }

  /** Record a jump (to a definition, a use): a new entry even in the same
   * file and even when the top line does not move (a short file); only a
   * repeated jump to the same target is not recorded twice. */
  jump(to: Place, fromLine?: number, leaving?: GraphView) {
    this.touch(fromLine);
    const cur = this.current;
    if (cur && leaving) cur.graph = leaving;
    if (cur && cur.path === to.path && cur.target !== undefined && cur.target === to.target && sameView(cur.graph, to.graph)) return;
    this.entries.splice(this.index + 1);
    this.entries.push({ ...to });
    if (this.entries.length > this.max) this.entries.shift();
    this.index = this.entries.length - 1;
  }

  back(fromLine?: number): Place | null {
    if (!this.canBack) return null;
    this.touch(fromLine);
    this.index--;
    return { ...this.entries[this.index] };
  }

  forward(fromLine?: number): Place | null {
    if (!this.canForward) return null;
    this.touch(fromLine);
    this.index++;
    return { ...this.entries[this.index] };
  }

  /** Put the picture on the current entry (the start of a picture). */
  setGraph(g: GraphView | undefined, at?: { line: number; col: number }) {
    const cur = this.current;
    if (!cur) return;
    cur.graph = g;
    if (at) {
      cur.target = at.line;
      cur.col = at.col;
    }
  }

  /** Update the current entry's line without moving. */
  touch(line?: number) {
    const cur = this.current;
    if (cur && line !== undefined) cur.line = line;
  }

  /** Take out the entries that can not be gone to any more; the one before them is then the current one (see `current`). */
  drop(gone: (path: string) => boolean) {
    const before = this.entries.slice(0, this.index + 1).filter((e) => !gone(e.path)).length;
    this.entries = this.entries.filter((e) => !gone(e.path));
    this.index = Math.min(this.entries.length - 1, Math.max(0, before - 1));
  }

  clear() {
    this.entries = [];
    this.index = -1;
  }
}

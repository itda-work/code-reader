// Back/forward over (file, line) like a browser: going somewhere new drops the
// forward entries. The current entry's line is refreshed before leaving it, so
// coming back returns to where reading stopped.

export interface Place {
  path: string;
  line: number; // 1-based top visible line
  target?: number; // for jumps: the line jumped to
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
  jump(to: Place, fromLine?: number) {
    this.touch(fromLine);
    const cur = this.current;
    if (cur && cur.path === to.path && cur.target !== undefined && cur.target === to.target) return;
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

  /** Update the current entry's line without moving. */
  touch(line?: number) {
    const cur = this.current;
    if (cur && line !== undefined) cur.line = line;
  }

  clear() {
    this.entries = [];
    this.index = -1;
  }
}

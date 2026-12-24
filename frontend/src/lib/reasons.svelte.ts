// What was written along with the change on screen, as the core tells it. Nothing
// is asked while the rows are off, and no answer is drawn but the one of the row
// that is on screen now, in the list and the text it was asked for.
import type { Backend, ChangeReasons, ChangeSet, Hunk } from "./bridge/types";
import { MAX_HUNKS } from "./hunks";

export interface Want {
  /** the list as it was given: another one, even of the same files, is asked again */
  set: ChangeSet;
  /** the row in the list */
  row: string;
  path: string;
  token: string;
  /** the declaration's name; "" for a file, or what is outside of any */
  name: string;
  hunks: Hunk[];
}

export interface ReasonHooks {
  /** the list that is on screen */
  set(): ChangeSet | null;
  rescan(): Promise<void>;
}

/** How often in a row the core may say that the list or the text is old. */
const OLD = 3;

/** The same question, whatever list it is of. */
export const sameText = (a: Want, b: Want) =>
  a.row === b.row && a.path === b.path && a.token === b.token && a.name === b.name && JSON.stringify(a.hunks) === JSON.stringify(b.hunks);
const failed = (reason: string): ChangeReasons => ({ state: "failed", reason, hunks: [], commits: [], tests: [], moreTests: 0 });

export class Reasons {
  /** ⌥⌘Y; for as long as the app runs */
  on = $state(false);
  /** the last answer and what it was to; null: on its way, or nothing is asked */
  answer: { to: Want; got: ChangeReasons } | null = $state.raw(null);
  private want: Want | null = null;
  private old = 0;

  constructor(private readonly backend: Pick<Backend, "changeReasons">, private readonly hooks: ReasonHooks) {}

  /** What the screen shows now; null for nothing to explain. */
  async ask(w: Want | null): Promise<void> {
    const was = this.want;
    if (w && was && w.set === was.set && sameText(w, was)) return;
    this.want = w;
    // a new list of the same text: what is there stays until the new answer is here
    if (!w || !was || !sameText(w, was)) {
      this.answer = null;
      this.old = 0;
    }
    if (!w) return;
    if (w.hunks.length > MAX_HUNKS) {
      this.answer = { to: w, got: failed(`바뀐 곳이 ${MAX_HUNKS.toLocaleString()}개를 넘어 찾지 않았습니다`) };
      return;
    }
    let a: ChangeReasons;
    try {
      a = await this.backend.changeReasons(w.set.id, w.path, w.token, w.name, w.hunks);
    } catch (e) {
      a = failed(String((e as Error)?.message ?? e));
    }
    if (w !== this.want || w.set !== this.hooks.set()) return;
    if (a.state !== "old") {
      this.old = 0;
      this.answer = { to: w, got: a };
    } else if (++this.old >= OLD) this.answer = { to: w, got: failed("파일이나 목록이 자꾸 바뀌었습니다") };
    else {
      await this.hooks.rescan(); // brings another list, and with it the next question
      if (w === this.want && w.set === this.hooks.set()) this.answer = { to: w, got: failed("목록을 새로 얻지 못했습니다") };
    }
  }
}

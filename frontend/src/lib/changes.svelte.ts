// The change inbox as the screen keeps it: what differs from the base, split
// into declarations, and which of them were read. The core lists the files
// and keeps the marks; the declarations are found here (lib/units.ts), one
// file at a time so that the screen never waits for all of them.
//
// While the inbox is open its rows stay where they are: a row that is no
// longer needed goes dim, a new file goes under "새로 들어옴".
//
// Commits are read in the same list. They have marks of their own, nothing in
// them moves, and the list of the work tree waits meanwhile as it was left.
import type { Backend, ChangedFile, ChangeSet, ChangeSides, CommitRow, FileMarks } from "./bridge/types";
import { sinceView, textOf, type SinceView } from "./changeview";
import { commitMarksFor, commitRows, marksFor, rowsOf, undoFor, type Row, type RowState } from "./readstate";
import { splitFile, TooLarge, type FileUnits } from "./units";

/** Files split without being asked for; the rest when they are opened. */
export const EAGER = 300;
/** Files whose text is kept; the others are asked for again. */
const KEPT = 16;
/** How long a change on screen must have been there before a mark counts for it. */
const SEEN_MS = 700;
const STALE = "방금 파일이 바뀌어 표시하지 않았습니다";

/** "left": it needed reading when the inbox was opened and does not any more. */
export type ShownState = RowState | "left";

export interface Shown {
  id: string;
  row: Row;
  state: ShownState;
  folded: boolean;
}

export type Section = "list" | "arrived" | "fold";

export class Entry {
  file: ChangedFile = $state.raw(null!);
  /** wait: not split yet; check: split, but the file may have moved since */
  status: "wait" | "check" | "split" | "failed" | "left" = $state("wait");
  reason = $state("");
  /** why it is one row and not split into declarations, or "" */
  large = $state("");
  sides: ChangeSides | null = $state.raw(null);
  units: FileUnits | null = $state.raw(null);
  marks: FileMarks = $state.raw({});
  shown: Shown[] = $state.raw([]);
  token = "";
  loading: Promise<void> | null = null;
  /** when the text on screen last became another one */
  movedAt = -Infinity;

  constructor(file: ChangedFile, readonly section: Section, readonly eager: boolean) {
    this.file = file;
  }
  get path() {
    return this.file.path;
  }
  /** The rows under the file's name. */
  get rows(): Shown[] {
    return this.section === "fold" ? this.shown : this.shown.filter((s) => !s.folded);
  }
}

export type Item =
  | { t: "file"; id: string; entry: Entry }
  | { t: "row"; id: string; entry: Entry; shown: Shown; far: boolean }
  | { t: "arrived"; id: string }
  | { t: "fold"; id: string; n: number };

export interface Counts {
  unread: number;
  read: number;
  unknown: number;
  /** files not split yet, and files being looked at again */
  waiting: number;
  checking: number;
  folded: number;
  skipped: number;
}

const CODE = /\.(rs|pyi?|pyw|go|[cm]?[jt]sx?|svelte|vue|c|h|cc|cpp|cxx|hpp|mm?|swift|java|kts?|scala|rb|php|cs|fs|sh|zsh|bash|lua|zig|ex|exs|erl|hs|ml|mli|sql|dart|r|jl|pl|css|scss|less)$/i;
const TEST = /(^|\/)(tests?|__tests__|testdata|specs?|e2e|fixtures?)\/|(^|\/)(test_[^/]*|conftest\.py)$|[._-](test|spec)s?\.[^/.]+$/i;

/** Source first, other text, then tests. */
export function rank(path: string): number {
  return TEST.test(path) ? 2 : CODE.test(path) ? 0 : 1;
}

/** Commits that follow each other; first is the oldest. */
export interface Range {
  /** all that were chosen, the newest first */
  all: CommitRow[];
  first: CommitRow;
  last: CommitRow;
  n: number;
}

/** What changed in the row the keys are on since it was read: being looked for, found, or why not. */
export type Since = { state: "wait" } | { state: "ok"; view: SinceView } | { state: "no"; reason: string };

/** The states a row can have after it was read once. */
const LATER = new Set<ShownState>(["again", "reverted", "gone"]);
/** The commits listed at first. */
export const FIRST_COMMITS = 100;

/** One list, as it is left and taken up again. */
interface View {
  set: ChangeSet | null;
  entries: Entry[];
  kept: Entry[];
  cursor: string;
  pane: boolean;
  foldOpen: boolean;
  before: Before;
}

/** By row: what the mark of its key held before the row was marked here. */
type Before = Map<string, string[]>;

const needs = (s: Shown) => !s.folded && (s.state === "unread" || s.state === "again" || s.state === "reverted" || s.state === "gone");
export const needsReading = needs;
const under = (m: FileMarks, base: string) => Object.values(m).some((x) => x.base === base);
const sameFile = (a: ChangedFile, b: ChangedFile) => a.kind === b.kind && a.oldPath === b.oldPath && a.fold === b.fold && a.reason === b.reason;
const message = (e: unknown) => String((e as Error)?.message ?? e);
const rowId = (e: Entry, s: Shown) => `r\n${e.path}\n${s.id}`;
export const fileId = (e: Entry) => `f\n${e.path}`;

export interface Hooks {
  say(msg: string): void;
  /** What was said is not true any more. */
  unsay?(msg: string): void;
  /** Lets the screen draw between two files. */
  pause?(): Promise<void>;
  now?(): number;
}

export class Changes {
  open = $state(false);
  /** the change pane covers the code */
  pane = $state(false);
  set: ChangeSet | null = $state.raw(null);
  scanning = $state(false);
  error = $state("");
  entries: Entry[] = $state.raw([]);
  foldOpen = $state(false);
  /** the item the keys are on */
  cursor = $state("");
  commits: CommitRow[] | null = $state.raw(null);
  /** the long list of commits was asked for */
  more = $state(false);
  menu = $state(false);
  /** why the menu has no commits to choose from, or "" */
  noCommits = $state("");
  /** commits read to their end one by one in this run, as far as is known without looking */
  done: ReadonlySet<string> = $state.raw(new Set());
  /** the commits that are read; null: the work tree */
  range: Range | null = $state.raw(null);
  /** for a row that was read once and is open again; null for any other */
  since: Since | null = $state.raw(null);
  /** the row that is shown from the base although it can be shown since it was read */
  private based = $state("");
  /** bytes of the texts kept */
  sizes: { here: number; all: number } | null = $state.raw(null);
  /** paths whose rows are on screen: split first */
  visible: string[] = [];

  private gen = 0;
  private scan: Promise<void> | null = null;
  private again = false;
  private workers = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private stepSeq = 0;
  private kept: Entry[] = [];
  /** the work tree's list while commits are read */
  private held: View | null = null;
  /** the row and the mark whose kept text was asked for, and the text once it is here */
  private asked = "";
  private text: { of: string | null; error: string } | null = null;
  private compared: unknown[] = [];
  private before: Before = new Map();
  /** the words that all is read, while they may be on screen */
  private doneSaid = "";
  private readonly pause: () => Promise<void>;
  private readonly now: () => number;

  constructor(private readonly backend: Backend, private readonly hooks: Hooks) {
    this.pause = hooks.pause ?? (() => new Promise((r) => setTimeout(r, 0)));
    this.now = hooks.now ?? (() => performance.now());
  }

  readonly items: Item[] = $derived.by(() => {
    const out: Item[] = [];
    const put = (section: Section) => {
      for (const e of this.entries) {
        if (e.section !== section) continue;
        if (e.status === "split" && e.file.kind === "same" && !e.shown.length) continue; // here for its marks, and they hold
        out.push({ t: "file", id: fileId(e), entry: e });
        for (const s of e.rows) out.push({ t: "row", id: rowId(e, s), entry: e, shown: s, far: false });
      }
    };
    put("list");
    if (this.entries.some((e) => e.section === "arrived")) {
      out.push({ t: "arrived", id: "arrived" });
      put("arrived");
    }
    const n = this.counts.folded;
    if (n) {
      out.push({ t: "fold", id: "fold", n });
      if (this.foldOpen) {
        for (const e of this.entries)
          if (e.section !== "fold") for (const s of e.shown) if (s.folded) out.push({ t: "row", id: rowId(e, s), entry: e, shown: s, far: true });
        put("fold");
      }
    }
    return out;
  });

  readonly counts: Counts = $derived.by(() => {
    const c: Counts = { unread: 0, read: 0, unknown: 0, waiting: 0, checking: 0, folded: 0, skipped: this.set?.skipped ?? 0 };
    for (const e of this.entries) {
      if (e.status === "left") continue;
      if (e.section === "fold") {
        c.folded++;
        continue;
      }
      if (e.status === "failed" || e.file.kind === "unknown") {
        c.unknown++;
        continue;
      }
      if (e.status === "wait") c.waiting++;
      if (e.status === "check") c.checking++;
      for (const s of e.shown) {
        if (s.folded) c.folded++;
        else if (needs(s)) c.unread++;
        else if (s.state === "read") c.read++;
      }
    }
    return c;
  });

  /** Said only when nothing at all is left open. */
  readonly allRead = $derived.by(() => {
    const c = this.counts;
    return this.set?.state === "ok" && !this.scanning && !this.error && !this.set.marksProblem
      && !c.unread && !c.unknown && !c.waiting && !c.checking && !c.skipped;
  });

  readonly current = $derived.by(() => {
    const it = this.items.find((i) => i.id === this.cursor);
    return it && (it.t === "row" || it.t === "file") ? it : null;
  });

  // ---- open, close, another folder ----

  show() {
    if (this.open) return;
    this.open = true;
    this.watch(true);
    this.rescan(true);
  }

  hide() {
    if (!this.open) return;
    this.unsay(true); // nobody looks from here on
    this.open = this.pane = this.menu = false;
    this.stepSeq++;
    clearTimeout(this.timer);
    this.watch(false);
  }

  /** Commits do not move, so nothing is watched for them. */
  private watch(on: boolean) {
    this.backend.watchChanges(on && !this.range).catch(() => {});
  }

  /** Another folder is open, or trust was taken back: no text of it stays. */
  drop() {
    this.clear();
    this.menu = false;
    this.commits = null;
    this.sizes = null;
    this.held = null;
    this.done = new Set();
    if (!this.range) return;
    this.range = null;
    if (this.open) this.watch(true);
  }

  /** An empty list. What is under way for the one before comes to nothing. */
  private clear() {
    this.gen++;
    this.stepSeq++;
    clearTimeout(this.timer);
    this.scan = null;
    this.again = this.scanning = this.pane = false;
    this.set = null;
    this.entries = [];
    this.kept = [];
    this.cursor = this.error = "";
    this.before = new Map();
    this.look();
    this.unsay(true);
  }

  private sayDone() {
    this.doneSaid = this.doneWords;
    this.hooks.say(this.doneSaid);
  }

  /** Takes "all read" back once it does not hold. A scan alone does not end it: most find nothing. */
  private unsay(now = false) {
    if (!this.doneSaid) return;
    const c = this.counts;
    if (!now && this.set?.state === "ok" && !this.error && !this.set.marksProblem && !c.unread && !c.unknown && !c.waiting && !c.skipped) return;
    this.hooks.unsay?.(this.doneSaid);
    this.doneSaid = "";
  }

  // ---- commits ----

  /** Read what these commits changed, the newest first. The work tree's list is kept for the way back. */
  readCommits(all: CommitRow[]): Promise<void> {
    this.menu = false;
    this.noteDone();
    this.hooks.say(""); // what was said was of the list before
    this.held ??= { set: this.set, entries: this.entries, kept: this.kept, cursor: this.cursor, pane: this.pane, foldOpen: this.foldOpen, before: this.before };
    this.clear();
    this.foldOpen = false;
    this.range = { all, first: all[all.length - 1], last: all[0], n: all.length };
    this.watch(false);
    return this.rescan(true);
  }

  /** Whether the one commit that is read was read to its end, before its list is left. */
  private noteDone() {
    if (this.range?.n !== 1 || this.scanning) return;
    const done = new Set(this.done), { hash } = this.range.last;
    if (this.allRead) done.add(hash);
    else done.delete(hash);
    this.done = done;
  }

  private takeUp() {
    const { held } = this;
    if (!held) return;
    this.clear();
    this.range = this.held = null;
    Object.assign(this, held);
    if (this.open) this.watch(true);
  }

  /** Back to the work tree, to the row the keys were on. */
  async toWork() {
    if (!this.held) return;
    this.noteDone();
    this.hooks.say("");
    this.takeUp();
    this.look();
    await this.rescan(!this.set); // another set is the core's last one, and the files may have moved
  }

  /** What is said when nothing is left to read. */
  get doneWords(): string {
    return this.range ? "이 커밋을 모두 읽었습니다" : "모두 읽었습니다";
  }

  /** The folder's trust was asked for again. */
  trust(on: boolean) {
    if (on && this.open && this.scanning && !this.set && !this.range) {
      // The first look is still out. Starting over would close the menu that was
      // just opened (⇧⌘0 right after the start); looking once more is enough.
      this.rescan();
      return;
    }
    const set = this.set ?? this.held?.set; // while commits are looked up there is no set of theirs
    if (set && on === (set.state !== "untrusted")) return;
    this.drop();
    if (this.open) this.rescan(true);
  }

  /** Files or HEAD moved. Changes that keep coming are gathered. */
  moved() {
    if (!this.open || this.range) return;
    clearTimeout(this.timer);
    this.timer = setTimeout(() => this.rescan(), 150);
  }

  // ---- the list ----

  /** Scan. `fresh`: the rows may take new places (the inbox was just opened). */
  rescan(fresh = false): Promise<void> {
    if (this.scan) {
      this.again = true;
      return this.scan;
    }
    const gen = this.gen;
    this.scanning = true;
    const run = (async () => {
      do {
        this.again = false;
        try {
          const { range } = this;
          const set = range ? await this.backend.commitChanges(range.all.map((c) => c.hash)) : await this.backend.changes("");
          const marks = set.state === "ok" && set.files.length ? await this.backend.readMarks(set.id, set.files.map((f) => f.path)) : {};
          if (gen !== this.gen) return;
          this.error = "";
          this.take(set, marks, fresh);
        } catch (e) {
          if (gen !== this.gen) return;
          this.error = message(e);
          this.unsay();
        }
        fresh = false;
      } while (this.again && this.open);
      this.scanning = false;
      this.scan = null;
      this.work();
    })();
    this.scan = run;
    return run;
  }

  private take(set: ChangeSet, marks: Record<string, FileMarks>, fresh: boolean) {
    this.put(set, marks, fresh);
    this.unsay();
  }

  private put(set: ChangeSet, marks: Record<string, FileMarks>, fresh: boolean) {
    const old = new Map(this.entries.map((e) => [e.path, e]));
    if (this.set?.base !== set.base) {
      old.clear(); // other old sides: nothing known holds
      this.kept = [];
      this.before = new Map();
      fresh = true;
    }
    this.set = set;
    if (set.state !== "ok") {
      this.entries = [];
      this.kept = [];
      this.pane = false;
      return;
    }
    let eager = 0;
    const make = (f: ChangedFile, section: Section) => new Entry(f, section, section !== "fold" && eager++ < EAGER);
    const known = (e: Entry, f: ChangedFile) => {
      // the core does not say which files moved since the last scan
      if (e.status === "split") e.status = !sameFile(e.file, f) ? "wait" : this.range ? "split" : "check"; // a commit stays what it is
      else if (e.status === "failed" || e.status === "left") e.status = "wait";
      e.file = f;
      e.marks = marks[f.path] ?? {};
    };
    if (fresh) {
      const sorted = [...set.files].sort((a, b) => rank(a.path) - rank(b.path) || (a.path < b.path ? -1 : a.path > b.path ? 1 : 0));
      this.entries = sorted.map((f) => {
        const section = this.folds(f, marks[f.path]) ? "fold" : "list";
        const e = make(f, section);
        const was = old.get(f.path);
        e.marks = marks[f.path] ?? {};
        if (was?.status === "split" || was?.status === "check") {
          Object.assign(e, { units: was.units, large: was.large, token: was.token, sides: was.sides, status: "split" });
          known(e, f);
          if (was.file.kind !== f.kind || was.file.oldPath !== f.oldPath) e.status = "wait";
          else this.rows(e);
        }
        return e;
      });
      this.kept = this.entries.filter((e) => e.sides);
      return;
    }
    const left = new Map(old);
    const arrived: Entry[] = [];
    for (const f of set.files) {
      const e = old.get(f.path);
      left.delete(f.path);
      if (!e || (e.section === "fold" && !this.folds(f, marks[f.path]))) {
        const n = make(f, this.folds(f, marks[f.path]) ? "fold" : "arrived");
        n.marks = marks[f.path] ?? {};
        arrived.push(n);
        if (e) old.delete(f.path); // out of the folded part
      } else known(e, f);
    }
    for (const e of left.values()) {
      e.status = "left";
      e.units = e.sides = null;
      e.shown = e.shown.map((s) => ({ ...s, state: "left", row: { ...s.row, change: null } }));
    }
    const gone = new Set(arrived.map((e) => e.path));
    if (arrived.length) this.entries = [...this.entries.filter((e) => !gone.has(e.path)), ...arrived];
  }

  /** A file nobody has to open. One that was read in this review is looked at all the same. */
  private folds(f: ChangedFile, marks: FileMarks | undefined): boolean {
    return f.fold === "lock" || (f.fold !== "" && (!!this.range || !under(marks ?? {}, this.set!.base)));
  }

  // ---- files, one at a time ----

  private next(): Entry | null {
    const due = (e: Entry | undefined) => !!e && !e.loading && ((e.eager && e.status === "wait") || e.status === "check");
    const cur = this.current?.entry;
    if (due(cur)) return cur!;
    const seen = new Set(this.visible);
    return this.entries.find((e) => seen.has(e.path) && due(e)) ?? this.entries.find(due) ?? null;
  }

  private work() {
    while (this.workers < 3 && this.workers < this.entries.length) {
      this.workers++;
      (async () => {
        for (let e; this.open && this.set?.state === "ok" && (e = this.next()); ) await this.load(e);
      })().finally(() => this.workers--);
    }
  }

  /** Get both sides of a file and find its rows. */
  load(e: Entry): Promise<void> {
    if (e.status === "left") return Promise.resolve();
    e.loading ??= this.fetch(e).finally(() => {
      e.loading = null;
      // chosen while only its hash was looked at: its text is needed after all
      if (e.status === "split" && !e.sides && this.current?.entry === e) this.load(e);
      // it was asked for before the list was left and taken up again
      else if (e.status === "wait" || e.status === "check") this.work();
    });
    return e.loading;
  }

  private async fetch(e: Entry) {
    const gen = this.gen;
    const over = () => gen !== this.gen || e.status === "left" || !this.entries.includes(e);
    try {
      if (e.status === "check" && e.token) {
        // the text's hash is its token: most files did not move, and then git need not run
        // (a link that leads out of the folder cannot be read this way)
        const f = await this.backend.readFile(e.path).catch(() => null);
        if (over()) return;
        if (f && (f.kind === "missing" ? "gone" : f.hash) === e.token && (e.sides || e !== this.current?.entry)) {
          this.rows(e);
          e.status = "split";
          return;
        }
      }
      let s = await this.backend.changeText(this.set!.id, e.path);
      for (let i = 0; s.state === "old" && i < 3 && !over(); i++) {
        await (this.scan ?? this.rescan()); // a newer scan is on its way here
        if (over()) return;
        s = await this.backend.changeText(this.set!.id, e.path);
      }
      await this.pause();
      if (!over()) this.sides(e, s);
    } catch (err) {
      if (!over()) this.fail(e, message(err));
    }
  }

  private fail(e: Entry, reason: string) {
    e.status = "failed";
    e.reason = reason;
    e.sides = e.units = null;
    e.shown = [];
    this.unsay();
  }

  private sides(e: Entry, s: ChangeSides) {
    if (s.state === "untrusted") return this.trust(false);
    if (s.state === "failed" || s.state === "old") return this.fail(e, s.reason || "읽지 못했습니다");
    if (e.token && e.token !== s.token) e.movedAt = this.now();
    const whole = s.state === "missingOld" || e.file.kind === "unknown" || !!s.old?.invalidUtf8 || !!s.new?.invalidUtf8
      || (s.old && textOf(s, "old") === null) || (s.new && textOf(s, "new") === null) || !!s.oldLink || !!s.newLink || (!s.old && !s.new);
    // bytes that are not UTF-8 are shown as one sign, so two texts can look the same and differ
    e.units = null;
    e.large = "";
    try {
      if (!whole) e.units = splitFile(e.path, textOf(s, "old"), textOf(s, "new"));
    } catch (err) {
      if (!(err instanceof TooLarge)) throw err;
      e.large = err.message;
    }
    e.sides = s;
    e.token = s.token;
    e.reason = s.state === "missingOld" ? s.reason || "옛 내용이 이 기기에 없습니다" : e.file.reason;
    this.rows(e);
    e.status = "split";
    this.kept = [...this.kept.filter((k) => k !== e), e];
    while (this.kept.length > KEPT) {
      const i = this.kept.findIndex((k) => k !== e && k !== this.current?.entry);
      this.kept.splice(i, 1)[0].sides = null;
    }
  }

  /** The rows of a file from its units and marks; the ones on screen keep their places. */
  private rows(e: Entry, marked = false) {
    const base = this.set!.base;
    const same = e.file.kind === "same";
    const of = (units: FileUnits | null, same = false) => (this.range ? commitRows(units, e.marks, e.token) : rowsOf(units, e.marks, base, e.token, same));
    let rows = of(e.units, same);
    // a difference neither a declaration nor the edges show (a mode, an empty file) is the file's own
    if (e.units && !same && !e.units.edges && !e.units.changes.some((c) => c.cls !== "same" || c.moved))
      rows = [...rows.filter((r) => r.key), ...of(null)];
    const nth = new Map<string, number>(); // cfg twins and overloads share a key
    const now = rows.map((row): Shown => {
      const n = nth.get(row.key) ?? 0;
      nth.set(row.key, n + 1);
      const folded = row.folded || e.file.fold === "lock" || (e.file.fold !== "" && (!!this.range || row.state === "unread"));
      return { id: `${row.key}\n${n}`, row, state: row.state, folded };
    });
    const byId = new Map(now.map((s) => [s.id, s]));
    const was = new Set(e.shown.map((s) => s.id));
    e.shown = [
      ...e.shown.map((s): Shown => byId.get(s.id)
        ?? { ...s, row: { ...s.row, change: null }, state: s.state === "read" || (marked && needs(s)) ? "read" : "left" }),
      ...now.filter((s) => !was.has(s.id)),
    ];
    if (this.current?.entry === e) this.look();
    this.unsay();
  }

  // ---- since it was read ----

  /** The row is shown from the base, by choice. */
  get fromBase(): boolean {
    return this.based !== "" && this.based === this.cursor;
  }

  /** From the base, or since it was read. */
  turn() {
    if (!this.pane) this.hooks.say("변경 면이 닫혀 있습니다. ⌘⏎로 연 뒤에 바꿀 수 있습니다");
    else if (this.since?.state === "ok") this.based = this.fromBase ? "" : this.cursor;
    else if (this.since?.state === "no") this.hooks.say(this.since.reason);
    else if (!this.since) this.hooks.say("읽은 뒤에 다시 바뀐 것을 볼 때 바꿀 수 있습니다");
  }

  /** The mark of a row that was read is of another base. What differs from this one and not from that was never on screen: the row opens from the base. */
  readElsewhere(e: Entry, row: Row): boolean {
    return e.marks[row.key]?.base !== this.set?.base;
  }

  /** Get the text the current row was read in, if it was read once, and hold it against the one of now. */
  private look() {
    const it = this.current;
    if (it?.t !== "row" || this.range || !LATER.has(it.shown.state) || it.entry.file.kind === "unknown") {
      this.asked = this.based = "";
      this.since = this.text = null;
      return;
    }
    const { entry: e, shown: { row, state } } = it;
    const mark = e.marks[row.key], hashes = mark?.hashes ?? [];
    if (this.readElsewhere(e, row)) {
      this.asked = "";
      this.text = null;
      this.since = { state: "no", reason: "다른 기준에서 읽음으로 표시한 것이라 읽은 뒤 바뀐 줄을 따로 보이지 않습니다." };
      return;
    }
    const want = [it.id, ...hashes].join("\n");
    if (want !== this.asked) {
      this.asked = want;
      this.text = null;
      this.since = { state: "wait" };
      this.readText(e.path, row.key).then((text) => {
        if (want !== this.asked) return;
        this.text = text;
        this.compared = [];
        this.look();
      });
      return;
    }
    // every scan comes by here: a text that did not move is not split again
    const from = [this.text, e.sides, row.change, state];
    if (!this.text || !e.sides || from.every((x, i) => x === this.compared[i])) return;
    this.compared = from;
    const v = this.text.error || sinceView(e.path, row, hashes, this.text.of, e.units, e.sides);
    this.since = typeof v === "string" ? { state: "no", reason: v } : { state: "ok", view: v };
  }

  private async readText(path: string, key: string): Promise<{ of: string | null; error: string }> {
    const gen = this.gen;
    for (let i = 0; ; i++, await this.scan) {
      const set = this.set;
      if (gen !== this.gen || !set) return { of: null, error: "" };
      let of: string | null = null, error = "";
      try {
        of = await this.backend.readText(set.id, path, key);
      } catch (e) {
        error = `읽은 글의 사본을 얻지 못했습니다: ${message(e)}.`;
      }
      // of a set that is not the last one the core gives nothing, so only then is a scan waited for
      if (of !== null || i >= 3 || (!this.scan && set === this.set)) return { of, error };
    }
  }

  /** How much is kept is shown in the menu. */
  private async measure() {
    const gen = this.gen;
    const s = await this.backend.keptTexts().catch(() => null);
    if (gen === this.gen) this.sizes = s;
  }

  /** Delete the texts kept for this folder, or all. What was read stays read. */
  async clearTexts(all: boolean) {
    try {
      await this.backend.clearTexts(all);
      this.hooks.say(`${all ? "모든 저장소의" : "이 저장소의"} 읽은 글 사본을 지웠습니다. 읽음 표시는 그대로입니다.`);
    } catch (e) {
      this.hooks.say(`읽은 글 사본을 지우지 못했습니다: ${message(e)}`);
    }
    this.asked = "";
    this.look();
    await this.measure();
  }

  // ---- moving ----

  /** Put the keys on an item, and show it if it is a row. */
  select(id: string, pane = true) {
    this.stepSeq++;
    this.cursor = id;
    if (this.based !== id) this.based = "";
    this.look();
    const it = this.current;
    if (it?.t !== "row") return;
    if (pane) this.pane = true;
    if (!it.entry.sides) this.load(it.entry);
  }

  /** A file's name was chosen: split it if need be, and go to its first row. */
  async openFile(e: Entry) {
    this.select(fileId(e));
    const my = this.stepSeq;
    if (e.status === "wait" || e.status === "failed") await this.load(e);
    const rows = e.rows;
    if (my === this.stepSeq && rows.length) this.select(rowId(e, rows.find(needs) ?? rows[0]));
  }

  /** The next (1) or previous (-1) row that needs reading, from the one the keys are on, around the end. */
  async step(dir: 1 | -1) {
    const my = ++this.stepSeq;
    const at = this.items.findIndex((i) => i.id === this.cursor);
    const start = this.items[at];
    if (this.set && this.set.state !== "ok") return this.hooks.say(this.set.state === "noBase" ? "기준을 먼저 고르세요" : "보일 변경이 없습니다");
    // away from the pane, the one the keys are on was not passed yet
    if (!this.pane && start?.t === "row" && needs(start.shown) && start.entry.file.kind !== "unknown") return this.select(start.id);
    const all = this.entries.filter((e) => e.section === "list").concat(this.entries.filter((e) => e.section === "arrived"));
    const from = start && "entry" in start ? all.indexOf(start.entry) : -1;
    const row = start?.t === "row" && from >= 0 ? start.entry.rows.indexOf(start.shown) : -1; // a name is above its rows
    // the file it starts in comes twice: what is after the row, and at the end what is before it
    const n = all.length;
    for (let k = 0; k <= n && n; k++) {
      const i = from < 0 ? (dir > 0 ? k : n - 1 - k) : (((from + dir * k) % n) + n) % n;
      const e = all[i];
      if (!e || (from < 0 && k === n)) break;
      if (e.status === "wait") await this.load(e);
      if (my !== this.stepSeq) return;
      const rows = e.rows.map((s, j) => ({ s, j })).filter(({ s, j }) =>
        needs(s) && e.file.kind !== "unknown" && (from < 0 || k > 0 || (dir > 0 ? j > row : j < row)) && !(k === n && j === row));
      const hit = dir > 0 ? rows[0] : rows[rows.length - 1];
      if (hit) return this.select(rowId(e, hit.s));
    }
    const c = this.counts;
    if (this.allRead) return this.sayDone();
    this.hooks.say(c.unread ? "이것이 마지막 안 읽은 것입니다" : "더 갈 안 읽은 것이 없습니다");
  }

  // ---- marks ----

  /** The change of the current row is not on screen yet: its text, or the text it was read in, is on its way. */
  private get undrawn(): boolean {
    return !this.current?.entry.sides || this.since?.state === "wait";
  }

  /** ⌘⏎. Without the pane there is nothing on screen to call read: it only comes back. */
  async markCurrent() {
    const it = this.current;
    if (it?.t !== "row") return this.step(1);
    if (!this.pane) return this.select(it.id);
    const { entry: e, shown: s } = it;
    if (this.undrawn) return;
    if (e.file.kind === "unknown") return this.hooks.say(e.reason || "바뀌었는지 알 수 없어 표시하지 않습니다");
    if (s.state !== "read" && s.state !== "left" && !(await this.mark(e, [s]))) return;
    if (this.cursor === it.id) await this.step(1);
  }

  /** 이 파일 모두 읽음 */
  async markFile(e: Entry) {
    if (e.status === "wait") {
      await this.load(e);
      return this.hooks.say("이제 선언으로 나눴습니다. 무엇이 바뀌었는지 본 뒤에 다시 누르세요");
    }
    if (e.file.kind === "unknown" || !e.token) return;
    if (this.pane && this.current?.t === "row" && this.current.entry === e && this.undrawn) return this.hooks.say("이 파일의 변경을 아직 여는 중입니다. 보인 뒤에 다시 누르세요");
    const rows = e.rows.filter((s) => (e.section === "fold" ? s.state !== "read" && s.state !== "left" : needs(s)));
    if (rows.length) await this.mark(e, rows);
  }

  private async mark(e: Entry, rows: Shown[]): Promise<boolean> {
    if (this.now() - e.movedAt < SEEN_MS) return this.hooks.say(STALE), false;
    const list = rows.map((s) => s.row);
    const units = this.range ? commitMarksFor(list, e.marks) : marksFor(list, e.units, e.marks);
    const was = rows.map((s) => [rowId(e, s), e.marks[s.row.key]?.hashes ?? []] as const);
    if (!(await this.send(e, units))) return false;
    for (const [k, v] of was) this.before.set(k, v);
    return true;
  }

  /** ⇧⌘⏎: the mark of this row becomes what it was. */
  async undo() {
    const it = this.current;
    if (it?.t !== "row") return;
    const { entry: e, shown: s } = it;
    if (s.state !== "read") return this.hooks.say("이 행에는 되돌릴 표시가 없습니다");
    const was = this.range ? undefined : this.before.get(it.id); // other commits' marks were never taken off
    if (!(await this.send(e, { [s.row.key]: undoFor(s.row, e.marks, was ?? []) }, true))) return;
    this.before.delete(it.id);
    if (this.range) this.done = new Set(); // another commit may have the same change
  }

  /** undo: these take the place of the last marks, which are taken back. */
  private async send(e: Entry, units: Record<string, string[]>, undo = false): Promise<boolean> {
    const gen = this.gen;
    const token = e.token;
    try {
      for (let i = 0; ; i++) {
        await this.scan;
        if (gen !== this.gen) return false;
        const set = this.set!;
        const r = token === e.token ? await this.backend.setRead(set.id, e.path, token, units, undo) : "stale";
        if (gen !== this.gen) return false;
        if (r === "saved") {
          // which mark returned, and under which base it was made, only the core knows
          const back = undo && !this.range ? await this.backend.readMarks(set.id, [e.path]).catch(() => null) : null;
          if (gen !== this.gen) return false;
          const marks = { ...e.marks };
          for (const [k, hashes] of Object.entries(units)) {
            if (hashes.length) marks[k] = { hashes, base: this.range ? "" : set.base };
            else delete marks[k];
          }
          // of a set that is old by now it says nothing: the scan on its way brings the marks
          e.marks = back && !this.scan && set === this.set ? (back[e.path] ?? {}) : marks;
          this.rows(e, true);
          return true;
        }
        // a scan that began meanwhile makes the set old without the file having moved
        if (i || (!this.scan && set === this.set)) break;
      }
      this.hooks.say(STALE);
      this.rescan();
    } catch (err) {
      this.hooks.say(`읽음 표시를 저장하지 못했습니다: ${message(err)}`);
    }
    return false;
  }

  // ---- the base ----

  /**
   * Open or close the menu. Gives the place of the commit that is read, or of
   * the base. It opens whatever the folder is: the kept texts are deleted there.
   */
  async openMenu(): Promise<number> {
    this.menu = !this.menu;
    if (!this.menu) return 0;
    this.noteDone();
    this.commits = null;
    this.more = false;
    this.noCommits = "";
    this.measure();
    if (!this.set) await this.scan; // whether there are any, and the base
    if (!this.menu) return 0;
    const state = this.set?.state;
    this.noCommits = state === "untrusted" ? "이 폴더를 신뢰하면 커밋을 고를 수 있습니다." : state === "none" ? "git 저장소가 아니라 커밋이 없습니다." : "";
    if (this.noCommits) return 0;
    const here = this.range?.last.hash ?? this.set?.base;
    const at = () => this.commits?.findIndex((c) => c.hash === here) ?? -1;
    const long = () => (this.commits?.length ?? 0) >= FIRST_COMMITS;
    const problem = await this.list();
    if (problem) this.noCommits = problem;
    else if (here && at() < 0 && this.menu && long()) await this.listMore();
    return Math.max(0, at());
  }

  /** The long list of commits. */
  async listMore() {
    this.more = true;
    const problem = await this.list();
    if (!problem) return;
    this.more = false;
    this.hooks.say(problem);
  }

  /** Gives what went wrong, or "". */
  private async list(): Promise<string> {
    const gen = this.gen, { more } = this;
    try {
      const c = await this.backend.recentCommits(more);
      if (gen === this.gen && more === this.more) this.commits = c;
      return "";
    } catch (e) {
      return `커밋 목록을 얻지 못했습니다: ${message(e)}`;
    }
  }

  async setBase(hash: string) {
    this.menu = false;
    try {
      await this.backend.setBase(hash);
    } catch (e) {
      return this.hooks.say(`기준을 바꾸지 못했습니다: ${message(e)}`);
    }
    this.noteDone();
    this.takeUp();
    this.pane = false;
    this.cursor = "";
    this.look();
    await (this.scan ?? Promise.resolve());
    await this.rescan(true);
  }
}

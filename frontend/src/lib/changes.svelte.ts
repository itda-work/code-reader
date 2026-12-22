// The change inbox as the screen keeps it: what differs from the base, split
// into declarations, and which of them were read. The core lists the files
// and keeps the marks; the declarations are found here (lib/units.ts), one
// file at a time so that the screen never waits for all of them.
//
// While the inbox is open its rows stay where they are: a row that is no
// longer needed goes dim, a new file goes under "새로 들어옴".
import type { Backend, ChangedFile, ChangeSet, ChangeSides, CommitRow, FileMarks } from "./bridge/types";
import { textOf } from "./changeview";
import { marksFor, rowsOf, undoFor, type Row, type RowState } from "./readstate";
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

const needs = (s: Shown) => !s.folded && (s.state === "unread" || s.state === "again" || s.state === "reverted" || s.state === "gone");
export const needsReading = needs;
const under = (m: FileMarks, base: string) => Object.values(m).some((x) => x.base === base);
const sameFile = (a: ChangedFile, b: ChangedFile) => a.kind === b.kind && a.oldPath === b.oldPath && a.fold === b.fold && a.reason === b.reason;
const message = (e: unknown) => String((e as Error)?.message ?? e);
const rowId = (e: Entry, s: Shown) => `r\n${e.path}\n${s.id}`;
export const fileId = (e: Entry) => `f\n${e.path}`;

export interface Hooks {
  say(msg: string): void;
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
  menu = $state(false);
  /** paths whose rows are on screen: split first */
  visible: string[] = [];

  private gen = 0;
  private scan: Promise<void> | null = null;
  private again = false;
  private workers = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private stepSeq = 0;
  private kept: Entry[] = [];
  /** what the mark of a row's key was before the row was marked here */
  private before = new Map<string, string[]>();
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
    this.backend.watchChanges(true).catch(() => {});
    this.rescan(true);
  }

  hide() {
    if (!this.open) return;
    this.open = this.pane = this.menu = false;
    this.stepSeq++;
    clearTimeout(this.timer);
    this.backend.watchChanges(false).catch(() => {});
  }

  /** Another folder is open, or trust was taken back: no text of it stays. */
  drop() {
    this.gen++;
    this.stepSeq++;
    this.scan = null;
    this.again = this.scanning = this.pane = this.menu = false;
    this.set = null;
    this.entries = [];
    this.kept = [];
    this.commits = null;
    this.cursor = this.error = "";
    this.before.clear();
  }

  /** The folder's trust was asked for again. */
  trust(on: boolean) {
    if (on === (this.set?.state !== "untrusted") && this.set) return;
    this.drop();
    if (this.open) this.rescan(true);
  }

  /** Files or HEAD moved. Changes that keep coming are gathered. */
  moved() {
    if (!this.open) return;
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
          const set = await this.backend.changes("");
          const marks = set.state === "ok" && set.files.length ? await this.backend.readMarks(set.files.map((f) => f.path)) : {};
          if (gen !== this.gen) return;
          this.error = "";
          this.take(set, marks, fresh);
        } catch (e) {
          if (gen !== this.gen) return;
          this.error = message(e);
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
    const old = new Map(this.entries.map((e) => [e.path, e]));
    if (this.set?.base !== set.base) {
      old.clear(); // other old sides: nothing known holds
      this.kept = [];
      this.before.clear();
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
      if (e.status === "split") e.status = sameFile(e.file, f) ? "check" : "wait";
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
    return f.fold === "lock" || (f.fold !== "" && !under(marks ?? {}, this.set!.base));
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
    let rows = rowsOf(e.units, e.marks, base, e.token, same);
    // a difference neither a declaration nor the edges show (a mode, an empty file) is the file's own
    if (e.units && !same && !e.units.edges && !e.units.changes.some((c) => c.cls !== "same" || c.moved))
      rows = [...rows.filter((r) => r.key), ...rowsOf(null, e.marks, base, e.token)];
    const nth = new Map<string, number>(); // cfg twins and overloads share a key
    const now = rows.map((row): Shown => {
      const n = nth.get(row.key) ?? 0;
      nth.set(row.key, n + 1);
      const folded = row.folded || e.file.fold === "lock" || (e.file.fold !== "" && row.state === "unread");
      return { id: `${row.key}\n${n}`, row, state: row.state, folded };
    });
    const byId = new Map(now.map((s) => [s.id, s]));
    const was = new Set(e.shown.map((s) => s.id));
    e.shown = [
      ...e.shown.map((s): Shown => byId.get(s.id)
        ?? { ...s, row: { ...s.row, change: null }, state: s.state === "read" || (marked && needs(s)) ? "read" : "left" }),
      ...now.filter((s) => !was.has(s.id)),
    ];
  }

  // ---- moving ----

  /** Put the keys on an item, and show it if it is a row. */
  select(id: string, pane = true) {
    this.stepSeq++;
    this.cursor = id;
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
    this.hooks.say(this.allRead ? "모두 읽었습니다" : c.unread ? "이것이 마지막 안 읽은 것입니다" : "더 갈 안 읽은 것이 없습니다");
  }

  // ---- marks ----

  /** ⌘⏎. Without the pane there is nothing on screen to call read: it only comes back. */
  async markCurrent() {
    const it = this.current;
    if (it?.t !== "row") return this.step(1);
    if (!this.pane) return this.select(it.id);
    const { entry: e, shown: s } = it;
    if (!e.sides) return; // not drawn yet
    if (e.file.kind === "unknown") return this.hooks.say(e.reason || "바뀌었는지 알 수 없어 표시하지 않습니다");
    if (s.state !== "read" && s.state !== "left" && !(await this.mark(e, [s]))) return;
    if (this.cursor === it.id) await this.step(1);
  }

  /** 이 파일 모두 읽음 */
  async markFile(e: Entry) {
    if (e.status === "wait") await this.load(e);
    if (e.file.kind === "unknown" || !e.token) return;
    const rows = e.rows.filter((s) => (e.section === "fold" ? s.state !== "read" && s.state !== "left" : needs(s)));
    if (rows.length) await this.mark(e, rows);
  }

  private async mark(e: Entry, rows: Shown[]): Promise<boolean> {
    if (this.now() - e.movedAt < SEEN_MS) return this.hooks.say(STALE), false;
    const units = marksFor(rows.map((s) => s.row), e.units, e.marks);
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
    const hashes = undoFor(s.row, e.marks, this.before.get(it.id) ?? []);
    if (await this.send(e, { [s.row.key]: hashes })) this.before.delete(it.id);
  }

  private async send(e: Entry, units: Record<string, string[]>): Promise<boolean> {
    const gen = this.gen;
    const token = e.token;
    try {
      for (let i = 0; ; i++) {
        await this.scan;
        if (gen !== this.gen) return false;
        const set = this.set!;
        const r = token === e.token ? await this.backend.setRead(set.id, e.path, token, units) : "stale";
        if (gen !== this.gen) return false;
        if (r === "saved") {
          const marks = { ...e.marks };
          for (const [k, hashes] of Object.entries(units)) {
            if (hashes.length) marks[k] = { hashes, base: set.base };
            else delete marks[k];
          }
          e.marks = marks;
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

  async openMenu() {
    this.menu = !this.menu;
    if (!this.menu) return;
    this.commits = null;
    const gen = this.gen;
    try {
      const c = await this.backend.recentCommits();
      if (gen === this.gen) this.commits = c;
    } catch (e) {
      this.menu = false;
      this.hooks.say(`커밋 목록을 얻지 못했습니다: ${message(e)}`);
    }
  }

  async setBase(hash: string) {
    this.menu = false;
    try {
      await this.backend.setBase(hash);
    } catch (e) {
      return this.hooks.say(`기준을 바꾸지 못했습니다: ${message(e)}`);
    }
    this.pane = false;
    this.cursor = "";
    await (this.scan ?? Promise.resolve());
    await this.rescan(true);
  }
}

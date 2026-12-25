// Why a change was made, picked by the AI from what was written along with it
// (docs/briefs/3d-asked-reasons.md). Nothing is asked but at a press of ⌥⏎, and
// after that file by file, ten at most, from where one is down the list. What is
// left to ask is not remembered here: the core does not ask again what it knows.
// What is drawn is always what the core says is known of the row on screen now
// (knownReasons), never the reply to a question: that can be of a text, a list or
// a folder that is not there any more.
import type { AskedReasons, Backend, ReasonRow } from "./bridge/types";
import { needsReading, rank, type Changes, type Entry, type Shown } from "./changes.svelte";
import { paneLines, textOf } from "./changeview";
import { languageFor } from "./cm/langs";
import { groupComments, known } from "./comments";
import { groupsOf, MAX_HUNKS, nameFor, reasonRow } from "./hunks";
import { Painted } from "./paint";
import { sameText, type Want } from "./reasons.svelte";

/** Files one press asks about. */
export const FILES = 10;
/** How often for a file the core may say that the list or the text is old. */
const OLD = 3;

export interface AskHooks {
  say(msg: string): void;
  /** where it goes was seen, and that is stored */
  noticed(): boolean;
  agree(): Promise<void>;
  /** the rows with what was written are to be on */
  show(): void;
}

/** A file, and the row one stood on in it. */
interface Item {
  path: string;
  id: string | null;
}
/** Rows of a file for one question. all: none of them had to be left out. */
interface Made {
  token: string;
  rows: { id: string; row: ReasonRow }[];
  all: boolean;
}
/** What became of a file. sure: there is nothing to ask about it but what was asked. */
interface Done {
  asked: number;
  sure: boolean;
  stop: boolean;
}

const failed = (reason: string): AskedReasons => ({ state: "failed", reason, stop: false, asked: 0, rows: [] });
const message = (e: unknown) => String((e as Error)?.message ?? e);

export class Asker {
  /** there is a place under each group: from the first question on */
  on = $state(false);
  /** where it goes is being told, and whether to go on is asked */
  notice = $state(false);
  /** what is asked, and which of it now; sent: the rows of that one that went, null before they did */
  run: { items: Item[]; at: number; sent: Set<string> | null } | null = $state.raw(null);
  /** what is known of the row on screen */
  answer: { to: Want; got: AskedReasons } | null = $state.raw(null);
  /** by text and row, for each group why it could not be asked, or null */
  private failures: ReadonlyMap<string, (string | null)[]> = $state.raw(new Map());
  private seen: { to: Want; row: ReasonRow } | null = null;
  private looks = 0;
  private seq = 0;
  private key = "";
  private stopping: Promise<unknown> = Promise.resolve();

  constructor(private readonly backend: Pick<Backend, "askReasons" | "knownReasons" | "stopReasons">, private readonly changes: Changes, private readonly hooks: AskHooks) {}

  // ---- the row on screen ----

  /** What the screen shows now; null for nothing to explain. */
  async look(to: Want | null, row: ReasonRow | null): Promise<void> {
    const was = this.seen;
    const same = !!to && !!was && sameText(to, was.to) && JSON.stringify(row) === JSON.stringify(was.row);
    if (same && to.set === was.to.set) return;
    this.seen = to && row ? { to, row } : null;
    // of the same text, base and commits what is there stays until the new answer is here
    if (!same || to.set.base !== was.to.set.base || to.set.head !== was.to.set.head) this.answer = null;
    await this.refresh();
  }

  private async refresh(): Promise<void> {
    const s = this.seen, my = ++this.looks;
    if (!s || s.to.hunks.length > MAX_HUNKS) return;
    const a = await this.backend.knownReasons(s.to.set.id, s.to.path, s.to.token, [s.row]).catch(() => null);
    if (my !== this.looks || s !== this.seen || s.to.set !== this.changes.set) return;
    // of an old list or text: another is on its way. null is for not known yet
    this.answer = a?.state === "old" ? null : { to: s.to, got: a?.state === "ok" ? a : failed(a?.reason ?? "") };
  }

  /** Whether a row is asked about now, or will be. */
  phase(path: string, id: string): "" | "asking" | "waiting" {
    const { run } = this, i = run?.items.findIndex((x) => x.path === path) ?? -1;
    if (!run || i < run.at) return "";
    if (i === run.at && run.sent) return run.sent.has(id) ? "asking" : "";
    const e = this.changes.entries.find((x) => x.path === path), s = e?.shown.find((x) => x.id === id);
    return !e || !s || !this.meant(e, s, run.items[i].id) ? "" : i === run.at ? "asking" : "waiting";
  }

  /** Why a group could not be asked about, or null. */
  failure(path: string, token: string, row: ReasonRow, group: number): string | null {
    return this.failures.get(failKey(path, token, row))?.[group] ?? null;
  }

  // ---- asking ----

  /** ⌥⏎ over a change. */
  async press(): Promise<void> {
    const c = this.changes;
    if (this.run) return this.hooks.say("까닭을 찾는 중입니다. 끝나거나 멈춘 뒤에 다시 누르세요");
    if (!c.current || c.set?.state !== "ok") return;
    if (!c.fromBase && c.since?.state === "ok") return this.hooks.say("기준부터(⌥⌘0)에서 물을 수 있습니다");
    if (c.since?.state === "wait") return this.hooks.say("변경을 여는 중입니다. 보인 뒤에 다시 누르세요");
    if (!this.hooks.noticed()) {
      this.notice = true;
      return;
    }
    await this.start();
  }

  async agree(): Promise<void> {
    if (!this.notice) return;
    this.notice = false;
    await this.hooks.agree();
    if (this.changes.open) await this.press();
  }

  decline() {
    this.notice = false;
  }

  /** What a question is of: another list, and it is over. */
  private where(): string {
    const { open, set, range } = this.changes;
    return [open, set?.scope, set?.base, range?.last.hash].join("\n");
  }

  /** The list may be another one now, or closed. */
  moved() {
    if (this.where() === this.key) return;
    this.key = this.where();
    this.notice = false;
    this.stop();
  }

  stop() {
    if (!this.run) return;
    this.seq++;
    this.run = null;
    this.stopping = this.backend.stopReasons().catch(() => {});
    this.stopping.then(() => this.refresh()); // some of the file may have been answered
  }

  /** Another folder, or trust was taken back. */
  reset() {
    this.stop();
    this.on = this.notice = false;
    this.seen = this.answer = null;
    this.failures = new Map();
  }

  private async start() {
    const my = ++this.seq, it = this.changes.current!;
    this.key = this.where();
    this.on = true;
    this.hooks.show();
    const items = this.ahead(it.entry, it.t === "row" ? it.shown.id : null);
    this.run = { items, at: 0, sent: null };
    const over = () => {
      this.moved();
      return my !== this.seq;
    };
    try {
      await this.stopping; // or it would stop this one
      let asked = 0, sure = true;
      for (let at = 0; at < items.length; at++) {
        if (over()) return;
        this.run = { items, at, sent: null };
        const d = await this.file(items[at], over);
        if (d.stop || over()) return;
        asked += d.asked;
        sure &&= d.sure;
      }
      if (!asked && sure) this.hooks.say(items.length < FILES ? "더 물을 변경이 없습니다" : `여기부터 파일 ${FILES}개에는 더 물을 것이 없습니다`);
    } finally {
      if (my === this.seq) this.run = null;
    }
  }

  /**
   * Whether a press is about a row: the one it was made on, and the unread. One that
   * changed again opens as it changed since it was read, and there nothing is drawn;
   * but not one that was read from another base, which is as an unread one.
   */
  private meant(e: Entry, s: Shown, id: string | null): boolean {
    return s.id === id || (needsReading(s) && (s.state === "unread" || (s.state === "again" && this.changes.readElsewhere(e, s.row))));
  }

  /** The file one is at and the source files with such rows after it, the way ⌥⌘↓ goes, around the end. */
  private ahead(here: Entry, id: string | null): Item[] {
    const all = (["list", "arrived"] as const).flatMap((s) => this.changes.entries.filter((e) => e.section === s)), i = all.indexOf(here);
    const next = [...all.slice(i + 1), ...all.slice(0, Math.max(i, 0))]
      .filter((e) => rank(e.path) === 0 && e.file.kind !== "unknown" && (e.status === "wait" || e.shown.some((s) => this.meant(e, s, null))));
    return [{ path: here.path, id }, ...next.slice(0, FILES - 1).map((e) => ({ path: e.path, id: null }))];
  }

  /** The rows of a file as the core takes them, from its text as it is now, the one that was stood on first. */
  private async make({ path, id: here }: Item, over: () => boolean): Promise<Made> {
    const entry = () => this.changes.entries.find((e) => e.path === path);
    // looked at again after a scan, or its text was let go: one load finds that it did not move, another gets the text
    for (let i = 0, e = entry(); i < 4 && e && (!e.sides || e.status !== "split"); i++, e = entry()) {
      await this.changes.load(e);
      if (over()) break;
    }
    const e = entry(), rows: Made["rows"] = [];
    // not there any more, or it could not be read
    if (!e?.sides || e.status !== "split" || e.file.kind === "unknown") return { token: "", rows, all: !e || e.status === "left" || e.file.kind === "unknown" };
    const { sides, units, file } = e;
    const shown = e.shown.filter((s) => this.meant(e, s, here) && s.state !== "left").sort((a, b) => Number(b.id === here) - Number(a.id === here));
    const lang = await languageFor(path).then((p) => p.support?.language ?? null).catch(() => null);
    const oldText = textOf(sides, "old") ?? "";
    const now = new Painted(textOf(sides, "new") ?? "", lang).comments(path);
    const old = known(oldText, new Painted(oldText, lang).comments(file.oldPath || path));
    let n = 0, all = true;
    for (const { id, row } of shown) {
      if (row.key && !row.change) continue;
      const lines = paneLines(row.change, row.change ? units : null, sides), parts = groupsOf(lines);
      if (!parts.hunks.length) continue;
      const large = parts.hunks.length > MAX_HUNKS;
      if (large || n + parts.hunks.length > MAX_HUNKS) all = false;
      if (!large && n + parts.hunks.length > MAX_HUNKS) continue; // one question takes so many: its turn is when one stands on it
      const one = reasonRow(nameFor((row.change?.new ?? row.change?.old)?.name ?? ""), parts, groupComments(parts.groups, lines, now, old));
      if (large) {
        // never asked about; the others of its file are
        this.fail([[failKey(path, sides.token, one), one.groups.map(() => `바뀐 곳이 ${MAX_HUNKS.toLocaleString()}개를 넘습니다`)]]);
        continue;
      }
      n += parts.hunks.length;
      rows.push({ id, row: one });
    }
    return { token: sides.token, rows, all };
  }

  /** Remember why groups could not be asked about, by row; nothing but null: they could. */
  private fail(rows: [key: string, why: (string | null)[]][]) {
    const failures = new Map(this.failures);
    for (const [key, why] of rows) {
      if (why.some((w) => w !== null)) failures.set(key, why);
      else failures.delete(key);
    }
    this.failures = failures;
  }

  private async file(item: Item, over: () => boolean): Promise<Done> {
    let asked = 0;
    for (let n = 1; ; n++) {
      const m = await this.make(item, over);
      if (over() || !m.rows.length) return { asked, sure: m.all, stop: false };
      const { path } = item, set = this.changes.set!;
      this.run = { ...this.run!, sent: new Set(m.rows.map((r) => r.id)) };
      let a = await this.backend.askReasons(set.id, path, m.token, m.rows.map((r) => r.row)).catch((e) => failed(message(e)));
      if (over()) return { asked, sure: false, stop: true };
      asked += a.asked;
      if (a.state === "old") {
        if (n < OLD) {
          await this.changes.rescan();
          if (over()) return { asked, sure: false, stop: true };
          continue;
        }
        a = failed("파일이나 목록이 자꾸 바뀌었습니다");
      }
      // each group for itself; only a refusal, which has no rows, is of them all
      this.fail(m.rows.map(({ row }, i) => [failKey(path, m.token, row), row.groups.map((_, g) => ((a.rows.length ? a.rows[i]?.[g]?.state : a.state) === "failed" ? a.reason : null))]));
      if (this.seen?.to.path === path) await this.refresh(); // before the next one's turn: no gap between the words
      if (a.stop && a.reason && !over()) this.hooks.say(`까닭 찾기를 멈췄습니다: ${a.reason}`); // without one the user or the app stopped it
      return { asked, sure: m.all && a.state === "ok", stop: a.stop };
    }
  }
}

const failKey = (path: string, token: string, row: ReasonRow) => [path, token, JSON.stringify(row)].join("\n");

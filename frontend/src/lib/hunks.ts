// The rows of the change pane that say what was written along with a change
// (docs/briefs/3c-written-reasons.md): which changed lines belong together, where the
// rows go between the lines of code, and what they say. No DOM here.
import type { ChangeReasons, ChangeSet, Hunk } from "./bridge/types";
import type { PaneLine } from "./changeview";
import { shortHash } from "./changewords";
import { cutAt } from "./paint";

/** Changes with no more unchanged lines than this between them are one: the pane leaves out none of those. */
const JOIN = 7;
/** What the core takes for one row. */
export const MAX_HUNKS = 2000;
/** The same of a name; that of an impl can be longer. */
const MAX_NAME = 200;
export const nameFor = (name: string) => name.slice(0, cutAt(name, MAX_NAME));
/** Of a line of somebody's text, how much is drawn. */
const DRAWN = 200;

export interface Group {
  /** places of its first and last changed line in the lines of the pane */
  first: number;
  last: number;
  /** its places in the hunks that are sent: from, and up to but not including to */
  from: number;
  to: number;
  /** its changed lines, to know it again when the file moved */
  text: string;
}

/** Runs of changed lines as the core takes them, and those runs put together as they are shown. */
export function groupsOf(lines: PaneLine[]): { hunks: Hunk[]; groups: Group[] } {
  const hunks: Hunk[] = [], groups: Group[] = [];
  let g: Group | undefined, texts: string[] = [];
  const close = () => {
    if (g) g.text = texts.join("\n");
    g = undefined;
    texts = [];
  };
  for (let i = 0; i < lines.length; ) {
    if (lines[i].kind === "gap") close();
    if (lines[i].kind === "gap" || lines[i].kind === "same") {
      i++;
      continue;
    }
    const h: Hunk = { oldFrom: 0, oldTo: 0, newFrom: 0, newTo: 0 };
    if (g && i - g.last - 1 > JOIN) close();
    if (!g) groups.push((g = { first: i, last: i, from: hunks.length, to: hunks.length, text: "" }));
    for (; i < lines.length && (lines[i].kind === "old" || lines[i].kind === "new"); i++) {
      const l = lines[i];
      if (l.kind === "old") (h.oldFrom ||= l.oldNo), (h.oldTo = l.oldNo);
      else (h.newFrom ||= l.newNo), (h.newTo = l.newNo);
      texts.push(l.kind[0] + l.text);
      g.last = i;
    }
    hunks.push(h);
    g.to = hunks.length;
  }
  close();
  return { hunks, groups };
}

/** The groups that were open, in the groups of the same row after its text moved: by their lines, else by their place. */
export function carry(open: number[], was: Group[], now: Group[]): number[] {
  const out = new Set<number>();
  for (const g of open) {
    const same = now.flatMap((x, i) => (x.text === was[g]?.text ? [i] : []));
    const to = same.length ? same.reduce((a, b) => (Math.abs(b - g) < Math.abs(a - g) ? b : a)) : g;
    // another one that did not move has that place
    if (same.length || (now[g] && !was.some((x) => x.text === now[g].text))) out.add(to);
  }
  return [...out];
}

// ---- where the rows go ----

/** What stands at a place of the pane. line: for a row of ours, the line of code above it. */
export type Spot = { t: "line"; line: number } | { t: "reason"; g: number; line: number } | { t: "detail"; g: number; j: number; line: number };

/** The lines of the pane with a row under each group, and under that the lines it has open. */
export class Layout {
  /** by group: rows of ours above its own */
  private readonly above: number[] = [0];
  readonly length: number;

  /** groups empty: only the code. sizes: how many lines each has open. */
  constructor(readonly lines: number, private readonly groups: Group[], sizes: number[] = []) {
    groups.forEach((_, g) => this.above.push(this.above[g] + 1 + (sizes[g] ?? 0)));
    this.length = lines + this.above[groups.length];
  }
  get rows(): number {
    return this.groups.length;
  }
  /** How many lines a group has open. */
  size(g: number): number {
    return this.above[g + 1] - this.above[g] - 1;
  }
  group(g: number): number {
    return this.groups[g].last + 1 + this.above[g];
  }
  line(i: number): number {
    return i + this.above[this.count((g) => this.groups[g].last < i)];
  }
  at(k: number): Spot {
    const g = this.count((x) => this.group(x) <= k) - 1;
    if (g < 0) return { t: "line", line: k };
    const j = k - this.group(g), line = this.groups[g].last;
    if (!j) return { t: "reason", g, line };
    return j < this.above[g + 1] - this.above[g] ? { t: "detail", g, j: j - 1, line } : { t: "line", line: k - this.above[g + 1] };
  }
  /** Where the spot of another layout of the same lines is; one that is not there any more is where it hung. */
  find(s: Spot): number {
    return s.t === "line" || !this.groups.length ? this.line(s.line) : this.group(s.g);
  }
  /** How many groups, from the first on, hold. */
  private count(holds: (g: number) => boolean): number {
    let a = 0, b = this.groups.length;
    while (a < b) {
      const m = (a + b) >> 1;
      if (holds(m)) a = m + 1;
      else b = m;
    }
    return a;
  }
}

/**
 * What was in sight stays there when rows or their texts come, go, grow or
 * shrink: how far the pane is to be scrolled, in px like top and height. The
 * anchor is the first thing from the top down that is in the new layout, too: a
 * line of code or a row, not a line of a text that is open. One in sight keeps
 * its place; else the first below comes to the top, or the nearest above.
 * May be more than the new layout has room for, or less than 0.
 */
export function anchored(was: Layout, now: Layout, top: number, height: number, line: number): number {
  const first = Math.min(Math.max(0, Math.floor(top / line)), was.length - 1);
  const stays = (s: Spot) => s.t === "line" || (s.t === "reason" && now.rows > 0);
  let k = first;
  while (k < was.length && !stays(was.at(k))) k++;
  if (k < was.length && k * line < top + height) return top + (now.find(was.at(k)) - k) * line;
  const s = was.at(first);
  // nothing but one text in sight, and it is as long as it was
  if (s.t === "detail" && now.rows > 0 && now.size(s.g) === was.size(s.g)) return top + (now.group(s.g) - was.group(s.g)) * line;
  if (k === was.length) for (k = first; !stays(was.at(k)); ) k--;
  return now.find(was.at(k)) * line;
}

// ---- what they say ----

export interface NewComment {
  /** line of the new text */
  no: number;
  text: string;
}

/** What is known of one group: the answers for its runs put together, with its comments. */
export interface Written {
  commits: ChangeReasons["commits"];
  /** lines; those taken away only where the group has no others */
  uncommitted: number;
  before: number;
  unknown: number;
  /** it only takes lines away */
  removes: boolean;
  /** who took lines away is not known: all of them, or some where lines were added too */
  removedBy: "" | "unknown";
  comments: NewComment[];
  tests: ChangeReasons["tests"];
  moreTests: number;
}

export function writtenOf(g: Group, hunks: Hunk[], a: ChangeReasons, comments: NewComment[], set: Pick<ChangeSet, "scope" | "base" | "head">): Written {
  const mine = a.hunks.slice(g.from, g.to);
  const sum = (k: "uncommitted" | "before" | "unknown") => mine.reduce((n, h) => n + h[k], 0);
  const removes = hunks.slice(g.from, g.to).every((h) => !h.newFrom);
  // with no commit after the base none can have taken lines away: that is not committed
  const fresh = set.scope === "work" && set.head === set.base;
  const gone = !fresh && mine.some((h) => h.removedBy);
  const taken = fresh && removes ? hunks.slice(g.from, g.to).reduce((n, h) => n + h.oldTo - h.oldFrom + 1, 0) : 0;
  return {
    commits: [...new Set(mine.flatMap((h) => h.commits))].flatMap((i) => a.commits[i] ?? []),
    uncommitted: sum("uncommitted") + taken, before: sum("before"), unknown: sum("unknown"),
    removes, removedBy: gone ? "unknown" : "",
    comments, tests: a.tests, moreTests: a.moreTests,
  };
}

/** A line of somebody's text, not longer than one can draw. */
export function short(s: string): string {
  const at = cutAt(s, DRAWN);
  return at < s.length ? `${s.slice(0, at)}…` : s;
}

/** The words of a row. Without room the title gives way; what stands before and after it does not. */
export interface Words {
  head: string;
  title: string;
  tail: string;
}

export function wordsOf(w: Written): Words {
  const tests = w.tests.length + w.moreTests;
  const found = `새 주석 ${w.comments.length} · 새 시험 ${tests}`;
  // that there is nothing is only said where all is known
  const none = !w.comments.length && !tests && !w.before && !w.unknown && !w.removedBy;
  const verb = w.removes ? "지운" : "쓴";
  const before = w.before ? `기준 앞의 커밋이 쓴 줄 ${w.before}` : "";
  const gone = w.removedBy ? "일부 줄은 지운 커밋을 알 수 없음" : "";
  const join = (...parts: string[]) => parts.filter(Boolean).join(" · ");
  const only = (head: string): Words => ({ head, title: "", tail: "" });
  if (w.commits.length) {
    const rest = join(w.uncommitted ? `커밋 안 된 줄 ${w.uncommitted}` : "", w.unknown ? `쓴 커밋을 알 수 없는 줄 ${w.unknown}` : "", before, gone);
    if (w.commits.length > 1) return only(join(`커밋 ${w.commits.length}개가 ${w.removes ? "지움" : "씀"}`, rest, found));
    const c = w.commits[0], n = c.body.length + c.more;
    const body = c.titleOnly ? ", 본문이 커서 읽지 않음" : n ? `, 본문 ${n}줄` : "";
    const tail = join(rest, none && !body ? "그 밖에 적힌 것 없음" : found);
    const at = `${verb} 커밋 ${shortHash(c.hash)}`;
    return c.title ? { head: `${at} “`, title: short(c.title), tail: `”${body} · ${tail}` } : only(`${at} (제목 없음)${body} · ${tail}`);
  }
  if (w.unknown) return only(join(...(w.uncommitted || w.before ? [w.uncommitted ? `커밋 안 된 줄 ${w.uncommitted}` : "", `쓴 커밋을 알 수 없는 줄 ${w.unknown}`] : ["이 줄을 쓴 커밋을 알 수 없음"]), before, gone, found));
  if (w.removes && w.removedBy) return only(join("지운 커밋을 알 수 없음", w.uncommitted ? `커밋 안 된 줄 ${w.uncommitted}` : "", before, found));
  const who = [w.uncommitted ? "커밋 안 됨" : "", before, gone].filter(Boolean);
  if (none) return only(`적힌 근거 없음 · ${[...who, "새 주석 0", "새 시험 0"].join(", ")}`);
  return only(join(...who, found));
}

export const plainWords = (w: Words) => w.head + w.title + w.tail;

export type Detail =
  | { t: "head" | "message" | "remark"; text: string }
  | { t: "comment"; text: string; no: number }
  | { t: "test"; text: string; path: string; line: number };

/** The texts themselves, a line each. */
export function detailsOf(w: Written): Detail[] {
  const out: Detail[] = [];
  for (const c of w.commits) {
    out.push({ t: "head", text: `${w.removes ? "지운" : "쓴"} 커밋 ${shortHash(c.hash)}  ${c.title ? short(c.title) : "(제목 없음)"}` });
    for (const l of c.body) out.push({ t: "message", text: short(l) });
    if (c.titleOnly) out.push({ t: "remark", text: "본문이 커서 읽지 않았습니다" });
    else if (c.more) out.push({ t: "remark", text: `… 본문 ${c.more}줄이 더 있습니다` });
  }
  for (const c of w.comments) out.push({ t: "comment", text: `새 주석 ${c.no}줄  ${short(c.text)}`, no: c.no });
  for (const x of w.tests) out.push({ t: "test", text: `새 시험 ${short(x.name)}  ${x.path}:${x.line}`, path: x.path, line: x.line });
  if (w.moreTests) out.push({ t: "remark", text: `… 새 시험 ${w.moreTests}개가 더 있습니다` });
  return out.length ? out : [{ t: "remark", text: "보일 원문이 없습니다" }];
}

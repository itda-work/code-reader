// What the change pane draws for one row of the inbox: the lines of a
// declaration with the removed ones in their place, or, for a file nobody
// split, its changed lines with a little around them. No DOM here.
import type { ChangeSides, FileData } from "./bridge/types";
import { diffLines, matchLines, type DiffLine } from "./linediff";
import { sinceRead, type Row } from "./readstate";
import { sha256 } from "./sha256";
import { splitFile, TooLarge, type FileUnits, type Unit, type UnitChange } from "./units";

export interface PaneLine {
  kind: "same" | "old" | "new" | "gap";
  /** 0 when the side has no such line */
  oldNo: number;
  newNo: number;
  /** for a gap, what is left out, in words */
  text: string;
}

/** Unchanged lines kept on each side of a change in a file without declarations. */
const AROUND = 3;
/** Stands for left out lines while the two sides are compared; no line of a file holds a line break. */
const HOLE = "\n";

/** Lines as the code surface counts them. */
export function linesOf(text: string): string[] {
  return text.split(/\r\n?|\n/);
}

interface Side {
  lines: string[];
  /** the file's line number of each */
  no: number[];
  /** declarations left out at a hole */
  held: Map<number, number>;
}

/** A declaration's own lines; what it holds becomes one hole each time. */
function ownLines(u: Unit | null, all: string[], units: Unit[]): Side {
  const s: Side = { lines: [], no: [], held: new Map() };
  if (!u) return s;
  let end = 0, k = 0;
  for (const [from, to] of [...u.own].sort((a, b) => a[0] - b[0])) {
    if (end && from > end + 1) {
      // the outermost declarations in between; units and ranges both go down the text
      let n = 0, past = end;
      for (; k < units.length && units[k].from < from; k++) {
        const c = units[k];
        if (c !== u && c.from > past && c.to < from) (n++, (past = c.to));
      }
      s.held.set(s.lines.length, n);
      s.lines.push(HOLE);
      s.no.push(0);
    }
    for (let i = Math.max(from, end + 1); i <= Math.min(to, all.length); i++) {
      s.lines.push(all[i - 1]);
      s.no.push(i);
    }
    end = Math.max(end, to);
  }
  return s;
}

function sideUnits(units: FileUnits, side: "old" | "new"): Unit[] {
  return units.changes.flatMap((c) => c[side] ?? []).sort((a, b) => a.from - b.from || b.to - a.to);
}

/** One declaration, whole. */
export function unitLines(c: UnitChange, units: FileUnits, oldAll: string[], newAll: string[]): PaneLine[] {
  const a = ownLines(c.old, oldAll, sideUnits(units, "old"));
  const b = ownLines(c.new, newAll, sideUnits(units, "new"));
  const out: PaneLine[] = [];
  for (const d of diffLines(a.lines, b.lines, 1, 1)) {
    const i = d.oldNo - 1, j = d.newNo - 1;
    if (d.text === HOLE) {
      const n = b.held.get(j) ?? a.held.get(i) ?? 0;
      // a hole on one side only is where the other has no such place
      if (out[out.length - 1]?.kind !== "gap") out.push({ kind: "gap", oldNo: 0, newNo: 0, text: n ? `… 선언 ${n}개` : "…" });
    } else out.push({ kind: d.kind, oldNo: a.no[i] ?? 0, newNo: b.no[j] ?? 0, text: d.text });
  }
  return out;
}

/** Long runs of unchanged lines left out. */
export function hunks(ds: DiffLine[]): PaneLine[] {
  const out: PaneLine[] = [];
  for (let i = 0; i < ds.length; ) {
    if (ds[i].kind !== "same") {
      out.push(ds[i++]);
      continue;
    }
    let j = i;
    while (j < ds.length && ds[j].kind === "same") j++;
    const head = i === 0 ? 0 : AROUND;
    const tail = j === ds.length ? 0 : AROUND;
    if (j - i <= head + tail + 1) out.push(...ds.slice(i, j));
    else {
      out.push(...ds.slice(i, i + head));
      out.push({ kind: "gap", oldNo: 0, newNo: 0, text: `… 같은 줄 ${(j - i - head - tail).toLocaleString()}개` });
      out.push(...ds.slice(j - tail, j));
    }
    i = j;
  }
  return out;
}

/** Text of a side, or null when it has none to show. */
export function textOf(s: ChangeSides, side: "old" | "new"): string | null {
  const f = s[side];
  return f?.kind === "text" && !s.oldLink && !s.newLink ? f.content : null;
}

/** The lines of a row; empty when there is no text to show. */
export function paneLines(c: UnitChange | null, units: FileUnits | null, sides: ChangeSides): PaneLine[] {
  const oldText = textOf(sides, "old");
  const newText = textOf(sides, "new");
  // an empty text has no lines, not one empty line
  const oldAll = oldText ? linesOf(oldText) : [];
  const newAll = newText ? linesOf(newText) : [];
  if (c && units?.parsed) return unitLines(c, units, oldAll, newAll);
  if (sides.state === "missingOld") return newAll.map((text, i) => ({ kind: "same", oldNo: 0, newNo: i + 1, text }));
  if ((sides.old && oldText === null) || (sides.new && newText === null)) return [];
  return hunks(diffLines(oldAll, newAll, 1, 1));
}

/** Where the code surface goes for a row: the first line that is there now and differs. */
export function placeOf(lines: PaneLine[], c: UnitChange | null, units: FileUnits | null): number {
  const first = lines.findIndex((l) => l.kind === "old" || l.kind === "new");
  if (first >= 0) {
    for (let i = first; i < lines.length; i++) if (lines[i].newNo) return lines[i].newNo;
    for (let i = first; i >= 0; i--) if (lines[i].newNo) return lines[i].newNo;
  }
  if (c?.new) return c.new.from;
  // a removed declaration: the end of the one before it
  const at = c && units ? units.changes.indexOf(c) : -1;
  for (let i = at - 1; i >= 0; i--) {
    const u = units!.changes[i].new;
    if (u) return u.to;
  }
  return 1;
}

/** A row against the text it was read in: what paneLines takes. */
export interface SinceView {
  change: UnitChange | null;
  units: FileUnits | null;
  sides: ChangeSides;
}

/**
 * The change of a row since it was read, or in words why it cannot be told.
 * kept: the text the core kept with the mark that holds these hashes.
 */
export function sinceView(path: string, row: Row, hashes: string[], kept: string | null, units: FileUnits | null, sides: ChangeSides): SinceView | string {
  if (kept === null) return "읽은 글의 사본이 남아 있지 않아 읽은 뒤 바뀐 줄을 따로 보일 수 없습니다.";
  const old: FileData = { path, kind: "text", size: kept.length, content: kept, invalidUtf8: false, invalidBytes: 0, lineEnding: "", hash: "", modTime: 0 };
  const s: ChangeSides = { ...sides, state: "ok", reason: "", old, oldLink: "" };
  const now = textOf(s, "new");
  if (s.new && now === null) return "지금은 글이 아니라 읽은 글과 견줄 수 없습니다.";
  const other = "남은 사본의 것이 읽음으로 표시한 그것인지 확실하지 않아 읽은 뒤 바뀐 줄을 따로 보일 수 없습니다.";
  // the mark of a whole text is the hash of its bytes
  if (!row.key) return hashes.includes(sha256(kept)) ? { change: null, units: null, sides: s } : other;
  try {
    const u = splitFile(path, kept, now);
    const change = sinceRead(row, hashes, u, units);
    return change ? { change, units: u, sides: s } : other;
  } catch (e) {
    if (!(e instanceof TooLarge)) throw e;
    return `${e.message} 선언으로 나누지 않으므로 읽은 뒤 바뀐 줄을 따로 보일 수 없습니다.`;
  }
}

/**
 * Where a row of a commit is in the file as it is now. line: its place in the
 * text of the commit. found: the declaration, or for a file without any the
 * line, is still there; differs: the file has another text than the commit.
 */
export function placeNow(path: string, c: UnitChange | null, line: number, then: string | null, now: string): { line: number; found: boolean; differs: boolean } {
  const a = then === null ? [] : linesOf(then), b = linesOf(now);
  const differs = then === null || a.length !== b.length || a.some((l, i) => l !== b[i]);
  if (!differs) return { line, found: true, differs };
  const same = matchLines(a, b).indexOf(line - 1) + 1;
  const u = c && (c.new ?? c.old)!;
  if (!u || u.kind === "file") return { line: same || 1, found: same > 0, differs };
  let at: Unit[] = [];
  try {
    at = splitFile(path, null, now).changes.flatMap((x) => (x.new?.key === u.key ? [x.new] : []));
  } catch (e) {
    if (!(e instanceof TooLarge)) throw e;
  }
  const to = at.find((x) => x.ordinal === u.ordinal) ?? at[0];
  if (!to) return { line: 1, found: false, differs };
  return { line: same >= to.from && same <= to.to ? same : to.from, found: true, differs };
}

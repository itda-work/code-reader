// What the reader still has to read in one file: the changes of units.ts held
// against the read marks. Pure; the core stores the marks.
import type { FileMarks } from "./bridge/types";
import { readKey, unitLabel, type FileUnits, type UnitChange } from "./units";

/** 안 읽음, 다시 바뀜, 읽은 뒤 되돌아감, 읽은 뒤 사라짐, 읽음 */
export type RowState = "unread" | "again" | "reverted" | "gone" | "read";

export interface Row {
  /** the key of its mark; "" is the file itself. Units may share it, so it does not name a row. */
  key: string;
  label: string;
  container: string[];
  state: RowState;
  /** null: the file itself, or a declaration neither side has */
  change: UnitChange | null;
  /** what its mark holds once it is read; nothing for what is gone */
  own: string[];
  unsure: boolean;
  /** only blanks differ */
  folded: boolean;
}

function ids({ old, new: now }: UnitChange): string[] {
  const u = (now ?? old)!, sign = now ? "" : "-";
  return [sign + u.hash + u.turn, sign + u.rawHash + u.turn];
}

const differs = (c: UnitChange) => c.cls !== "same" || c.moved;

/** Before the edges (units.ts) in the mark of the file itself; a token never looks like it. */
const EDGES = "edges:";

/**
 * The rows of one file, in the order of its text; what is gone comes last.
 * units null: the file is not split (mode, link, binary, too big) and is one
 * row. same: the file as a whole equals the base (ChangedFile.kind "same").
 */
export function rowsOf(units: FileUnits | null, marks: FileMarks, base: string, token: string, same = false): Row[] {
  /** the marks of this review that still say something was read */
  const under = Object.entries(marks).filter(([, m]) => m.base === base && m.hashes.length);
  if (!units) {
    if (!same) return [fileRow(marks, token)];
    // a file that came and went: each of its declarations that was read is gone
    if (token === "gone") return under.filter(([, m]) => !m.hashes.includes(token)).map(([key]) => goneRow(key, token, false));
    return !under.length || marks[""]?.hashes.includes(token) ? [] : [fileRow(marks, token, "reverted")];
  }
  const byKey = new Map<string, UnitChange[]>();
  for (const c of units.changes) {
    const group = byKey.get(c.key);
    if (group) group.push(c);
    else byKey.set(c.key, [c]);
  }

  const states = new Map<UnitChange, RowState>();
  for (const [key, group] of byKey) {
    const mark = marks[key];
    const marked = new Set(mark?.hashes);
    const read = (c: UnitChange) => ids(c).some((h) => marked.has(h));
    const now = new Set(group.flatMap(ids));
    // A mark whose hashes are all still here was made for other units of this
    // key (cfg variants, overloads): it says nothing about this one.
    const stale = !!mark && mark.hashes.some((h) => !now.has(h));
    for (const c of group) if (differs(c)) states.set(c, read(c) ? "read" : stale ? "again" : "unread");
    if (stale && mark.base === base && !group.some((c) => states.has(c) && !read(c))) {
      const back = group.find((c) => !differs(c) && !read(c));
      if (back) states.set(back, "reverted");
    }
  }

  const rows = units.changes.filter((c) => states.has(c)).map((c): Row => {
    const u = (c.new ?? c.old)!;
    return {
      key: c.key, label: unitLabel(u), container: u.container, state: states.get(c)!, change: c, own: ids(c),
      unsure: c.unsure || (units.broken && !differs(c)),
      folded: c.cls === "whitespace" && !c.moved && !c.unsure,
    };
  });
  for (const [key] of under) if (key && !byKey.has(key)) rows.push(goneRow(key, token, units.broken));

  // Not the token: it is of the whole text, and the row would come back with every edit.
  if (units.edges) rows.unshift(fileRow(marks, EDGES + units.edges));
  else if (under.some(([key, m]) => !key && m.hashes[0].startsWith(EDGES))) rows.unshift({ ...fileRow(marks, "", "reverted"), own: [] });
  // the file itself was marked (its mode, say), and nothing of that is left
  else if (!rows.length && !units.changes.some(differs) && under.some(([key]) => !key)) return rowsOf(null, marks, base, token, true);
  return rows;
}

function fileRow(marks: FileMarks, own: string, state?: RowState): Row {
  const was = marks[""]?.hashes ?? [];
  state ??= was.includes(own) ? "read" : was.length ? "again" : "unread";
  return { key: "", label: "파일 전체", container: [], state, change: null, own: [own], unsure: false, folded: false };
}

function goneRow(key: string, token: string, unsure: boolean): Row {
  if (!key) return { ...fileRow({}, token), state: "gone" };
  return { key, ...readKey(key), state: "gone", change: null, own: [], unsure, folded: false };
}

/**
 * The hashes to send, by key, when these rows are marked read: the marked ones
 * still in the file, and their own. Dropping the others is what makes an older
 * version unread again when it comes back.
 */
export function marksFor(rows: Row[], units: FileUnits | null, marks: FileMarks): Record<string, string[]> {
  const out = new Map<string, Set<string>>(rows.map((r) => [r.key, new Set()]));
  const now = new Map<string, Set<string>>();
  for (const key of out.keys()) now.set(key, new Set());
  for (const c of units?.changes ?? []) for (const h of ids(c)) now.get(c.key)?.add(h);
  for (const [key, set] of out) for (const h of marks[key]?.hashes ?? []) if (now.get(key)!.has(h)) set.add(h);
  for (const r of rows) for (const h of r.own) out.get(r.key)!.add(h);
  return Object.fromEntries([...out].map(([key, set]) => [key, [...set]]));
}

/**
 * The hashes to send to take the mark of a row back. before: what its key held
 * when the row was marked, if that is still known. Another declaration may
 * share the key, so only this one's part goes.
 */
export function undoFor(row: Row, marks: FileMarks, before: string[]): string[] {
  const rest = row.change || !row.key ? (marks[row.key]?.hashes ?? []).filter((h) => !row.own.includes(h)) : []; // else it is no row of its own any more
  return [...new Set([...rest, ...before])];
}

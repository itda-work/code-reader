// The lines of two texts side by side in one list, removed lines in place.
// The matching is internal/author/match.go in TypeScript, with its limits.

export interface DiffLine {
  kind: "same" | "old" | "new";
  /** 0 when the side has no such line */
  oldNo: number;
  newNo: number;
  text: string;
}

const NONE = -1;
// Past these only the common beginning and end are matched, and the lines
// between are shown as all of the old, then all of the new.
const MAX_EDITS = 2000; // insertions plus deletions among lines both sides have
const MAX_STEPS = 50_000_000; // lines looked at
const MAX_SLIDE = 5_000_000; // lines a run of new ones is moved over, which is only for looks

/** oldFrom and newFrom are the line numbers of the first lines. */
export function diffLines(oldLines: string[], newLines: string[], oldFrom: number, newFrom: number): DiffLine[] {
  const toOld = matchLines(oldLines, newLines);
  const out: DiffLine[] = [];
  let i = 0, j = 0;
  const olds = (to: number) => {
    for (; i < to; i++) out.push({ kind: "old", oldNo: oldFrom + i, newNo: 0, text: oldLines[i] });
  };
  const news = (to: number) => {
    for (; j < to; j++) out.push({ kind: "new", oldNo: 0, newNo: newFrom + j, text: newLines[j] });
  };
  toOld.forEach((o, n) => {
    if (o < 0) return;
    olds(o);
    news(n);
    out.push({ kind: "same", oldNo: oldFrom + i++, newNo: newFrom + j++, text: newLines[n] });
  });
  olds(oldLines.length);
  news(newLines.length);
  return out;
}

/**
 * Pair the lines of now with the lines of old: out[i] is the place in old of
 * now[i], or -1. Pairs never cross. A carriage return at the end of a line is
 * ignored on both sides.
 */
export function matchLines(old: string[], now: string[], edits = MAX_EDITS, steps = MAX_STEPS): number[] {
  // lines become numbers: equal number, equal text
  const ids = new Map<string, number>();
  const number = (lines: string[]) => lines.map((l) => {
    if (l.endsWith("\r")) l = l.slice(0, -1);
    let id = ids.get(l);
    if (id === undefined) ids.set(l, (id = ids.size));
    return id;
  });
  const a = number(old), b = number(now);
  const toOld = new Array<number>(b.length).fill(NONE);
  let start = 0;
  while (start < a.length && start < b.length && a[start] === b[start]) {
    toOld[start] = start;
    start++;
  }
  let ea = a.length, eb = b.length;
  while (ea > start && eb > start && a[ea - 1] === b[eb - 1]) toOld[--eb] = --ea;

  // A line only one side has cannot be paired: leave it out, so a text
  // written anew costs nothing.
  const inA = new Set(a.slice(start, ea)), inB = new Set(b.slice(start, eb));
  const pa: number[] = [], pb: number[] = []; // places of the lines both have
  for (let i = start; i < ea; i++) if (inB.has(a[i])) pa.push(i);
  for (let i = start; i < eb; i++) if (inA.has(b[i])) pb.push(i);
  const pairs = myers(a, b, pa, pb, edits, steps);
  if (!pairs) return toOld;
  for (const [i, j] of pairs) toOld[j] = i;

  const toNow = new Array<number>(a.length).fill(NONE);
  toOld.forEach((i, j) => {
    if (i >= 0) toNow[i] = j;
  });
  settle(b, toOld, toNow);
  settle(a, toNow, toOld);
  return toOld;
}

/** A piece of a text (lines joined by one break) to be replaced: offsets in the old one. */
export interface Change {
  from: number;
  to: number;
  insert: string;
}

/**
 * What makes the lines of old those of now: one change for each run of lines
 * without a pair, without the letters both sides of the run begin and end with.
 * Past the limits of matchLines it is a single change.
 */
export function lineChanges(old: string[], now: string[], edits = MAX_EDITS, steps = MAX_STEPS): Change[] {
  const out: Change[] = [];
  let i = 0, j = 0, at = 0; // the first lines not looked at yet, and where i begins
  const put = (oi: number, nj: number) => {
    if (oi === i && nj === j) return;
    // the breaks to the paired lines around belong to it: "" stands for those lines
    const piece = (lines: string[]) => [...(i ? [""] : []), ...lines, ...(oi < old.length ? [""] : [])].join("\n");
    const x = piece(old.slice(i, oi)), y = piece(now.slice(j, nj)), max = Math.min(x.length, y.length);
    let a = 0, b = 0;
    while (a < max && x.charCodeAt(a) === y.charCodeAt(a)) a++;
    while (b < max - a && x.charCodeAt(x.length - 1 - b) === y.charCodeAt(y.length - 1 - b)) b++;
    const from = i ? at - 1 : 0;
    out.push({ from: from + a, to: from + x.length - b, insert: y.slice(a, y.length - b) });
  };
  matchLines(old, now, edits, steps).forEach((o, n) => {
    if (o < 0) return;
    put(o, n);
    for (; i <= o; i++) at += old[i].length + 1;
    j = n + 1;
  });
  put(old.length, now.length);
  return out;
}

/**
 * A longest common subsequence of a[pa...] and b[pb...] (E. Myers, "An O(ND)
 * difference algorithm"); null past the limits.
 */
function myers(a: number[], b: number[], pa: number[], pb: number[], edits: number, steps: number): [number, number][] | null {
  const n = pa.length, m = pb.length;
  if (!n || !m) return [];
  const limit = Math.min(n + m, edits), off = limit + 1;
  const v = new Int32Array(2 * limit + 3);
  const trace: Int32Array[] = []; // v's diagonals -d..d before step d
  for (let d = 0; d <= limit; d++) {
    trace.push(v.slice(off - d, off + d + 1));
    for (let k = -d; k <= d; k += 2) {
      const down = k === -d || (k !== d && v[off + k - 1] < v[off + k + 1]);
      let x = down ? v[off + k + 1] : v[off + k - 1] + 1;
      let y = x - k;
      while (x < n && y >= 0 && y < m && a[pa[x]] === b[pb[y]]) {
        x++;
        y++;
        steps--;
      }
      steps--;
      v[off + k] = x;
      if (x >= n && y >= m) return walkBack(trace, pa, pb, d);
    }
    if (steps < 0) return null;
  }
  return null;
}

function walkBack(trace: Int32Array[], pa: number[], pb: number[], d: number): [number, number][] {
  const out: [number, number][] = [];
  let x = pa.length, y = pb.length;
  for (; d > 0; d--) {
    // what step d read: written by step d-1, diagonals -(d-1)..d-1
    const at = (k: number) => trace[d][k + d];
    const k = x - y;
    const pk = k === -d || (k !== d && at(k - 1) < at(k + 1)) ? k + 1 : k - 1;
    const px = at(pk), py = px - pk;
    while (x > px && y > py) out.push([pa[--x], pb[--y]]);
    x = px;
    y = py;
  }
  while (x > 0 && y > 0) out.push([pa[--x], pb[--y]]);
  return out;
}

/**
 * Move each run of unpaired lines as far down as its text allows, as git does.
 * Without it, a function added above another may take the other's closing
 * brace. seq is the side with the runs, m its pairing, inv the other side's.
 */
function settle(seq: number[], m: number[], inv: number[]) {
  let left = MAX_SLIDE;
  for (let s = seq.length - 1; s >= 0 && left > 0; s--) {
    if (m[s] >= 0 || (s > 0 && m[s - 1] < 0)) continue; // not the first line of a run
    let from = s, to = s + 1;
    for (;;) {
      while (to < seq.length && m[to] < 0) to++;
      if (to >= seq.length || seq[from] !== seq[to]) break;
      const o = m[to];
      m[from] = o;
      inv[o] = from;
      m[to] = NONE;
      from++;
      to++;
      left--;
    }
  }
}

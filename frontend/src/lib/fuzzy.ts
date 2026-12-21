// Fuzzy path matching for quick open (⌘P).
//
// A query matches a path when its characters appear in order (case ignored).
// Among the possible alignments the best-scoring one is chosen with a small
// dynamic program: matches at the start of a path segment or word, runs of
// consecutive characters, and characters in the file name score more; gaps
// cost. Shorter paths win ties.

export interface Prepared {
  path: string; // as listed (used to open the file)
  text: string; // NFC form: what is matched and shown
  lower: string;
  base: number; // index where the file name starts
}

export interface Match {
  path: string;
  text: string; // positions index into this
  score: number;
  positions: number[];
}

const BONUS_SEGMENT = 12; // after "/" or at the start
const BONUS_WORD = 9; // after _ - . or space
const BONUS_CAMEL = 8; // lower -> Upper
const BONUS_CONSECUTIVE = 8;
const BONUS_BASENAME = 3;
const GAP_START = 2;
const GAP_EXTEND = 0.6;
const LENGTH_PENALTY = 0.05;

// Hangul file names can come from disk decomposed (NFD); queries are typed
// composed (NFC). Match on the NFC form.
export function prepare(path: string): Prepared {
  const text = path.normalize("NFC");
  return { path, text, lower: text.toLowerCase(), base: text.lastIndexOf("/") + 1 };
}

function boundary(path: string, j: number): number {
  if (j === 0) return BONUS_SEGMENT;
  const prev = path[j - 1];
  if (prev === "/") return BONUS_SEGMENT;
  if (prev === "_" || prev === "-" || prev === "." || prev === " ") return BONUS_WORD;
  const c = path[j];
  if (prev >= "a" && prev <= "z" && c >= "A" && c <= "Z") return BONUS_CAMEL;
  return 0;
}

function isSubsequence(q: string, s: string): boolean {
  let j = 0;
  for (let i = 0; i < q.length; i++) {
    j = s.indexOf(q[i], j);
    if (j < 0) return false;
    j++;
  }
  return true;
}

// Scratch buffers reused across calls (scoring is synchronous).
let bufA = new Float64Array(256);
let bufB = new Float64Array(256);

/** Score one prepared path. q must be lower case. Returns null when it does not match. */
export function score(q: string, p: Prepared, withPositions = false): Match | null {
  const m = q.length;
  const s = p.lower;
  const n = s.length;
  if (m === 0) return { path: p.path, text: p.text, score: -n * LENGTH_PENALTY, positions: [] };
  if (m > n || !isSubsequence(q, s)) return null;

  const NEG = -1e9;
  if (bufA.length < n) {
    bufA = new Float64Array(n * 2);
    bufB = new Float64Array(n * 2);
  }
  // only evaluated where a query character sits
  const cs = (j: number) => 1 + boundary(p.text, j) + (j >= p.base ? BONUS_BASENAME : 0);

  let prev = bufA;
  let cur = bufB;
  // back[i*n + j]: column of q[i-1]'s match when q[i] is matched at j
  const back = withPositions ? new Int32Array(m * n).fill(-1) : null;

  for (let j = 0; j < n; j++) prev[j] = s[j] === q[0] ? cs(j) : NEG;
  for (let i = 1; i < m; i++) {
    cur.fill(NEG, 0, n);
    let runMax = NEG; // max over k <= j-2 of prev[k] + GAP_EXTEND*k
    let runArg = -1;
    for (let j = 1; j < n; j++) {
      if (j >= 2) {
        const v = prev[j - 2] + GAP_EXTEND * (j - 2);
        if (v > runMax) {
          runMax = v;
          runArg = j - 2;
        }
      }
      if (s[j] !== q[i]) continue;
      const adj = prev[j - 1] > NEG / 2 ? prev[j - 1] + BONUS_CONSECUTIVE : NEG;
      const gap = runMax > NEG / 2 ? runMax - GAP_START - GAP_EXTEND * (j - 1) : NEG;
      if (adj >= gap && adj > NEG / 2) {
        cur[j] = adj + cs(j);
        if (back) back[i * n + j] = j - 1;
      } else if (gap > NEG / 2) {
        cur[j] = gap + cs(j);
        if (back) back[i * n + j] = runArg;
      }
    }
    [prev, cur] = [cur, prev];
  }
  let best = NEG;
  let end = -1;
  for (let j = m - 1; j < n; j++) {
    if (prev[j] > best) {
      best = prev[j];
      end = j;
    }
  }
  if (end < 0) return null;
  const positions: number[] = [];
  if (back) {
    let j = end;
    for (let i = m - 1; i >= 0 && j >= 0; i--) {
      positions.push(j);
      j = i > 0 ? back[i * n + j] : -1;
    }
    positions.reverse();
  }
  return { path: p.path, text: p.text, score: best - n * LENGTH_PENALTY, positions };
}

export function normalizeQuery(query: string): string {
  return query.normalize("NFC").trim().toLowerCase().replace(/\s+/g, "");
}

/** Items that can match q (a subsequence check only); used to narrow the next keystroke. */
export function candidates(q: string, items: Prepared[]): Prepared[] {
  return q ? items.filter((p) => isSubsequence(q, p.lower)) : items;
}

/** Rank prepared paths for a query; returns the best `limit` with match positions. */
export function rank(query: string, items: Prepared[], limit = 50): Match[] {
  const q = normalizeQuery(query);
  if (!q) {
    return items.slice(0, limit).map((p) => ({ path: p.path, text: p.text, score: 0, positions: [] }));
  }
  // keep the best `limit` in order with binary insertion
  const top: { s: number; p: Prepared }[] = [];
  const better = (a: { s: number; p: Prepared }, b: { s: number; p: Prepared }) =>
    a.s > b.s || (a.s === b.s && (a.p.path.length < b.p.path.length || (a.p.path.length === b.p.path.length && a.p.path < b.p.path)));
  for (const p of items) {
    const r = score(q, p);
    if (!r) continue;
    const e = { s: r.score, p };
    if (top.length === limit && !better(e, top[limit - 1])) continue;
    let lo = 0;
    let hi = top.length;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (better(e, top[mid])) hi = mid;
      else lo = mid + 1;
    }
    top.splice(lo, 0, e);
    if (top.length > limit) top.pop();
  }
  return top.map((t) => score(q, t.p, true)!);
}

// Places an answer names, path:line or path:start-end, found in its text.
// Whether such a place exists only the core can say (CheckPlaces).

export interface Cite {
  /** where it is in the text */
  from: number;
  to: number;
  path: string;
  first: number;
  last: number;
}

const LONGEST = 400;
/** What cannot be part of a path in running text (in `code` a space can). */
const breaks = /[\s`"'<>()[\]{}|*,;:=“”‘’「」『』《》〈〉（）—→·…]/;

/**
 * The places named in s, in order. whole: s is a piece of `code`, which may be
 * one place whose path has spaces in it.
 */
export function findCites(s: string, whole = false): Cite[] {
  const lines = (a: string, b?: string) => ({ first: Number(a), last: Number(b ?? a) });
  if (whole && s.length <= LONGEST) {
    const m = /^([^:\n]*\p{L}[^:\n]*):(\d{1,7})(?:[-–](\d{1,7}))?$/u.exec(s);
    if (m && !/^\s|\s$/.test(m[1])) return [{ from: 0, to: s.length, path: m[1], ...lines(m[2], m[3]) }];
  }
  const out: Cite[] = [];
  let end = 0;
  // from each ":number" back to where the path starts, so that a long text
  // without any is gone through once
  for (const m of s.matchAll(/:(\d{1,7})(?:[-–](\d{1,7}))?(?!\d)/g)) {
    let at = m.index;
    while (at > end && m.index - at < LONGEST && !breaks.test(s[at - 1])) at--;
    const path = s.slice(at, m.index);
    // a time (10:30), an address (http://host:80) or a ratio is no place
    if (!/\p{L}/u.test(path) || !/[./]/.test(path) || path.startsWith("//")) continue;
    end = m.index + m[0].length;
    out.push({ from: at, to: end, path, ...lines(m[1], m[2]) });
  }
  return out;
}

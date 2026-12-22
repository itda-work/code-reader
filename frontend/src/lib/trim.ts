// Cutting the end of a text that is not trusted. /[ \t]+$/ and its like start
// again at every sign of a long run inside a line, so one line of 80,000
// blanks holds the screen for seconds; going back from the end does not.

/** s without the signs of `set` at its end. */
export function dropEnd(s: string, set: string): string {
  let n = s.length;
  while (n && set.includes(s[n - 1])) n--;
  return s.slice(0, n);
}

/** A heading's text without its marks: "# a #", or the line drawn under it. */
export function headingText(s: string): string {
  s = s.replace(/^#+[ \t]*/, "");
  const t = dropEnd(s, " \t"), h = dropEnd(t, "#");
  if (h !== t && /[ \t]$/.test(h)) s = dropEnd(h, " \t");
  return s.replace(/\n[=-]+\s*$/, "");
}

/** What stands between the backticks of a piece of `code`. */
export function codeText(s: string): string {
  const t = dropEnd(s, "`");
  return (t.length < s.length && t.endsWith(" ") ? t.slice(0, -1) : t).replace(/^`+ ?/, "");
}

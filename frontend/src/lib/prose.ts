// Prose files: long lines are wrapped at the window width (never in code files).

const PROSE_EXT = /\.(md|markdown|mdown|mkd|txt|text|rst|adoc|asciidoc)$/i;
// names without an extension (or with a dash part: LICENSE-MIT, LICENSE-APACHE)
const PROSE_NAME = /^(readme|license|licence|copying|copyright|changelog|changes|history|news|authors|contributors|contributing|notice|install|todo|thanks|patents|code_of_conduct|security)(-[\w.-]+)?$/i;

/** Is the file at path a prose file (wrapped at the window width)? */
export function isProseFile(path: string): boolean {
  const base = path.slice(path.lastIndexOf("/") + 1);
  if (PROSE_EXT.test(base)) return true;
  if (!base.includes(".") || /^[^.]+-[\w.-]+$/.test(base)) return PROSE_NAME.test(base);
  return false;
}

/**
 * Columns a wrapped continuation of this line is indented by: the end of a
 * list bullet (`-`, `*`, `+`, `1.`, `1)`) or of a quote (`>`, `> >`), with the
 * spaces before and after it. 0 for any other line.
 */
export function hangingIndent(text: string, tabSize = 4): number {
  const m = /^([ \t]*)(?:(?:[-*+]|\d{1,9}[.)])[ \t]+|(?:>[ \t]?)+)/.exec(text);
  if (!m || m[0].length >= text.length) return 0; // a bare bullet has nothing to hang
  let col = 0;
  for (const c of m[0]) col = c === "\t" ? col + tabSize - (col % tabSize) : col + 1;
  return col;
}

/**
 * Longest line, in UTF-16 units, that is still wrapped. CodeMirror draws a
 * longer wrapped line only in part and guesses its height, and the line
 * numbers then drift from the lines (seen with a 200 KB line); a file with
 * such a line is shown unwrapped, which CodeMirror draws exactly.
 */
export const WRAP_MAX = 10_000;

/** Whether some line of text is longer than max. */
export function hasLineOver(text: string, max = WRAP_MAX): boolean {
  let at = 0;
  while (at <= text.length) {
    const nl = text.indexOf("\n", at);
    const end = nl < 0 ? text.length : nl;
    if (end - at > max) return true;
    if (nl < 0) return false;
    at = nl + 1;
  }
  return false;
}

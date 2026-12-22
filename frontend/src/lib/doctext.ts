// Doc comment text, apart from drawing: which lines make one block, what the
// prose is once the comment markers are taken off, how Python docstrings break
// into paragraphs, and what kind of place a link points to. No DOM here.
import { dropEnd } from "./trim";

/** A doc comment block in source lines: whole lines from..to (1-based, inclusive). */
export interface DocBlock {
  /** document offsets of the whole lines (line start of the first, line end of the last) */
  from: number;
  to: number;
  firstLine: number;
  lastLine: number;
  lang: "rust" | "python";
  /** columns of indentation before the comment */
  indent: number;
  /** the prose text (markers taken off) */
  text: string;
  /** for each line of text: the source line (1-based) and the UTF-16 column text line 0 starts at */
  map: { line: number; col: number }[];
}

export interface SourceLine {
  number: number;
  from: number;
  text: string;
}

const lead = (s: string) => s.length - s.trimStart().length;

/** Leading columns of s (tabs to tabSize). */
export function columns(s: string, tabSize = 4): number {
  let col = 0;
  for (const c of s) {
    if (c === " ") col++;
    else if (c === "\t") col += tabSize - (col % tabSize);
    else break;
  }
  return col;
}

/**
 * Take the markers off Rust line doc comments (`///` or `//!`, one kind per
 * block). Like rustdoc, the smallest indentation after the marker is removed
 * from every line, so `/// text` loses its one space and indented code keeps
 * its relative indentation.
 */
export function stripRustLines(lines: SourceLine[]): { text: string; map: { line: number; col: number }[] } {
  const bodies = lines.map((l) => {
    const at = lead(l.text) + 3;
    return { line: l.number, col: at, body: l.text.slice(at) };
  });
  return unindent(bodies);
}

// Take the markers off a Rust block doc comment (slash-star-star or slash-star-bang), given its source lines.
export function stripRustBlock(lines: SourceLine[]): { text: string; map: { line: number; col: number }[] } {
  const bodies = lines.map((l, i) => {
    let col = 0;
    let body = l.text;
    if (i === 0) {
      col = lead(body) + 3;
      body = body.slice(col);
    }
    if (i === lines.length - 1) {
      const end = body.lastIndexOf("*/");
      if (end >= 0) body = body.slice(0, end);
    }
    return { line: l.number, col, body };
  });
  // a leading " * " on every line after the first is a margin (as rustdoc does)
  const rest = bodies.slice(1).filter((b) => b.body.trim() !== "");
  if (rest.length && rest.every((b) => /^\s*\*(?!\/)/.test(b.body))) {
    for (const b of bodies.slice(1)) {
      const m = /^\s*\*/.exec(b.body);
      if (m) {
        b.col += m[0].length;
        b.body = b.body.slice(m[0].length);
      }
    }
  }
  while (bodies.length && bodies[0].body.trim() === "") bodies.shift();
  while (bodies.length && bodies[bodies.length - 1].body.trim() === "") bodies.pop();
  return unindent(bodies);
}

function unindent(bodies: { line: number; col: number; body: string }[]) {
  let min = Infinity;
  for (const b of bodies) if (b.body.trim()) min = Math.min(min, lead(b.body));
  if (!isFinite(min)) min = 0;
  const map: { line: number; col: number }[] = [];
  const out: string[] = [];
  for (const b of bodies) {
    const cut = Math.min(min, lead(b.body));
    out.push(b.body.slice(cut).trimEnd());
    map.push({ line: b.line, col: b.col + cut });
  }
  return { text: out.join("\n"), map };
}

/** The text of a Python string literal used as a docstring: prefixes and quotes off. */
export function docstringBody(literal: string): string {
  const m = /^([rRuUbBfF]{0,2})("""|'''|"|')/.exec(literal);
  if (!m) return literal;
  const q = m[2];
  let s = literal.slice(m[0].length);
  if (s.endsWith(q)) s = s.slice(0, s.length - q.length);
  return s;
}

/** PEP 257 trim: tabs expanded, the common indentation of lines after the first removed, blank lines at both ends dropped. */
export function trimDocstring(s: string): string {
  const lines = s.replace(/\t/g, "        ").split("\n");
  let indent = Infinity;
  for (const l of lines.slice(1)) {
    const t = l.trimStart();
    if (t) indent = Math.min(indent, l.length - t.length);
  }
  const out = [lines[0].trim()];
  if (isFinite(indent)) for (const l of lines.slice(1)) out.push(l.slice(indent).trimEnd());
  while (out.length && !out[out.length - 1]) out.pop();
  while (out.length && !out[0]) out.shift();
  return out.join("\n");
}

export interface Para {
  lines: string[];
  /** keep the line breaks (indented lines, lists, section heads, underlines) */
  keep: boolean;
}

const LIST = /^\s*(?:[-*+•]|\d+[.)]|\(\w+\))\s+/;
const SECTION = /^\s*[A-Za-z_][\w ]*:\s*$/; // Args:  Returns:  Raises:
const UNDERLINE = /^\s*([-=~^"'`#*+])\1{2,}\s*$/; // ----- under a NumPy/reST section name

/**
 * Paragraphs of a trimmed docstring: blank lines part them, lines of a
 * paragraph are joined, except in a paragraph with an indented line, a list
 * line, a `Name:` line or an underline, whose line breaks are kept.
 */
export function pyParagraphs(text: string): Para[] {
  const out: Para[] = [];
  let cur: string[] = [];
  const flush = () => {
    if (!cur.length) return;
    const keep = cur.some((l) => /^\s/.test(l) || LIST.test(l) || SECTION.test(l) || UNDERLINE.test(l));
    out.push({ lines: keep ? cur : [cur.map((l) => l.trim()).join(" ")], keep });
    cur = [];
  };
  for (const l of text.split("\n")) {
    if (!l.trim()) flush();
    else cur.push(l);
  }
  flush();
  return out;
}

/** ``x`` and `x` in docstring text as code; the rest as plain text. */
export function pyInline(text: string): { code: boolean; text: string }[] {
  const out: { code: boolean; text: string }[] = [];
  const re = /``([^`]+?)``|`([^`\n]+?)`/g;
  let at = 0;
  for (let m; (m = re.exec(text)); ) {
    if (m.index > at) out.push({ code: false, text: text.slice(at, m.index) });
    out.push({ code: true, text: m[1] ?? m[2] });
    at = m.index + m[0].length;
  }
  if (at < text.length) out.push({ code: false, text: text.slice(at) });
  return out;
}

export type LinkKind = "code" | "external" | "anchor" | "other";

/**
 * What a link points to. Anything with a scheme (`http:`, `mailto:`,
 * `javascript:`, `data:`…) or starting with `//` is external; `#x` is an
 * anchor; a Rust path (`Foo`, `crate::a::B`, `fn@f`, `f()`, `m!`) is code;
 * anything else (a relative file name, a URL without scheme) is other.
 */
export function linkKind(dest: string): LinkKind {
  const d = dest.trim();
  if (/^[a-z][a-z0-9+.-]*:(?!:)/i.test(d) || d.startsWith("//")) return "external";
  if (d.startsWith("#")) return "anchor";
  if (codePath(d) !== null) return "code";
  return "other";
}

/** The Rust path a code link names (disambiguator, backticks, `()` and `!` off), or null. */
export function codePath(dest: string): string | null {
  let d = dropEnd(dest.trim().replace(/^`+/, ""), "`");
  d = d.replace(/^(?:struct|enum|trait|union|module|mod|const|constant|fn|function|method|derive|type|value|macro|prim|primitive|field|variant|tyalias|static)@/, "");
  d = dropEnd(d.replace(/^`+/, ""), "`").replace(/(?:\(\)|!)$/, "");
  if (/^(?:(?:crate|self|super)::)*[A-Za-z_][A-Za-z0-9_]*(?:::[A-Za-z_][A-Za-z0-9_]*)*$/.test(d)) return d;
  return null;
}

/** Does a fence info string mean Rust (as rustdoc reads it)? */
export function fenceIsRust(info: string): boolean {
  const words = info.split(/[\s,]+/).filter(Boolean);
  if (!words.length) return true;
  const rustdoc = /^(rust|ignore|should_panic|no_run|compile_fail|edition\d+|test_harness|standalone_crate|E\d{4})$/;
  return words.every((w) => rustdoc.test(w) || w.startsWith("ignore-"));
}

/** Lines of a Rust doc-test as rustdoc shows them: `# ` lines hidden, `##` shown as `#`. */
export function visibleRustLines(code: string): string[] {
  const out: string[] = [];
  for (const l of code.split("\n")) {
    const t = l.trimStart();
    if (t === "#" || t.startsWith("# ")) continue;
    out.push(t.startsWith("##") ? l.replace("##", "#") : l);
  }
  return out;
}

/**
 * Group Rust line doc comments into blocks: one block per run of the same
 * marker (`///` or `//!`) on consecutive lines, each alone on its line.
 */
export function groupRustLines(comments: { line: number; marker: string }[]): { first: number; last: number; marker: string }[] {
  const out: { first: number; last: number; marker: string }[] = [];
  for (const c of comments) {
    const prev = out[out.length - 1];
    if (prev && prev.marker === c.marker && prev.last === c.line - 1) prev.last = c.line;
    else out.push({ first: c.line, last: c.line, marker: c.marker });
  }
  return out;
}

/** The 1-based line and UTF-16 column in the source of a 0-based offset in a block's text. */
export function sourceAt(block: Pick<DocBlock, "text" | "map">, offset: number): { line: number; col: number } {
  let line = 0, start = 0;
  for (let i = 0; i < offset && i < block.text.length; i++) {
    if (block.text.charCodeAt(i) === 10) {
      line++;
      start = i + 1;
    }
  }
  const m = block.map[Math.min(line, block.map.length - 1)];
  return { line: m.line, col: m.col + (offset - start) };
}

/**
 * Where the top of the screen should be after blocks change, as a pure rule
 * (the editor keeps it itself; this is the rule its tests measure against):
 * the source line that was first on screen stays first.
 */
export function keepReadingLine(before: { line: number }, blocks: { firstLine: number; lastLine: number }[]): number {
  for (const b of blocks) if (before.line >= b.firstLine && before.line <= b.lastLine) return b.firstLine;
  return before.line;
}

// Colours for code drawn outside the editor. The whole text is parsed once and
// each line takes its part, so a line inside a long string or comment has the
// colour it has in the editor.
import type { Language } from "@codemirror/language";
import type { Tree } from "@lezer/common";
import { highlightTree } from "@lezer/highlight";
import { isDocstring, isRustDoc } from "./cm/docComments";
import { byBeginning, commentLines } from "./comments";
import { highlight } from "./cm/theme";

/** Text longer than this stays without colours: its parse would hold the screen. */
export const COLOURED = 500_000;
/** Of one line, how much is coloured, and how much is drawn at all: a built file is one line of any length. */
const LINE_COLOURED = 1000;
export const LINE_DRAWN = 10_000;

/** For the tests: how many texts were parsed. */
export const stats = { parsed: 0 };

export interface Piece {
  text: string;
  cls: string;
}

// Characters that cannot be seen, or that turn the text around them. Every place
// that draws code or prose shows them, from this one list: Unicode says which
// have no picture of their own, and the controls, the two separators and
// U+FFF9-FFFC come on top.
const HIDDEN = "[\\u0000-\\u0008\\u000b-\\u001f\\u007f-\\u009f\\u2028\\u2029\\ufff9-\\ufffc\\p{Default_Ignorable_Code_Point}]";
// U+2139 is a letter, too: a name can have it
const PICTURE = "(?!\\u2139)\\p{Extended_Pictographic}";
// Those that change what is seen, where they do: two names that differ in one of
// these do not look the same. Whether U+200C and U+200D change anything in the
// scripts of India is up to the font, so they have a sign there. Each takes the
// character before it along, for a lookbehind is an error in the web view of an
// older system; none of these begins with one that is hidden.
const LEFT_ALONE = [
  // one picture of two emoji, and one selector after an emoji or in a keycap
  `${PICTURE}(?:\\ufe0f|[\\u{1f3fb}-\\u{1f3ff}])?\\u200d(?=${PICTURE})`,
  `\\p{Extended_Pictographic}\\ufe0f|${PICTURE}\\ufe0e|[0-9#*]\\ufe0f(?=\\u20e3)`,
  // the flags of England, Scotland and Wales: the only ones there are
  "\\u{1f3f4}\\u{e0067}\\u{e0062}(?:\\u{e0065}\\u{e006e}\\u{e0067}|\\u{e0073}\\u{e0063}\\u{e0074}|\\u{e0077}\\u{e006c}\\u{e0073})\\u{e007f}",
  // Arabic letters: U+200C after one that would join the next
  "(?![\\u0620-\\u0625\\u0627\\u0629\\u062f-\\u0632\\u063b-\\u063f\\u0648\\u0671-\\u0677\\u0688-\\u0699\\u06c0\\u06c3-\\u06cb\\u06cd\\u06cf\\u06d2-\\u06d5\\u06e5\\u06e6\\u06ee\\u06ef])(?=\\p{L})[\\u0620-\\u06ff][\\u064b-\\u0655\\u0670]*\\u200c(?=[\\u0620\\u0622-\\u064a\\u066e-\\u0673\\u0675-\\u06d3\\u06fa-\\u06ff])",
].join("|");
/** Finds each of them, as group 1. A match without that group is one to leave as it is. */
const HIDDEN_ALL = new RegExp(`${LEFT_ALONE}|(${HIDDEN})`, "gu");
/** What is left alone is known by the letters beside it: so many are looked at on either side of a part. */
const BESIDE = 16;

/**
 * Where they are in s, and which: one can be two units long. Of a part of a
 * text, give the whole and where the part begins and ends: a cut can lie in the
 * middle of an emoji, and either half alone would have a sign.
 */
export function* unseen(s: string, from = 0, to = s.length): Generator<[at: number, c: string]> {
  const a = Math.max(0, from - BESIDE);
  for (const m of s.slice(a, to + BESIDE).matchAll(HIDDEN_ALL)) {
    const at = a + m.index;
    if (at >= to) return;
    if (m[1] !== undefined && at >= from) yield [at, m[1]];
  }
}

function each(s: string, from: number, to: number, sign: (c: string) => string): string {
  let out = "", at = from;
  for (const [i, c] of unseen(s, from, to)) {
    out += s.slice(at, i) + sign(c);
    at = i + c.length;
  }
  return out + s.slice(at, to);
}

export const dot = (c: string) => `•${c.codePointAt(0)!.toString(16)}`;
/** Letters that are written from the right to the left. */
const LEFTWARD = /[\u0590-\u08ff\ufb1d-\ufdff\ufe70-\ufefc\u{10800}-\u{10fff}\u{1e800}-\u{1efff}]/u;
/** How many of a text get their numbers; more would make a line many times as long, and a list of such lines slow. */
const NUMBERED = 40;
/**
 * Text with their numbers in it, for a name, a path, a title: every text of a
 * repository that is drawn as one string goes through here or through signed.
 * Where there are Arabic or Hebrew letters each number stands in an isolate, or
 * those next to it would split it. Only there: a thousand rows with isolates
 * take the web view five times as long.
 */
export function dotted(s: string, from = 0, to = s.length): string {
  let n = 0, alone: boolean | undefined;
  return each(s, from, to, (c) => (n++ >= NUMBERED ? letter(c) : (alone ??= LEFTWARD.test(s)) ? `\u2066${dot(c)}\u2069` : dot(c)));
}

/** Pieces of one text, which are drawn apart. */
export function dottedEach(pieces: string[]): string[] {
  const s = pieces.join("");
  let at = 0;
  return pieces.map((p) => dotted(s, at, (at += p.length)));
}

/** The sign of one without its number, as long as it is. */
export const letter = (c: string) => (c < " " ? String.fromCharCode(0x2400 + c.charCodeAt(0)) : "•".repeat(c.length));
/** Text with a sign for each and no numbers, where there is no room for them. */
export const signed = (s: string, from = 0, to = s.length) => each(s, from, to, letter);

const pictures = new Intl.Segmenter("en", { granularity: "grapheme" });
/** The last place up to n where s can be cut: not inside a character, or what is seen as one (an emoji of several). */
export function cutAt(s: string, n: number): number {
  if (n <= 0 || n >= s.length) return Math.max(0, Math.min(n, s.length));
  const at = pictures.segment(s.slice(0, n + 64)).containing(n)!.index;
  if (at) return at;
  return /[\udc00-\udfff]/.test(s[n]) && /[\ud800-\udbff]/.test(s[n - 1]) ? n - 1 : n;
}

export class Painted {
  private readonly starts: number[] = [0];
  private readonly tree: Tree | null;
  private found: Map<number, string[]> | null = null;

  constructor(private readonly text: string, lang: Language | null) {
    for (const m of text.matchAll(/\r\n?|\n/g)) this.starts.push(m.index + m[0].length);
    // a grammar may not end a line at a lone CR; the places stay the same
    this.tree = lang && text.length <= COLOURED ? lang.parser.parse(text.replace(/\r(?!\n)/g, "\n")) : null;
    if (this.tree) stats.parsed++;
  }

  /** The comments by line; path tells how one begins where nothing was parsed. */
  comments(path: string): Map<number, string[]> {
    return (this.found ??= commentLines(path, this.text, this.starts, this.tree));
  }

  /** Whether comments() may have missed some: nothing was parsed that tells of them. */
  guesses(path: string): boolean {
    return byBeginning(path, this.tree);
  }

  /** The pieces of a 1-based line whose text is `line`. */
  line(no: number, line: string): Piece[] {
    if (line.length <= LINE_COLOURED) return this.coloured(no, line, line.length);
    // the end of a long line, in few pieces whatever is in it
    const a = cutAt(line, LINE_COLOURED), b = cutAt(line, LINE_DRAWN);
    const out = [...this.coloured(no, line, a), { text: dotted(line, a, b), cls: "" }];
    if (b < line.length) out.push({ text: ` … 이 줄의 뒤 ${(line.length - b).toLocaleString()}자는 그리지 않았습니다`, cls: "cut" });
    return out;
  }

  /** The first `length` of the line. */
  private coloured(no: number, line: string, length: number): Piece[] {
    const from = this.starts[no - 1];
    if (!this.tree || from === undefined) return plain(line, "", 0, length);
    const to = from + length;
    const out: Piece[] = [];
    let at = from;
    const put = (end: number, cls: string) => {
      if (end > at) out.push(...plain(line, cls, at - from, end - from));
      at = Math.max(at, end);
    };
    try {
      highlightTree(this.tree, highlight, (a, b, cls) => {
        put(Math.max(a, from), "");
        put(Math.min(b, to), this.isDoc(a) ? "cm-doc-comment" : cls);
      }, from, to);
    } catch (e) {
      if (!(e instanceof RangeError)) throw e; // nested too deep for the stack
      return plain(line, "", 0, length);
    }
    put(to, "");
    return out;
  }

  /** The editor gives doc comments their own colour; the grammar does not know them. */
  private isDoc(at: number): boolean {
    let n = this.tree!.resolveInner(at, 1);
    if (/^(Line|Block)Comment$/.test(n.name)) return isRustDoc(this.text.slice(n.from, Math.min(n.to, n.from + 4)));
    while (n.name !== "String" && n.parent && n.parent.from === n.from) n = n.parent;
    return n.name === "String" && isDocstring(n);
  }
}

/** Text (from..to of it) in one colour, with what cannot be seen taken out as pieces of their own. */
export function plain(text: string, cls: string, from = 0, to = text.length): Piece[] {
  const out: Piece[] = [];
  let at = from;
  for (const [i, c] of unseen(text, from, to)) {
    if (i > at) out.push({ text: text.slice(at, i), cls });
    out.push({ text: dot(c), cls: "hidden-char" });
    at = i + c.length;
  }
  if (at < to) out.push({ text: text.slice(at, to), cls });
  return out;
}

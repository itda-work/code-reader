// Colours for code drawn outside the editor. The whole text is parsed once and
// each line takes its part, so a line inside a long string or comment has the
// colour it has in the editor.
import type { Language } from "@codemirror/language";
import type { Tree } from "@lezer/common";
import { highlightTree } from "@lezer/highlight";
import { isDocstring, isRustDoc } from "./cm/docComments";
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

// Characters that cannot be seen, or that turn the text around them: shown as
// a dot with its number, as the editor does.
const HIDDEN = /[\u0000-\u0008\u000b-\u001f\u007f-\u009f\u00ad\u061c\u200b-\u200f\u2028-\u202e\u2060-\u2069\ufeff\ufff9-\ufffc]/;
export const HIDDEN_ALL = new RegExp(HIDDEN.source, "g");
export const dot = (c: string) => `•${c.charCodeAt(0).toString(16)}`;
/** The same as one string, for a title. */
export const dotted = (s: string) => s.replace(HIDDEN_ALL, dot);

export class Painted {
  private readonly starts: number[] = [0];
  private readonly tree: Tree | null;

  constructor(private readonly text: string, lang: Language | null) {
    for (const m of text.matchAll(/\r\n?|\n/g)) this.starts.push(m.index + m[0].length);
    this.tree = lang && text.length <= COLOURED ? lang.parser.parse(text) : null;
    if (this.tree) stats.parsed++;
  }

  /** The pieces of a 1-based line whose text is `line`. */
  line(no: number, line: string): Piece[] {
    if (line.length > LINE_COLOURED) {
      return [...this.line(no, line.slice(0, LINE_COLOURED)), ...rest(line)];
    }
    const from = this.starts[no - 1];
    if (!this.tree || from === undefined) return plain(line, "");
    const to = from + line.length;
    const out: Piece[] = [];
    let at = from;
    const put = (end: number, cls: string) => {
      if (end > at) out.push(...plain(this.text.slice(at, end), cls));
      at = Math.max(at, end);
    };
    try {
      highlightTree(this.tree, highlight, (a, b, cls) => {
        put(Math.max(a, from), "");
        put(Math.min(b, to), this.isDoc(a) ? "cm-doc-comment" : cls);
      }, from, to);
    } catch (e) {
      if (!(e instanceof RangeError)) throw e; // nested too deep for the stack
      return plain(line, "");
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

/** The end of a long line, in few pieces whatever is in it. */
function rest(line: string): Piece[] {
  const out = [{ text: line.slice(LINE_COLOURED, LINE_DRAWN).replace(HIDDEN_ALL, dot), cls: "" }];
  if (line.length > LINE_DRAWN) out.push({ text: ` … 이 줄의 뒤 ${(line.length - LINE_DRAWN).toLocaleString()}자는 그리지 않았습니다`, cls: "cut" });
  return out;
}

/** Text in one colour, with what cannot be seen taken out as pieces of their own. */
export function plain(text: string, cls: string): Piece[] {
  if (!HIDDEN.test(text)) return text ? [{ text, cls }] : [];
  const out: Piece[] = [];
  let run = "";
  for (const c of text) {
    if (!HIDDEN.test(c)) {
      run += c;
      continue;
    }
    if (run) out.push({ text: run, cls });
    run = "";
    out.push({ text: dot(c), cls: "hidden-char" });
  }
  if (run) out.push({ text: run, cls });
  return out;
}

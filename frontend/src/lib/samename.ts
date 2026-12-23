// The other places of the name at the cursor. The language server knows which
// places are the same name; without its answer only the letters are compared,
// and the screen must not say more than that.
import { syntaxTree } from "@codemirror/language";
import type { EditorState, Text } from "@codemirror/state";
import type { Highlight, HighlightAnswer } from "./bridge/types";
import type { Lang } from "./nav";

/** Words of 2 to 200 letters, and at most this many places. */
export const SHORTEST = 2, LONGEST = 200, MOST = 5000;

const words = (s: string) => new Set(s.split(" "));
const JS = "abstract any as asserts async await boolean break case catch class const continue debugger declare default delete do else enum export extends false finally for from function get if implements import in infer instanceof interface is keyof let namespace never new null number object of override private protected public readonly return satisfies set static string super switch symbol throw true try type typeof undefined unknown var void while with yield";
/**
 * Words of each language that are no names. A server asked at one of them
 * gives other things (at `return` the ways out of the function).
 */
export const KEYWORDS: Record<Exclude<Lang, "">, ReadonlySet<string>> = {
  rust: words("as async await break const continue crate dyn else enum extern false fn for if impl in let loop match mod move mut pub ref return static struct super trait true type unsafe use where while yield"),
  python: words("False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield"),
  go: words("break case chan const continue default defer else fallthrough false for func go goto if import interface iota map nil package range return select struct switch true type var"),
  typescript: words(JS),
  svelte: words(JS),
};
/** Names the language gives: the same letters all over the file are not the same thing. */
const SELF = words("self Self this super cls");

export const isKeyword = (word: string, lang: Lang): boolean => !!lang && KEYWORDS[lang].has(word);

/**
 * Is the word at w one of the language, not a name? Many can be both (`type`
 * and `get` in TypeScript), so the syntax tree is asked first and the list
 * only where it does not say (not parsed yet, inside a comment).
 */
export function isKeywordAt(state: EditorState, w: Word, lang: Lang): boolean {
  const n = syntaxTree(state).resolveInner(w.from, 1);
  if (n.from === w.from && n.to === w.to) {
    if (/Name|Identifier|Definition/.test(n.name)) return false;
    if (n.name === w.text || n.name === "keyword") return !SELF.has(w.text);
  }
  return isKeyword(w.text, lang);
}

const letter = /[\p{L}\p{N}\p{M}_]/u;
/** Is there a letter of a word at offset i of s (either half of a surrogate pair)? */
function letterAt(s: string, i: number): boolean {
  if (i < 0 || i >= s.length) return false;
  const c = s.charCodeAt(i);
  const at = c >= 0xdc00 && c <= 0xdfff ? i - 1 : i;
  return at >= 0 && letter.test(String.fromCodePoint(s.codePointAt(at)!));
}

export interface Word {
  from: number;
  to: number;
  text: string;
}

/**
 * The word around pos, or null. side 1 or -1: only when the character on that
 * side of pos is part of it (what the pointer is on). Looks no further than
 * LONGEST units each way, so a line of 600,000 signs costs nothing.
 */
export function wordAt(doc: Text, pos: number, side: -1 | 0 | 1 = 0): Word | null {
  const line = doc.lineAt(pos);
  const start = Math.max(line.from, pos - LONGEST - 1);
  const s = doc.sliceString(start, Math.min(line.to, pos + LONGEST + 1));
  const at = pos - start;
  if (side > 0 && !letterAt(s, at) || side < 0 && !letterAt(s, at - 1)) return null;
  let a = at, b = at;
  while (a > 0 && letterAt(s, a - 1)) a--;
  while (b < s.length && letterAt(s, b)) b++;
  return a === b || b - a > LONGEST ? null : { from: start + a, to: start + b, text: s.slice(a, b) };
}

/** Every place of word in doc where no other letter touches it, in order; at most max. */
export function sameWords(doc: string, word: string, max = MOST): { from: number; to: number }[] {
  const out: { from: number; to: number }[] = [];
  if (!word) return out;
  for (let i = doc.indexOf(word); i >= 0 && out.length < max; i = doc.indexOf(word, i + word.length)) {
    const to = i + word.length;
    if (!letterAt(doc, i - 1) && !letterAt(doc, to)) out.push({ from: i, to });
  }
  return out;
}

export interface NameMarks {
  /** letters: only the letters are the same */
  by: "server" | "letters";
  items: { from: number; to: number; kind: Highlight["kind"] }[];
  /** there are more */
  more: boolean;
}

/** The server's answer as marks of this text, or null when it cannot be used: not ready, for another text, nothing there. */
export function serverNames(a: HighlightAnswer | null, hash: string, offset: (line: number, col: number) => number): NameMarks | null {
  if (!a || a.state !== "final" || a.hash !== hash || !a.items.length) return null;
  const items = a.items.slice(0, MOST).map((h) => ({
    from: offset(h.start.line, h.start.col), to: offset(h.end.line, h.end.col), kind: h.kind,
  })).filter((h) => h.to > h.from);
  return items.length ? { by: "server", items, more: a.truncated || a.items.length > MOST } : null;
}

/** By letters; null for a word that is no name, or one that is nowhere else. */
export function letterNames(doc: string, word: string): NameMarks | null {
  if (word.length < SHORTEST || /^\d/.test(word) || SELF.has(word)) return null;
  const found = sameWords(doc, word, MOST + 1);
  if (found.length < 2) return null;
  return { by: "letters", items: found.slice(0, MOST).map((r) => ({ ...r, kind: "text" as const })), more: found.length > MOST };
}

/** What the status bar says. */
export function namesText(m: NameMarks | null): string {
  if (!m) return "";
  const n = `${m.items.length.toLocaleString()}곳${m.more ? "이 넘음" : ""}`;
  if (m.by === "letters") return `같은 글자 ${n} (이름만 같을 수 있음)`;
  const writes = m.items.filter((i) => i.kind === "write").length;
  return `같은 이름 ${n}${writes ? ` (쓰기 ${writes.toLocaleString()})` : ""}`;
}

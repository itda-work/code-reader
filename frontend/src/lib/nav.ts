// Plain helpers for the navigation screens (no DOM, unit-tested).
import type { Answer, LangStatus, Location, SymbolItem } from "./bridge/types";

export type Lang = "rust" | "python" | "";

export interface MenuItem {
  label: string;
  keys: string;
  action: () => void;
  disabled?: boolean;
}

/** A place in the shown file: 1-based line, UTF-16 column from 0. */
export interface Spot {
  line: number;
  col: number;
}

export function langOf(path: string): Lang {
  const p = path.toLowerCase();
  if (p.endsWith(".rs")) return "rust";
  if (p.endsWith(".py") || p.endsWith(".pyi")) return "python";
  return "";
}

export interface FileGroup {
  path: string; // relative path, or the outside place
  outside: boolean;
  items: Location[];
}

/** Group locations by file, inside the folder first, keeping the server's order otherwise. */
export function groupByFile(items: Location[]): FileGroup[] {
  const groups = new Map<string, FileGroup>();
  for (const it of items) {
    const key = it.path ?? it.outside ?? "";
    let g = groups.get(key);
    if (!g) {
      g = { path: key, outside: !it.path, items: [] };
      groups.set(key, g);
    }
    g.items.push(it);
  }
  return [...groups.values()].sort((a, b) => Number(a.outside) - Number(b.outside));
}

/** Locations in display order (the order the list shows them in). */
export function flatOrder(groups: FileGroup[]): Location[] {
  return groups.flatMap((g) => g.items);
}

export interface FlatSymbol {
  sym: SymbolItem;
  depth: number;
}

export function flattenOutline(syms: SymbolItem[], depth = 0, out: FlatSymbol[] = []): FlatSymbol[] {
  for (const s of syms) {
    out.push({ sym: s, depth });
    if (s.children?.length) flattenOutline(s.children, depth + 1, out);
  }
  return out;
}

function contains(s: SymbolItem, line: number): boolean {
  const { start, end } = s.location;
  // the location starts at the name; a symbol spanning one line still counts
  return line >= start.line && line <= Math.max(end.line, start.line);
}

/** The deepest symbol whose span holds line, as an index into flattenOutline's result. */
export function currentSymbol(flat: FlatSymbol[], line: number): number {
  let best = -1;
  for (let i = 0; i < flat.length; i++) {
    if (contains(flat[i].sym, line) && (best < 0 || flat[i].depth >= flat[best].depth)) best = i;
  }
  return best;
}

/** True when loc is the place at path:line:col (the position is inside its range). */
export function isAt(loc: Location, path: string, line: number, col: number): boolean {
  if (loc.path !== path) return false;
  const afterStart = line > loc.start.line || (line === loc.start.line && col >= loc.start.col);
  const beforeEnd = line < loc.end.line || (line === loc.end.line && col <= loc.end.col);
  return afterStart && beforeEnd;
}

const stateWords: Record<string, string> = {
  untrusted: "신뢰 안 함",
  missing: "없음",
  starting: "시작 중",
  indexing: "색인 중",
  ready: "준비됨",
  unknown: "준비 신호 없음",
  restarting: "다시 띄우는 중",
  failed: "실패",
  stopped: "꺼짐",
};

export function stateWord(st: LangStatus | undefined): string {
  return st ? (stateWords[st.state] ?? st.state) : "";
}

/** One line saying what the list is and how far it can be trusted. */
export function answerNote(a: Answer | null, what: string): string {
  if (!a) return "";
  switch (a.state) {
    case "counting":
      return "세는 중… 언어 서버가 색인을 마치면 다시 묻습니다.";
    case "provisional":
      return `${what} ${a.items.length}곳 (확정 아님: 이 언어 서버는 색인이 끝났는지 알리지 않습니다)`;
    case "unavailable":
      return a.reason ?? "답이 없습니다.";
    default:
      return `${what} ${a.items.length}곳`;
  }
}

export const limitNote = "언어 서버가 찾은 것만. 매크로와 동적 호출은 빠질 수 있다.";

/** The identifier around (line 1-based, col in UTF-16 units) in text, or "". */
export function wordAtText(text: string, line: number, col: number): string {
  let start = 0;
  for (let i = 1; i < line; i++) {
    const nl = text.indexOf("\n", start);
    if (nl < 0) return "";
    start = nl + 1;
  }
  let end = text.indexOf("\n", start);
  if (end < 0) end = text.length;
  const s = text.slice(start, end).replace(/\r$/, "");
  const isWord = (c: string | undefined) => !!c && /[\p{L}\p{N}_]/u.test(c);
  let a = Math.min(col, s.length), b = a;
  while (a > 0 && isWord(s[a - 1])) a--;
  while (b < s.length && isWord(s[b])) b++;
  return s.slice(a, b);
}

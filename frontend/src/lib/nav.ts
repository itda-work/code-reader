// Plain helpers for the navigation screens (no DOM, unit-tested).
import type { Answer, LangStatus, Location, OutsideSource, SymbolItem } from "./bridge/types";
import { MODULE_LIMIT } from "./modgraph";

/** A language with a language server (internal/lsp: Lang); "" for the others. */
export type Lang = "rust" | "python" | "go" | "typescript" | "svelte" | "";

export interface LangWords {
  label: string;
  /** what may be missing, under the lists of uses and implementations */
  uses: string;
  /** what may be missing, under the picture of calls */
  calls: string;
  /** the same under the picture of types; null: there is no such picture (noPicture) */
  types: string | null;
  /** the same under the picture of modules; null: there is no such picture */
  modules: string | null;
}

const CALLS = "언어 서버가 찾은 호출만. 매크로, 동적 호출, trait 객체를 거친 호출은 빠질 수 있다. 함수를 값으로 넘긴 곳도 부르는 쪽에 든다. 그림에 없다고 아무도 부르지 않는 것은 아니다.";
const USES = "언어 서버가 찾은 것만. 매크로와 동적 호출은 빠질 수 있다.";

/** The one place that knows the languages by name. */
export const LANGS: Record<Exclude<Lang, "">, LangWords> = {
  rust: {
    label: "Rust",
    uses: USES,
    calls: CALLS,
    types: "언어 서버가 찾은 타입 관계만. Rust는 구현 찾기와 정의 찾기로 이었다(상위 trait은 알려 주지 않는다).",
    modules: MODULE_LIMIT,
  },
  python: { label: "Python", uses: USES, calls: CALLS, types: "언어 서버가 찾은 타입 관계만.", modules: MODULE_LIMIT },
  go: {
    label: "Go",
    uses: "언어 서버가 찾은 것만. 다른 운영체제나 빌드 태그의 파일, go.work로 묶지 않은 다른 모듈(go.mod), reflect를 거친 사용은 빠질 수 있다.",
    calls: "언어 서버가 찾은 호출만. 인터페이스를 거친 호출도 든다. 함수를 값으로 넘겨 부른 것, 다른 빌드 태그의 파일, go.work로 묶지 않은 다른 모듈(go.mod)은 빠질 수 있다. 그림에 없다고 아무도 부르지 않는 것은 아니다.",
    types: "언어 서버가 찾은 타입 관계만. 메서드가 맞으면 이어진다. 제네릭 타입은 빠질 수 있다.",
    modules: null,
  },
  typescript: {
    label: "TypeScript·JavaScript",
    uses: "언어 서버가 찾은 것만. .svelte 안의 사용처, module.exports로 내보낸 이름의 다른 파일 사용처, 글자열로 부른 이름은 빠질 수 있다.",
    calls: "언어 서버가 찾은 호출만. .svelte 안의 호출, module.exports로 내보낸 함수의 다른 파일 호출, 함수를 값으로 넘겨 부른 것은 빠질 수 있다. 그림에 없다고 아무도 부르지 않는 것은 아니다.",
    types: null,
    modules: null,
  },
  svelte: {
    label: "Svelte",
    uses: "언어 서버가 찾은 것만. 전처리기를 쓰는 파일과 bind:this로 잡은 컴포넌트의 함수 호출은 빠질 수 있다.",
    calls: "언어 서버가 찾은 호출만. 전처리기를 쓰는 파일과 bind:this로 잡은 컴포넌트의 함수 호출은 빠질 수 있다. 그림에 없다고 아무도 부르지 않는 것은 아니다.",
    types: null,
    modules: null,
  },
};

/** What to say in place of a picture that a language does not have, "" when it has it. */
export function noPicture(lang: Lang, kind: "types" | "modules"): string {
  if (!lang) return "언어 서버가 없는 파일이라 그림이 없습니다.";
  const w = LANGS[lang];
  return w[kind] === null ? `${w.label}의 ${kind === "types" ? "타입" : "모듈"} 그림은 아직 없습니다.` : "";
}

/** The languages that have a picture of modules, for a sentence. */
export const PICTURED = Object.values(LANGS).filter((w) => w.modules !== null).map((w) => w.label).join(", ");

/** langOf for a picture of modules: "" also for a language without one. */
export function picturedLang(path: string): Lang {
  const lang = langOf(path);
  return lang && LANGS[lang].modules !== null ? lang : "";
}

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
  if (p.endsWith(".go")) return "go";
  if (/\.([cm]?[jt]s|[jt]sx)$/.test(p)) return "typescript";
  if (p.endsWith(".svelte")) return "svelte";
  return "";
}

/** The path a location is opened by: inside the folder, or a library's source outside (absolute); "" when it cannot be opened. */
export const placeOf = (l: Location): string => l.path ?? l.source?.path ?? "";
export const canOpen = (l: Location): boolean => placeOf(l) !== "";
/** Whether path is of a file outside the folder (FileData.path of readOutside). */
export const isOutside = (path: string): boolean => path.startsWith("/");

export interface FileGroup {
  path: string; // relative path, or the outside place
  outside: boolean;
  /** of a file outside that can be opened */
  source?: OutsideSource;
  items: Location[];
}

/** Group locations by file, inside the folder first, keeping the server's order otherwise. */
export function groupByFile(items: Location[]): FileGroup[] {
  const groups = new Map<string, FileGroup>();
  for (const it of items) {
    const key = it.path ?? it.outside ?? "";
    let g = groups.get(key);
    if (!g) {
      g = { path: key, outside: !it.path, source: it.source, items: [] };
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
  if (!canOpen(loc) || placeOf(loc) !== path) return false;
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

/** Why an answer that is not final can be short; its own reason when it has one. */
export const whyShort = (reason?: string): string => reason || "이 언어 서버는 색인이 끝났는지 알리지 않습니다";

/** One line saying what the list is and how far it can be trusted. */
export function answerNote(a: Answer | null, what: string): string {
  if (!a) return "";
  switch (a.state) {
    case "counting":
      return "세는 중… 언어 서버가 색인을 마치면 다시 묻습니다.";
    case "provisional":
      return `${what} ${a.items.length}곳 (확정 아님: ${whyShort(a.reason)})`;
    case "unavailable":
      return a.reason ?? "답이 없습니다.";
    default:
      return `${what} ${a.items.length}곳`;
  }
}

/** LANGS has the note of each language; this one is for a list of no known language. */
export const limitNote = USES;

/** The identifier around UTF-16 column col of one line, or "". In JavaScript a $ is part of it ($state). */
export function nameAt(line: string, col: number, lang: Lang): string {
  const sign = lang === "typescript" || lang === "svelte" ? /[\p{L}\p{N}_$]/u : /[\p{L}\p{N}_]/u;
  let a = Math.min(col, line.length), b = a;
  while (a > 0 && sign.test(line[a - 1])) a--;
  while (b < line.length && sign.test(line[b])) b++;
  return line.slice(a, b);
}

/** nameAt in line `line` (1-based) of text. */
export function wordAtText(text: string, line: number, col: number, lang: Lang): string {
  let start = 0;
  for (let i = 1; i < line; i++) {
    const nl = text.indexOf("\n", start);
    if (nl < 0) return "";
    start = nl + 1;
  }
  let end = text.indexOf("\n", start);
  if (end < 0) end = text.length;
  return nameAt(text.slice(start, end).replace(/\r$/, ""), col, lang);
}

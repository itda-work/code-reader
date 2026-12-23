// How the inbox and the change pane name what happened to a row.
import type { ChangedFile } from "./bridge/types";
import type { Entry, Shown } from "./changes.svelte";
import type { UnitChange } from "./units";

const states: Record<string, string> = { again: "다시 바뀜", reverted: "읽은 뒤 되돌아감", gone: "읽은 뒤 사라짐", left: "더는 다르지 않음" };
const classes: Record<string, string> = { added: "추가", removed: "지움", comment: "주석만", whitespace: "공백만" };
const kinds: Record<ChangedFile["kind"], string> = {
  added: "새 파일", removed: "지운 파일", renamed: "이름 바뀜", mode: "권한만", type: "종류 바뀜", lineEndings: "줄 끝만", unknown: "알 수 없음", changed: "", same: "",
};

/** What differs in no declaration (FileUnits.edges): "BOM 더함", "줄 끝 CRLF". */
export function edgeWords(edges: string): string[] {
  const words: Record<string, string> = { "bom+": "BOM 더함", "bom-": "BOM 없앰", crlf: "줄 끝 CRLF", lf: "줄 끝 LF", mixed: "줄 끝 섞임" };
  return edges.split(",").map((w) => words[w]);
}

const TAIL = 12, LONG_TAIL = 24;
/**
 * A name in two: without room the first part gives way, and its end stays in
 * sight. beside: the names next to it. Where one ends alike, the end that stays
 * reaches back to where they part, if that is not too far.
 */
export function nameEnds(name: string, beside: string[] = []): [string, string] {
  let tail = TAIL;
  for (const other of beside) {
    let n = 0;
    while (n < LONG_TAIL && n < name.length && name.at(-1 - n) === other.at(-1 - n)) n++;
    if (other !== name && n + 4 <= LONG_TAIL) tail = Math.max(tail, n + 4);
  }
  if (name.length <= tail) return ["", name];
  let at = name.length - tail;
  while (at > 0 && /[\p{M}\u1160-\u11ff\u200d\udc00-\udfff]/u.test(name[at])) at--; // not between a letter and what is put on it
  return [name.slice(0, at), name.slice(at)];
}

/** Of the change pane, which has room to say it: "바뀜" too. */
export const classWord = (c: UnitChange | null) => (c ? classes[c.cls] ?? (c.cls === "changed" ? "바뀜" : "") : "");

/** "3.2 MB" */
export function sizeWords(n: number): string {
  return n < 1024 ? `${n} B` : n < 1 << 20 ? `${(n / 1024).toFixed(1)} KB` : `${(n / (1 << 20)).toFixed(1)} MB`;
}

export const shortHash = (h: string) => h.slice(0, 7);

/** What changed: "추가", "주석만 · 옮김 · 짐작". */
export function changeWords(e: Entry, s: Shown): string {
  const c = s.row.change;
  const edges = !s.row.key && s.state !== "left" && s.state !== "reverted" ? e.units?.edges : "";
  const out = edges ? edgeWords(edges) : c && e.units?.parsed ? [classes[c.cls] ?? ""] : s.state === "left" || s.state === "reverted" ? [] : [kinds[e.file.kind]];
  if (c?.moved && !c.renamedFrom) out.push("옮김");
  if (c?.renamedFrom) out.push("이름 바뀜");
  if (e.large && s.state !== "left") out.push("나누지 않음");
  if (s.row.unsure) out.push("짐작");
  return out.filter(Boolean).join(" · ");
}

/** The words at the end of a row: its state when that says more than its mark, then what changed. */
export function stateWords(e: Entry, s: Shown): string {
  return [states[s.state], s.state === "left" ? "" : changeWords(e, s)].filter(Boolean).join(" · ");
}

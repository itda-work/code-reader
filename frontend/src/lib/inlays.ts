// What the line-end hints ask and remember. No CodeMirror here, so the rules
// can be tested alone (inlays.test.ts); lib/cm/overlays.ts draws the result.
import type { CountAnswer, Hint, HintAnswer, Location, Mark, MarkAnswer, Position, SymbolItem } from "./bridge/types";

/** Outline kinds that get a use count: functions, methods and types (a Rust
 * trait is "interface"). Fields, variables and constants do not. Same list
 * as countedKinds in internal/lsp/overlay_real_test.go. */
export const COUNTED_KINDS = new Set(["function", "method", "struct", "enum", "interface", "class"]);

/** The counted declarations whose name is on lines from..to (1-based), at the name. */
export function declsIn(symbols: SymbolItem[], from: number, to: number): Position[] {
  const out: Position[] = [];
  const walk = (list: SymbolItem[]) => {
    for (const s of list) {
      const p = s.location.start;
      if (COUNTED_KINDS.has(s.kind) && p.line >= from && p.line <= to) out.push({ line: p.line, col: p.col });
      if (s.children) walk(s.children);
    }
  };
  walk(symbols);
  return out;
}

/** The symbols that hold line (outermost first): the path shown after the file path. */
export function symbolPath(symbols: SymbolItem[], line: number): SymbolItem[] {
  const out: SymbolItem[] = [];
  let list = symbols;
  for (;;) {
    const s = list.find((x) => x.location.start.line <= line && line <= x.location.end.line);
    if (!s) return out;
    out.push(s);
    list = s.children ?? [];
  }
}

export interface Shown {
  /** count by "line:col" of the declaration's name (only final counts > 0) */
  counts: Map<string, number>;
  hints: Hint[];
  marks: Mark[];
}

export interface Asker {
  useCounts(path: string, at: Position[]): Promise<CountAnswer>;
  inlayTypes(path: string, from: number, to: number): Promise<HintAnswer>;
  semantic(path: string): Promise<MarkAnswer>;
}

/** Lines are asked about in blocks this tall, so a scroll asks each block once. */
export const BLOCK = 50;

const key = (p: Position) => `${p.line}:${p.col}`;

/**
 * Asks for counts, inferred types and marks of the shown file, only for what
 * is on screen, and remembers the answers. forget() (disk changed, server
 * state changed) drops them; an answer to a question asked before forget() or
 * for another file is not used (generation number).
 */
export class OverlayController {
  private path = "";
  private gen = 0;
  private counts = new Map<string, number>(); // final counts, 0 included
  private hintBlocks = new Map<number, Hint[]>(); // final hints by block
  private marks: Mark[] | null = null;
  private pending = new Set<string>();
  /** questions sent, for the size test */
  asked = { counts: 0, countPlaces: 0, hints: 0, marks: 0 };

  constructor(private asker: Asker, private onchange: (s: Shown) => void) {}

  /** A new file is shown (or none). */
  setFile(path: string) {
    if (path === this.path) return;
    this.path = path;
    this.forget();
  }

  /**
   * Drop everything remembered; answers on their way are not used. With
   * keepShown the screen keeps what it shows until the next visible() has its
   * answers (then everything is replaced at once, so hints do not blink); a
   * count that is no longer final then disappears.
   */
  forget(keepShown = false) {
    this.gen++;
    this.counts.clear();
    this.hintBlocks.clear();
    this.marks = null;
    this.pending.clear();
    if (keepShown) this.dirty = true;
    else this.emit();
  }
  private dirty = false;

  shown(): Shown {
    const counts = new Map<string, number>();
    for (const [k, n] of this.counts) if (n > 0) counts.set(k, n);
    const hints = [...this.hintBlocks.values()].flat();
    return { counts, hints, marks: this.marks ?? [] };
  }

  private emit() {
    this.dirty = false;
    this.onchange(this.shown());
  }

  /**
   * Lines from..to are on screen. decls are the counted declarations there;
   * which kinds of question are asked follows the switches.
   */
  async visible(from: number, to: number, decls: Position[], want: { counts: boolean; types: boolean; marks: boolean }) {
    const path = this.path;
    const gen = this.gen;
    if (!path) return;
    const jobs: Promise<unknown>[] = [];
    if (want.counts) {
      const ask = decls.filter((p) => !this.counts.has(key(p)) && !this.pending.has("c" + key(p)));
      if (ask.length) {
        ask.forEach((p) => this.pending.add("c" + key(p)));
        this.asked.counts++;
        this.asked.countPlaces += ask.length;
        jobs.push(
          this.asker.useCounts(path, ask).then((a) => {
            if (gen !== this.gen) return;
            ask.forEach((p) => this.pending.delete("c" + key(p)));
            for (const c of a.counts) if (c.state === "final") this.counts.set(key(c), c.count);
          }, () => ask.forEach((p) => this.pending.delete("c" + key(p)))),
        );
      }
    }
    if (want.types) {
      for (let b = Math.floor((from - 1) / BLOCK); b <= Math.floor((to - 1) / BLOCK); b++) {
        if (this.hintBlocks.has(b) || this.pending.has("h" + b)) continue;
        this.pending.add("h" + b);
        this.asked.hints++;
        jobs.push(
          this.asker.inlayTypes(path, b * BLOCK + 1, (b + 1) * BLOCK).then((a) => {
            if (gen !== this.gen) return;
            this.pending.delete("h" + b);
            if (a.state === "final") this.hintBlocks.set(b, a.hints);
          }, () => this.pending.delete("h" + b)),
        );
      }
    }
    if (want.marks && this.marks === null && !this.pending.has("m")) {
      this.pending.add("m");
      this.asked.marks++;
      jobs.push(
        this.asker.semantic(path).then((a) => {
          if (gen !== this.gen) return;
          this.pending.delete("m");
          if (a.state === "final") this.marks = a.marks;
        }, () => this.pending.delete("m")),
      );
    }
    if (!jobs.length) {
      if (this.dirty) this.emit();
      return;
    }
    await Promise.all(jobs);
    if (gen === this.gen) this.emit();
  }
}

/** The text of 1-based line n of content ("" past the end). */
export function lineOf(content: string, n: number): string {
  let start = 0;
  for (let i = 1; i < n; i++) {
    const j = content.indexOf("\n", start);
    if (j < 0) return "";
    start = j + 1;
  }
  let end = content.indexOf("\n", start);
  if (end < 0) end = content.length;
  let s = content.slice(start, end);
  if (s.endsWith("\r")) s = s.slice(0, -1);
  return s;
}

/** FNV-1a, 32 bits, over the UTF-8 bytes of s (fnv32a in internal/search). */
export function fnv32a(s: string): number {
  let h = 2166136261;
  for (const b of new TextEncoder().encode(s)) {
    h ^= b;
    h = Math.imul(h, 16777619) >>> 0;
  }
  return h >>> 0;
}

/** Whether a search result's line still reads the same in content (the file
 * now): the whole line is compared through its hash, also the parts a long
 * line's preview leaves out. */
export function stillThere(m: Location, content: string): boolean {
  const now = lineOf(content, m.start.line);
  if (m.lineHash !== undefined) return fnv32a(now) === m.lineHash;
  return now === (m.preview ?? "");
}

/** The preview cut at the found range: [before, found, after], or null when
 * the range is not on the preview's line or not inside it. */
export function previewParts(m: Location): [string, string, string] | null {
  const p = m.preview;
  if (!p || m.start.line !== m.end.line) return null;
  const lead = (m.previewCol ?? 0) > 0 && p.startsWith("…") ? 1 : 0;
  const a = m.start.col - (m.previewCol ?? 0) + lead;
  const b = m.end.col - (m.previewCol ?? 0) + lead;
  if (a < lead || a >= p.length) return null;
  const e = Math.min(b, p.endsWith("…") ? p.length - 1 : p.length);
  return e > a ? [p.slice(0, a), p.slice(a, e), p.slice(e)] : null;
}

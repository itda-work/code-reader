// Places: what is typed after a ":" in quick open, and where each file was
// being read (tabs, ⌘E and the next start share it).
import type { PlaceFile, Places, PlaceTab } from "./bridge/types";
import { isOutside } from "./nav";

export interface TypedPlace {
  /** the words before the first ":", "" for the file on screen */
  path: string;
  /** from 1; null while there is no number yet */
  line: number | null;
  /** from 1; null when not given */
  col: number | null;
}

const MAX = 1e9;
const num = (s: string | undefined) => (s ? Math.min(MAX, Math.max(1, Number(s))) : null);

/** ":120", ":120:5", "core.go:120:5" (also with the ":" that compilers put after it); null: no place in it. */
export function parsePlace(q: string): TypedPlace | null {
  const m = /^([^:]*):(\d*)(?::(\d*):?)?$/.exec(q.trim());
  return m && { path: m[1].trim(), line: num(m[2]), col: num(m[3]) };
}

/** As in internal/places. */
export const MAX_FILES = 50;

/** The files seen, the last first, each with the place where it was read. */
export class Recent {
  files: PlaceFile[] = [];

  get(path: string): PlaceFile | undefined {
    return this.files.find((f) => f.path === path);
  }

  /** The file is on screen, at this place. */
  put(f: PlaceFile) {
    this.files = [f, ...this.files.filter((x) => x.path !== f.path)].slice(0, MAX_FILES);
  }

  /** The place of a file that may not be on screen any more: its turn stays. */
  update(f: PlaceFile) {
    this.files = this.files.map((x) => (x.path === f.path ? f : x));
  }

  /** A file in the side pane: known from now on, but after the two last seen in the main pane (⌘E ⏎ goes between them). */
  aside(path: string) {
    if (!this.get(path)) this.files = [...this.files.slice(0, 2), startOf(path), ...this.files.slice(2)].slice(0, MAX_FILES);
  }

  /** The file is on screen and has no place of its own (a picture, a file that is gone). */
  visit(path: string) {
    this.put(this.get(path) ?? startOf(path));
  }

  /** Take up what was kept, after what was seen since. */
  restore(files: PlaceFile[]) {
    const now = new Set(this.files.map((f) => f.path));
    this.files = [...this.files, ...files.filter((f) => !now.has(f.path))].slice(0, MAX_FILES);
  }

  forget(gone: (path: string) => boolean) {
    this.files = this.files.filter((f) => !gone(f.path));
  }
}

export const startOf = (path: string, line = 1): PlaceFile => ({ path, line, anchor: [line, 0], head: [line, 0], folds: [], hash: "" });

/** What is kept of the screen. A file outside the folder is not: the next start could not open it. */
export function placesOf(tabs: PlaceTab[], active: string, side: string, recent: Recent): Places {
  const files = recent.files.filter((f) => !isOutside(f.path));
  const mine = tabs.filter((t) => !isOutside(t.path)).map((t) => ({ path: t.path, keep: t.keep }));
  // a library's file in front: the last one of the folder comes back in its place
  const front = isOutside(active) ? files.find((f) => mine.some((t) => t.path === f.path))?.path ?? "" : active;
  return { version: 1, tabs: mine, active: front, side: isOutside(side) ? "" : side, files };
}

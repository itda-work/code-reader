// The tabs over the main pane. A tab is only a name: the editor is one, and
// where each file was being read is kept by file, not by tab (lib/place.ts).
//
// One tab at most is passing: the next file that is opened in passing takes its
// place. So following ten definitions leaves two tabs, not ten.
import type { PlaceTab } from "./bridge/types";

/** How a file came to be opened: a press in the tree, by its name (⌘P, ⌘E), or by going to a place in it. */
export type Via = "browse" | "name" | "jump";

export interface Tab {
  path: string;
  /** false: the passing one */
  keep: boolean;
  via: Via;
}

export const MAX_TABS = 12;

export class Tabs {
  list = $state<Tab[]>([]);
  active = $state("");
  /** paths, the last seen first */
  private seen: string[] = [];

  has(path: string): boolean {
    return this.list.some((t) => t.path === path);
  }

  /** Go to the tab of path, making one if there is none. */
  open(path: string, via: Via) {
    const keep = via === "name";
    const t = this.list.find((x) => x.path === path);
    if (t) {
      if (keep) t.keep = true;
      if (via !== "jump") t.via = via;
    } else {
      const now: Tab = { path, keep, via };
      const passing = this.list.findIndex((x) => !x.keep);
      if (!keep && passing >= 0) this.list[passing] = now;
      else this.list.splice(this.list.findIndex((x) => x.path === this.active) + 1 || this.list.length, 0, now);
    }
    this.active = path;
    this.seen = [path, ...this.seen.filter((p) => p !== path && this.has(p))];
    while (this.list.length > MAX_TABS) {
      const last = this.list.reduce((a, b) => (this.rank(b.path) > this.rank(a.path) ? b : a));
      this.drop(last.path);
    }
  }

  /** How long ago a tab was seen; one never seen (taken up from the last time) is the longest. */
  private rank(path: string): number {
    const i = this.seen.indexOf(path);
    return i < 0 ? Infinity : i;
  }

  private drop(path: string) {
    this.list = this.list.filter((t) => t.path !== path);
    this.seen = this.seen.filter((p) => p !== path);
  }

  /** The passing tab stays from now on. */
  keep(path: string) {
    const t = this.list.find((x) => x.path === path);
    if (t) t.keep = true;
  }

  /** Before going elsewhere: a file picked in the tree is where the reading began, so going from it to a place leaves its tab. */
  leave(by: Via) {
    const t = this.list.find((x) => x.path === this.active);
    if (by === "jump" && t?.via === "browse") t.keep = true;
  }

  /** Gives the tab to look at now: the one in front, or the last seen before it. "" when none is left. */
  close(path: string): string {
    this.drop(path);
    if (this.active === path) this.active = this.seen[0] ?? this.list[0]?.path ?? "";
    return this.active;
  }

  /** The tab beside `from`, around the ends; "" when there is no other. */
  beside(by: 1 | -1, from = this.active): string {
    const n = this.list.length;
    const i = this.list.findIndex((t) => t.path === from);
    if (n < 2) return i < 0 ? this.list[0]?.path ?? "" : "";
    return this.list[i < 0 ? 0 : (i + by + n) % n].path;
  }

  /** Take up the tabs of the last time, those last seen first in `seen`. Tabs opened since stay after them. */
  restore(tabs: PlaceTab[], seen: string[]) {
    const now = this.list, active = this.active;
    const had = new Set(tabs.map((t) => t.path));
    let passing = now.some((t) => !t.keep && !had.has(t.path)); // one at most
    this.list = tabs.map((t): Tab => {
      const keep = t.keep || passing;
      passing ||= !keep;
      return { path: t.path, keep, via: "jump" };
    });
    this.seen = [...this.seen, ...seen.filter((p) => had.has(p) && !this.seen.includes(p))];
    for (const t of now) if (!had.has(t.path)) this.list.push(t);
    this.active = active;
  }

  clear() {
    this.list = [];
    this.active = "";
    this.seen = [];
  }
}

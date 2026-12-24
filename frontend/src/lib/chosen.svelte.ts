// The row chosen in a list that can come anew while one is choosing: it is
// known by what is on it, not by its number, or ⏎ would open another one.
import { tick, untrack } from "svelte";

/** Rows that say the same are told apart by which of them they are: the keys would go around between two of a kind. */
export function apart(keys: string[]): string[] {
  const seen = new Map<string, number>();
  return keys.map((k) => {
    const n = seen.get(k) ?? 0;
    seen.set(k, n + 1);
    return n ? `${k}\n#${n}` : k;
  });
}

/** Made while a component is set up. */
export class Chosen {
  /** held: somebody chose what is on it. Until then it is a row by its number, whatever comes to be there. */
  private at = $state.raw({ row: 0, key: "", held: false });
  private readonly keys: string[] = $derived.by(() => apart(this.said()));

  /** said: what each row is known by. list: the element whose .sel is kept in sight. */
  constructor(private readonly said: () => string[], private readonly list: () => HTMLElement | undefined, row = 0) {
    this.at = { row, key: "", held: row > 0 };
    $effect(() => {
      const row = this.row, key = this.keys[row] ?? "";
      untrack(() => {
        const { row: before, key: known, held } = this.at;
        if (row === before && (!held || key === known)) return;
        this.at = { row, key: held ? key : "", held };
        if (row !== before) this.show();
      });
    });
  }

  /** Where it is now; when it is gone, the row it was on, or the last. */
  readonly row = $derived.by(() => {
    const i = this.at.key ? this.keys.indexOf(this.at.key) : -1;
    return i >= 0 ? i : Math.max(0, Math.min(this.at.row, this.keys.length - 1));
  });

  choose(row: number) {
    this.at = { row, key: this.keys[row] ?? "", held: true };
  }

  /** Another list: its first row, whatever will be on it. */
  first() {
    this.at = { row: 0, key: "", held: false };
  }

  /** d rows on, around the end. */
  move(d: number) {
    const n = this.keys.length;
    if (!n) return;
    this.choose((this.row + d + n) % n);
    this.show();
  }

  async show(block: ScrollLogicalPosition = "nearest") {
    await tick();
    this.list()?.querySelector(".sel")?.scrollIntoView({ block });
  }
}

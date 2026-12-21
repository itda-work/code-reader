// Code links in typeset Rust doc comments ([`Foo`], [Foo], [text](a::B)).
// Where each goes is asked of the language server at the link's place in the
// comment, when the link is drawn. Only an answer inside the folder (a path
// repo.Locate confirmed; the core leaves `path` empty otherwise) makes the
// link clickable; before trust, before the server is ready, or with an answer
// outside, the link stays plain code-font text.
import type { EditorView } from "@codemirror/view";
import type { Location } from "./bridge/types";
import type { LinkResolver } from "./cm/docTypeset";

/** null: no place inside the folder; "later": ask again when the server can answer. */
export type LinkAnswer = Location | null | "later";
export type LinkAsk = (path: string, line: number, col: number) => Promise<LinkAnswer>;

export class DocLinks implements LinkResolver {
  view: EditorView | null = null;
  path = "";
  private cache = new Map<string, Location | null>();
  private pending = new Set<string>();
  private gen = 0;
  /** questions sent (tests) */
  asked = 0;

  constructor(public ask: LinkAsk | null = null) {}

  private key(el: HTMLElement) {
    return `${el.dataset.line}:${el.dataset.col}`;
  }

  apply(root: HTMLElement) {
    for (const el of root.querySelectorAll<HTMLElement>(".cm-doc-codelink[data-line]")) this.one(el);
  }

  private one(el: HTMLElement) {
    const k = this.key(el);
    if (this.cache.has(k)) return this.mark(el, this.cache.get(k)!);
    this.mark(el, null);
    if (!this.ask || !this.path || this.pending.has(k)) return;
    this.pending.add(k);
    const my = this.gen, path = this.path;
    this.asked++;
    this.ask(path, Number(el.dataset.line), Number(el.dataset.col)).then(
      (a) => {
        if (my !== this.gen) return;
        this.pending.delete(k);
        if (a === "later") return;
        this.cache.set(k, a);
        for (const e of this.drawn()) if (this.key(e) === k) this.mark(e, a);
      },
      () => {
        if (my === this.gen) this.pending.delete(k);
      },
    );
  }

  private drawn(): HTMLElement[] {
    return this.view ? [...this.view.dom.querySelectorAll<HTMLElement>(".cm-doc-codelink[data-line]")] : [];
  }

  private mark(el: HTMLElement, loc: Location | null) {
    const live = !!loc?.path;
    el.classList.toggle("cm-doc-live", live);
    if (live) {
      el.dataset.to = JSON.stringify(loc);
      el.title = `${el.dataset.dest} → ${loc!.path}:${loc!.start.line} (누르면 정의로)`;
    } else {
      delete el.dataset.to;
      el.title = el.dataset.dest ?? "";
    }
  }

  /** Forget every answer (new text, server state, trust) and ask again for what is drawn. */
  reset(path = this.path, redraw = true) {
    this.gen++;
    this.path = path;
    this.cache.clear();
    this.pending.clear();
    if (redraw) for (const e of this.drawn()) this.one(e);
  }

  /** Where a clicked live link goes. */
  static target(el: HTMLElement): Location | null {
    const live = el.closest<HTMLElement>(".cm-doc-live");
    if (!live?.dataset.to) return null;
    try {
      return JSON.parse(live.dataset.to) as Location;
    } catch {
      return null;
    }
  }
}

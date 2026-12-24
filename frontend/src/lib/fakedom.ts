import { vi } from "vitest";

// For tests only: just enough of a document for the drawing code. What it makes
// can be read back. The real one is in tools/e2e.
export class Node_ {
  parentNode: El | null = null;
  constructor(readonly nodeType: number) {}
  remove() {
    if (this.parentNode) this.parentNode.childNodes.splice(this.parentNode.childNodes.indexOf(this), 1);
    this.parentNode = null;
  }
}
export class Txt extends Node_ {
  constructor(public textContent: string) {
    super(3);
  }
}
export class El extends Node_ {
  childNodes: Node_[] = [];
  className = "";
  title = "";
  dataset: Record<string, string> = {};
  attrs: Record<string, string> = {};
  onclick: (() => void) | null = null;
  constructor(readonly tag: string) {
    super(tag === "#fragment" ? 11 : 1);
  }
  get firstChild() {
    return this.childNodes[0] ?? null;
  }
  get lastChild() {
    return this.childNodes.at(-1) ?? null;
  }
  get textContent(): string {
    return this.childNodes.map((c) => (c as Txt | El).textContent).join("");
  }
  set textContent(s: string) {
    this.replaceChildren(new Txt(s));
  }
  append(...nodes: Node_[]) {
    for (const n of nodes) {
      if (n instanceof El && n.tag === "#fragment") {
        this.append(...n.childNodes.slice());
        continue;
      }
      n.remove();
      n.parentNode = this;
      this.childNodes.push(n);
    }
  }
  replaceChildren(...nodes: Node_[]) {
    for (const c of this.childNodes) c.parentNode = null;
    this.childNodes = [];
    this.append(...nodes);
  }
  setAttribute(k: string, v: string) {
    this.attrs[k] = v;
  }
  removeAttribute(k: string) {
    delete this.attrs[k];
  }
  all(): El[] {
    return this.childNodes.flatMap((c) => (c instanceof El ? [c, ...c.all()] : []));
  }
}

/** The tree as text; neighbouring text nodes are one. */
export function show(n: Node_): string {
  if (n instanceof Txt) return JSON.stringify(n.textContent);
  const e = n as El;
  const kids: string[] = [];
  let run = "";
  for (const c of [...e.childNodes, null]) {
    if (c instanceof Txt) run += c.textContent;
    else {
      if (run) kids.push(JSON.stringify(run));
      run = "";
      if (c) kids.push(show(c));
    }
  }
  return `<${e.tag}${e.className ? " ." + e.className : ""}${"start" in e ? ` start=${(e as any).start}` : ""}>[${kids.join(" ")}]`;
}

/** Puts the document in the place of the browser's; import what draws after it. */
export function fakeDocument() {
  vi.stubGlobal("document", {
    documentElement: { style: {} }, // CodeMirror looks at it when loaded
    createElement: (t: string) => new El(t),
    createTextNode: (s: string) => new Txt(s),
    createDocumentFragment: () => new El("#fragment"),
  });
}

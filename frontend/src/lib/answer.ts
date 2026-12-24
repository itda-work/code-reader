// An answer drawn while it comes. It is text from outside: like the doc
// comments (cm/docRender.ts) it becomes nodes made here, one by one. A tag
// shows as its letters, a picture as its words, and a link as its text and
// address, which nothing follows.
//
// Only the last block of a growing text can still change, so the blocks before
// it are drawn once and left alone.
import type { SyntaxNode } from "@lezer/common";
import type { InlineContext } from "@lezer/markdown";
import type { CheckedPlace, Place } from "./bridge/types";
import { findCites, type Cite } from "./cites";
import { colour, crowded, drawn, el, Md, md, parseMd, Room, write } from "./cm/docRender";
import { languageNamed } from "./cm/langs";
import { linkKind, type DocBlock } from "./doctext";
import { codeText } from "./trim";

export interface AnswerHooks {
  /** Asks the core about places. */
  check(places: Place[]): Promise<CheckedPlace[]>;
  /** The n-th place of the text was chosen, one that was found. */
  open(n: number): void;
  /** Places came, or something else is known of them. */
  changed(): void;
}

/** What is said at a place after it was gone to. */
export type Fate = "" | "gone" | "changed";
/** The words for it, which come with the class (ChatPanel.svelte). */
export const FATE_TITLE = { gone: "연 폴더에 그 자리가 없습니다", changed: "이 자리를 적은 뒤 파일이 바뀌었습니다. 줄이 밀렸을 수 있어 칠하지 않습니다" };

/**
 * A place named in a text: what it says, and the how manieth of those that say
 * the same (the first is 0). Its number among all is no name for it: a text
 * drawn anew (a link defined at its end) can have more of them before it.
 */
export interface Mention {
  key: string;
  nth: number;
}
interface Named extends Mention {
  place: Place;
  span: HTMLElement;
}

/** Code longer than this stays without colours. */
const COLOURED = 100_000;

/**
 * A place whose path has "_" in it. Markdown would take pkg/__init__.py:12
 * apart, "init" in bold, and the place would be lost.
 */
const place = /^[^\s`"'<>()[\]{}|*,;:=\\]+:\d{1,7}(?:[-–]\d{1,7})?(?!\d)/;
const answerMd = md.configure({
  defineNodes: ["Place"],
  parseInline: [{
    name: "Place",
    before: "Emphasis",
    parse(cx: InlineContext, _next: number, pos: number) {
      if (pos > cx.offset && !/[\s`"'<>()[\]{}|*~,;:=“‘「『《〈（—→·…]/.test(cx.slice(pos - 1, pos))) return -1;
      const s = place.exec(cx.slice(pos, Math.min(cx.end, pos + 420)))?.[0];
      // "_src/a.py:3_" is a place in italics; "__init__.py:3" is not in bold
      if (!s?.includes("_") || (s[0] === "_" && !/^__[^_].*__/.test(s))) return -1;
      const c = findCites(s)[0];
      return c?.from === 0 && c.to === s.length ? cx.addElement(cx.elt("Place", pos, pos + s.length)) : -1;
    },
  }],
});

const none: DocBlock = { text: "", lang: "" } as unknown as DocBlock;
const key = (p: Place) => `${p.path}\n${p.from}\n${p.to}`;

class AnswerMd extends Md {
  constructor(src: string, readonly view: AnswerView) {
    super(src, none);
  }

  put(s: string, into: HTMLElement) {
    this.cited(s, findCites(s), into);
  }

  cited(s: string, cites: Cite[], into: HTMLElement) {
    let at = 0;
    for (const c of cites) {
      if (c.from > at) write(into, s, at, c.from);
      into.append(this.view.cite(s.slice(c.from, c.to), { path: c.path, from: c.first, to: c.last }));
      at = c.to;
    }
    if (at < s.length) write(into, s, at);
  }

  blockNode(n: SyntaxNode, into: HTMLElement) {
    if (n.name === "FencedCode") {
      // a fence not closed yet has its text all the same
      const info = n.getChild("CodeInfo");
      const marks = n.getChildren("CodeMark");
      into.append(this.code(n.getChildren("CodeText").map((t) => this.text(t)).join(""), info ? this.text(info) : "", marks.length > 1));
    } else if (n.name === "CodeBlock") {
      into.append(this.code(this.text(n).split("\n").map((l) => l.replace(/^(?: {4}|\t)/, "")).join("\n"), "", true));
    } else super.blockNode(n, into);
  }

  code(text: string, info: string, closed: boolean): HTMLElement {
    const pre = el("pre", "cm-doc-pre", text);
    const name = /^[^\s,{]*/.exec(info.trim())![0];
    if (closed && name && text.length <= COLOURED && !crowded()) {
      languageNamed(name).then((lang) => lang && colour(pre, text, lang)).catch(() => {});
    }
    return pre;
  }

  inlineNode(c: SyntaxNode, into: HTMLElement) {
    if (c.name === "Place") this.put(this.text(c), into);
    else if (c.name === "InlineCode") {
      const s = codeText(this.text(c));
      const code = el("code", "cm-doc-code");
      this.cited(s, findCites(s, true), code);
      into.append(code);
    } else super.inlineNode(c, into);
  }

  link(c: SyntaxNode, into: HTMLElement) {
    const p = this.linkParts(c);
    const marks = c.getChildren("LinkMark");
    if (marks.length === 2 && !c.getChild("URL") && !this.refs.has(p.text.trim().toLowerCase())) {
      // [text] with no destination anywhere is just that in an answer
      return this.put(this.text(c), into);
    }
    const span = el("span", linkKind(p.dest) === "external" ? "cm-doc-ext" : "cm-doc-other");
    this.inline(c, span, p.textFrom, p.textTo);
    into.append(span);
    if (p.dest && p.dest !== p.text) {
      into.append(document.createTextNode(" ("));
      const url = el("span", "cm-doc-url");
      this.put(p.dest, url);
      into.append(url, document.createTextNode(")"));
    }
  }
}

/** One text of an answer. */
export class AnswerView {
  readonly dom = el("div", "cm-doc-prose answer");
  text = "";
  private done = false;
  /** up to here the text is drawn for good */
  private fixed = 0;
  /** the nodes after that */
  private loose: ChildNode[] = [];
  /** what is left of the room (docRender.ts) after what is drawn for good */
  private room = new Room();
  private timer: ReturnType<typeof setTimeout> | undefined;
  /** how long the last drawing took: a long one is not repeated as often */
  private took = 0;
  /** every place in the text, in its order; the first `kept` are drawn for good */
  private named: Named[] = [];
  private kept = 0;
  /** how often each place was named so far */
  private times = new Map<string, number>();
  private now: Mention | null = null;
  private known = new Map<string, CheckedPlace>();
  private fates = new Map<string, Fate>();
  private waiting = new Map<string, { place: Place; spans: HTMLElement[] }>();
  private asking = false;

  constructor(readonly hooks: AnswerHooks) {}

  /** More text at the end. */
  add(s: string) {
    if (this.done) return;
    this.text += s;
    this.timer ??= setTimeout(() => this.draw(), Math.min(1000, Math.max(30, this.took * 4)));
  }

  /** The whole text, which is not going to change any more. */
  finish(whole = this.text) {
    if (this.done) return;
    clearTimeout(this.timer);
    this.done = true;
    const same = whole.startsWith(this.text);
    this.text = whole;
    // a link can be defined below its use: then everything is drawn again
    if (!same || /^ {0,3}\[[^\]\n]+\]:/m.test(whole)) this.fixed = 0;
    if (this.fixed === 0) this.dom.replaceChildren(), (this.loose = []), (this.room = new Room()), (this.kept = 0);
    this.draw();
  }

  draw() {
    this.timer = undefined;
    const t0 = performance.now();
    const src = this.text.slice(this.fixed);
    const m = new AnswerMd(src, this);
    const tree = parseMd(src, answerMd);
    if (tree) m.define(tree);
    const old = this.loose;
    this.loose = [];
    this.named.length = this.kept;
    this.times.clear();
    for (const x of this.named) this.times.set(x.key, x.nth + 1);
    const box = document.createDocumentFragment() as unknown as HTMLElement;
    const blocks: SyntaxNode[] = [];
    for (let c = tree?.topNode.firstChild; c; c = c.nextSibling) blocks.push(c);
    let cut = 0;
    const room = Object.assign(new Room(), this.room);
    drawn(box, () => {
      if (!tree) {
        const raw = el("p", "cm-doc-raw", src);
        box.append(raw);
        this.loose.push(raw);
      }
      blocks.forEach((b, i) => {
        const before = box.childNodes.length;
        m.blockNode(b, box);
        const next = blocks[i + 1];
        // A block is over once the first line of the next one is whole: until
        // then "2" may still become "2. ", which goes on with a list.
        const over = !this.done && next && src.indexOf("\n", next.from) >= 0;
        if (over) {
          cut = src.lastIndexOf("\n", next.from) + 1;
          this.kept = this.named.length;
          Object.assign(this.room, room);
        } else this.loose.push(...([...box.childNodes].slice(before) as ChildNode[]));
      });
    }, room);
    if (room.over) this.loose.push(box.lastChild!); // it says so
    for (const n of old) n.remove();
    this.dom.append(box);
    this.fixed += cut;
    this.took = performance.now() - t0;
    this.hooks.changed();
    this.ask();
  }

  /** The places that can be gone to, with their numbers. Each has the hash of its file as it was when first looked up. */
  places(): (Mention & { n: number; place: CheckedPlace })[] {
    const out: (Mention & { n: number; place: CheckedPlace })[] = [];
    this.named.forEach(({ key, nth }, n) => {
      const c = this.known.get(key);
      if (c?.ok && this.fates.get(key) !== "gone") out.push({ n, key, nth, place: c });
    });
    return out;
  }

  private find = (m: Mention | null) => (m ? this.named.findIndex((x) => x.key === m.key && x.nth === m.nth) : -1);

  /** Its number now, also of one that is gone; -1: the text does not name it. */
  numberOf(m: Mention): number {
    return this.find(m);
  }

  /** The place where the reader is. */
  setNow(m: Mention | null) {
    this.named[this.find(this.now)]?.span.removeAttribute("aria-current");
    this.now = m;
    this.named[this.find(m)]?.span.setAttribute("aria-current", "true");
  }

  /** What was found when a place (its path as the core gives it) was gone to: said wherever the text names it. */
  tell(p: Place, fate: Fate) {
    for (const [k, c] of this.known) {
      if (!c.ok || c.rel !== p.path || c.from !== p.from || c.to !== p.to || (this.fates.get(k) ?? "") === fate) continue;
      this.fates.set(k, fate);
      for (const x of this.named) if (x.key === k) this.mark(x.span, c);
    }
  }

  /** The node for a place named in the text. */
  cite(text: string, place: Place): HTMLElement {
    const span = el("span", "cite", text);
    const k = key(place), nth = this.times.get(k) ?? 0;
    this.times.set(k, nth + 1);
    this.named.push({ key: k, nth, place, span });
    if (this.now?.key === k && this.now.nth === nth) span.setAttribute("aria-current", "true");
    const known = this.known.get(k);
    if (known) this.mark(span, known);
    // "a.rs:1" at the very end may be on its way to "a.rs:12"
    else if (this.done || !this.text.endsWith(text)) {
      const w = this.waiting.get(k) ?? { place, spans: [] };
      w.spans.push(span);
      this.waiting.set(k, w);
    }
    return span;
  }

  private mark(span: HTMLElement, c: CheckedPlace) {
    const fate = this.fates.get(key(c)) ?? "";
    if (!c.ok || fate === "gone") {
      // `localhost:8080`, `z-index:3`: a bare word is a place only if it is there
      const word = c.reason === "file" && !/[./]/.test(c.path);
      span.className = word ? "" : "cite unknown"; // the words "확인 안 됨" come with the class
      span.title = word ? "" : c.ok ? FATE_TITLE.gone : c.reason === "lines" ? "이 파일에 그 줄이 없습니다" : "연 폴더에 그 파일이 없습니다";
      span.onclick = null;
      span.onkeydown = null;
      span.removeAttribute("role");
      span.removeAttribute("tabindex");
      return;
    }
    span.className = fate ? "cite ok changed" : "cite ok";
    span.title = fate ? FATE_TITLE.changed : "코드에서 보기";
    span.setAttribute("role", "button");
    span.setAttribute("tabindex", "0");
    const go = () => this.hooks.open(this.named.findIndex((x) => x.span === span));
    span.onclick = go;
    span.onkeydown = (e) => {
      if (e.key !== "Enter" && e.key !== " ") return;
      e.preventDefault();
      e.stopPropagation();
      go();
    };
  }

  private async ask() {
    if (this.asking || !this.waiting.size) return;
    this.asking = true;
    const batch = [...this.waiting.values()].slice(0, 500);
    for (const w of batch) this.waiting.delete(key(w.place));
    const got = await this.hooks.check(batch.map((w) => w.place)).catch(() => [] as CheckedPlace[]);
    got.forEach((c, i) => {
      this.known.set(key(batch[i].place), c);
      for (const s of batch[i].spans) this.mark(s, c);
      // drawn anew while the core was asked
      const again = this.waiting.get(key(batch[i].place));
      if (again) {
        for (const s of again.spans) this.mark(s, c);
        this.waiting.delete(key(batch[i].place));
      }
    });
    this.asking = false;
    if (got.length) {
      this.hooks.changed();
      this.ask();
    }
  }
}

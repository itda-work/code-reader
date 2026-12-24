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
  /** A checked place was chosen. */
  open(place: CheckedPlace): void;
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
  private known = new Map<string, CheckedPlace>();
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
    if (this.fixed === 0) this.dom.replaceChildren(), (this.loose = []), (this.room = new Room());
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
          Object.assign(this.room, room);
        } else this.loose.push(...([...box.childNodes].slice(before) as ChildNode[]));
      });
    }, room);
    if (room.over) this.loose.push(box.lastChild!); // it says so
    for (const n of old) n.remove();
    this.dom.append(box);
    this.fixed += cut;
    this.took = performance.now() - t0;
    this.ask();
  }

  /** The node for a place named in the text. */
  cite(text: string, place: Place): HTMLElement {
    const span = el("span", "cite", text);
    const known = this.known.get(key(place));
    if (known) this.mark(span, known);
    // "a.rs:1" at the very end may be on its way to "a.rs:12"
    else if (this.done || !this.text.endsWith(text)) {
      const w = this.waiting.get(key(place)) ?? { place, spans: [] };
      w.spans.push(span);
      this.waiting.set(key(place), w);
    }
    return span;
  }

  private mark(span: HTMLElement, c: CheckedPlace) {
    if (!c.ok) {
      // `localhost:8080`, `z-index:3`: a bare word is a place only if it is there
      const word = c.reason === "file" && !/[./]/.test(c.path);
      span.className = word ? "" : "cite unknown"; // the words "확인 안 됨" come with the class
      span.title = word ? "" : c.reason === "lines" ? "이 파일에 그 줄이 없습니다" : "연 폴더에 그 파일이 없습니다";
      span.onclick = null;
      span.onkeydown = null;
      span.removeAttribute("role");
      span.removeAttribute("tabindex");
      return;
    }
    span.className = "cite ok";
    span.title = "코드에서 보기";
    span.setAttribute("role", "button");
    span.setAttribute("tabindex", "0");
    // looked up again: the file may have changed since
    const go = async () => {
      const [now] = await this.hooks.check([{ path: c.path, from: c.from, to: c.to }]);
      if (now?.ok) this.hooks.open(now);
      else if (now) this.mark(span, now);
    };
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
    if (got.length) this.ask();
  }
}

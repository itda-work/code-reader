// Doc comments to DOM nodes. Every node is made here with createElement and
// every piece of the repository's text goes in as a text node: nothing is
// parsed as HTML, so a tag in a comment shows as its letters, and no element
// that loads anything (img, iframe, script, a link, a style) is ever made.
// Pictures show their alt text and address; external links show their text
// and address and cannot be followed.
import { parser as mdParser, GFM } from "@lezer/markdown";
import type { SyntaxNode, Tree } from "@lezer/common";
import type { Language } from "@codemirror/language";
import { highlightCode } from "@lezer/highlight";
import { rustLanguage } from "@codemirror/lang-rust";
import { codePath, fenceIsRust, linkKind, pyInline, pyParagraphs, sourceAt, visibleRustLines, type DocBlock } from "../doctext";
import { dot, dotted, signed, unseen } from "../paint";
import { codeText, headingText } from "../trim";
import { highlight } from "./theme";

export const md = mdParser.configure(GFM);

export function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls?: string, text?: string): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) write(e, text);
  return e;
}

/**
 * How many letters that cannot be seen one drawing shows with their numbers (a
 * comment, a box, an answer). Each is two elements, about 10 KB in the web
 * view, and a small file can have a million.
 */
export const UNSEEN_MAX = 500;
/** How many a drawing may still show with their numbers, and whether there were more. */
export class Room {
  over = false;
  constructor(public left = UNSEEN_MAX) {}
}
let room: Room | null = null;

/** Draws into root as one drawing, or as a part of the one that is going on. Its end tells of what has no number. */
export function drawn<T extends HTMLElement>(root: T, draw: () => void, mine = new Room()): T {
  if (room) {
    draw();
    return root;
  }
  room = mine;
  try {
    draw();
  } finally {
    room = null;
  }
  if (mine.over) root.append(el("p", "cm-doc-more", `보이지 않는 문자가 많아 ${(UNSEEN_MAX + 1).toLocaleString()}번째부터는 번호 없이 점으로만 표시했습니다.`));
  return root;
}
/** Whether the drawing that is going on gives no more of them a number. */
export const crowded = () => !!room?.over;

/**
 * Text goes into the page here, whoever wrote it. What cannot be seen, or
 * turns the text around it, shows as a dot with its number; the character stays
 * under it (app.css), so a copy is what was written. After UNSEEN_MAX of them
 * the rest is one text with a dot for each: as it is, it could turn what is
 * drawn. from, to: the part of s that is drawn here.
 */
export function write(into: HTMLElement, s: string, from = 0, to = s.length) {
  if (!room) return void drawn(into, () => write(into, s, from, to));
  let at = from;
  for (const [i, c] of unseen(s, from, to)) {
    if (c === "\r") continue;
    if (!room.left) {
      room.over = true;
      into.append(document.createTextNode(rest(s, at, to)));
      return;
    }
    room.left--;
    if (i > at) into.append(document.createTextNode(s.slice(at, i)));
    const mark = document.createElement("span"), under = document.createElement("span");
    mark.className = "cm-doc-unseen";
    mark.dataset.dot = dot(c);
    under.append(document.createTextNode(c));
    mark.append(under);
    into.append(mark);
    at = i + c.length;
  }
  if (at < to) into.append(document.createTextNode(s.slice(at, to)));
}

/** With dots only. The end of a line in a file with "\r\n" stays what it is here, too. */
function rest(s: string, from: number, to: number): string {
  let out = "";
  for (let at = from, end; at < to; at = end + 1) {
    end = s.indexOf("\r", at);
    if (end < 0 || end >= to) return out + signed(s, at, to);
    out += signed(s, at, end) + "\r";
  }
  return out;
}

/** The same for the text of an element in a component (use:written). */
export function written(into: HTMLElement, s: string) {
  const update = (s: string) => {
    into.replaceChildren();
    write(into, s);
  };
  update(s);
  return { update };
}

const ENTITIES: Record<string, string> = { amp: "&", lt: "<", gt: ">", quot: '"', apos: "'", nbsp: " " };

/** Put code into pre with the highlighting classes of the code surface, as spans. */
export function colour(pre: HTMLElement, code: string, lang: Language) {
  const all = document.createDocumentFragment() as unknown as HTMLElement;
  let at = 0;
  highlightCode(code, lang.parser.parse(code), highlight, (text, cls) => {
    const to = cls ? el("span", cls) : all;
    write(to, code, at, (at += text.length));
    if (cls) all.append(to);
  }, () => write(all, code, at, ++at));
  pre.replaceChildren(all);
}

/** Code with Rust highlighting. */
export function rustCode(code: string): HTMLElement {
  const pre = el("pre", "cm-doc-pre");
  colour(pre, code, rustLanguage);
  return pre;
}

/**
 * How deep quotes, lists and marks in one another are drawn; what is deeper
 * shows as its letters. A line of 20,000 ">" is that many quotes, and one call
 * for each runs out of stack.
 */
export const DEPTH = 24;

/** null: too deep for the parser itself, which also calls itself for marks in marks (60,000 "*" before a word). */
export function parseMd(src: string, parser = md): Tree | null {
  try {
    return parser.parse(src);
  } catch (e) {
    if (e instanceof RangeError) return null;
    throw e;
  }
}

/** Markdown as nodes. The conversation's answers are drawn by a subclass (lib/answer.ts). */
export class Md {
  refs = new Map<string, string>();
  private depth = 0;
  constructor(readonly src: string, readonly block: DocBlock) {}

  /** Running text, already without marks. */
  put(s: string, into: HTMLElement) {
    write(into, s);
  }

  text(n: SyntaxNode | { from: number; to: number }) {
    return this.src.slice(n.from, n.to);
  }

  render(): HTMLElement {
    const tree = parseMd(this.src);
    const root = el("div", "cm-doc-prose");
    return drawn(root, () => {
      if (!tree) return root.append(el("p", "cm-doc-raw", this.src));
      this.define(tree);
      for (let c = tree.topNode.firstChild; c; c = c.nextSibling) this.blockNode(c, root);
    });
  }

  /** Runs `draw` one level deeper, or gives the letters of n when that is too deep. */
  private deeper(into: HTMLElement, letters: () => string, draw: () => void): HTMLElement {
    if (this.depth >= DEPTH) {
      write(into, letters());
      return into;
    }
    this.depth++;
    try {
      draw();
    } finally {
      this.depth--;
    }
    return into;
  }

  /** Takes in the link definitions: [x]: dest */
  define(tree: Tree) {
    tree.iterate({
      enter: (n) => {
        if (n.name !== "LinkReference") return;
        const label = n.node.getChild("LinkLabel"), url = n.node.getChild("URL");
        if (label && url) this.refs.set(this.text(label).slice(1, -1).trim().toLowerCase(), this.text(url));
        return false;
      },
    });
  }

  blockNode(n: SyntaxNode, into: HTMLElement): void {
    switch (n.name) {
      case "Paragraph":
        return void into.append(this.inline(n, el("p")));
      case "ATXHeading1": case "ATXHeading2": case "ATXHeading3": case "ATXHeading4": case "ATXHeading5": case "ATXHeading6":
      case "SetextHeading1": case "SetextHeading2":
        return void into.append(this.inline(n, el("div", "cm-doc-h")));
      case "BulletList": case "OrderedList": {
        const list = el(n.name === "BulletList" ? "ul" : "ol");
        if (n.name === "OrderedList") {
          const mark = n.firstChild?.getChild("ListMark");
          const start = mark ? parseInt(this.text(mark), 10) : 1;
          if (start > 1) (list as HTMLOListElement).start = start;
        }
        for (let c = n.firstChild; c; c = c.nextSibling) if (c.name === "ListItem") list.append(this.blocks(c, el("li")));
        return void into.append(list);
      }
      case "Blockquote":
        return void into.append(this.blocks(n, el("blockquote")));
      case "FencedCode": {
        const info = n.getChild("CodeInfo");
        const body = n.getChild("CodeText");
        const code = body ? this.text(body) : "";
        if (fenceIsRust(info ? this.text(info) : "")) into.append(rustCode(visibleRustLines(code).join("\n")));
        else into.append(el("pre", "cm-doc-pre", code));
        return;
      }
      case "CodeBlock": {
        // rustdoc reads an indented block as Rust too
        const body = n.getChild("CodeText");
        const lines = this.text(n).split("\n").map((l) => l.replace(/^ {4}/, ""));
        into.append(rustCode(visibleRustLines(body ? lines.join("\n") : "").join("\n")));
        return;
      }
      case "HorizontalRule":
        return void into.append(el("hr"));
      case "Table":
        return void into.append(this.table(n));
      case "LinkReference":
        return;
      default:
        // HTML blocks, comments and anything unknown: the letters as they are
        into.append(el("p", "cm-doc-raw", this.text(n)));
    }
  }

  blocks(n: SyntaxNode, into: HTMLElement): HTMLElement {
    return this.deeper(into, () => this.text(n), () => {
      for (let c = n.firstChild; c; c = c.nextSibling) {
        if (c.name === "ListMark" || c.name === "QuoteMark" || c.name === "Task") continue;
        this.blockNode(c, into);
      }
    });
  }

  table(n: SyntaxNode): HTMLElement {
    const t = el("table");
    for (let r = n.firstChild; r; r = r.nextSibling) {
      if (r.name !== "TableHeader" && r.name !== "TableRow") continue;
      const tr = el("tr");
      for (let c = r.firstChild; c; c = c.nextSibling) {
        if (c.name === "TableCell") tr.append(this.inline(c, el(r.name === "TableHeader" ? "th" : "td")));
      }
      t.append(tr);
    }
    return t;
  }

  /** Inline content of n from..to (children and the text between them). */
  inline(n: SyntaxNode, into: HTMLElement, from = n.from, to = n.to): HTMLElement {
    return this.deeper(into, () => this.src.slice(from, to), () => this.inlineAll(n, into, from, to));
  }

  private inlineAll(n: SyntaxNode, into: HTMLElement, from: number, to: number) {
    let at = from;
    const gap = (end: number) => {
      if (end > at) {
        let s = this.src.slice(at, end).replace(/\n[ \t]*(?:>[ \t]?)*/g, " ");
        if (/^(ATX|Setext)Heading/.test(n.name)) s = headingText(s);
        if (s) this.put(s, into);
      }
      at = Math.max(at, end);
    };
    for (let c = n.firstChild; c; c = c.nextSibling) {
      if (c.to <= from || c.from >= to) continue;
      gap(c.from);
      this.inlineNode(c, into);
      at = Math.max(at, c.to);
    }
    gap(to);
    // heading marks are children too; drop a leading space they leave
    if (/^(ATX|Setext)Heading/.test(n.name) && into.firstChild?.nodeType === 3) into.firstChild.textContent = into.firstChild.textContent!.trimStart();
  }

  inlineNode(c: SyntaxNode, into: HTMLElement): void {
    switch (c.name) {
      case "HeaderMark": case "QuoteMark": case "EmphasisMark": case "StrikethroughMark": case "CodeMark": case "LinkMark": case "TableDelimiter":
        return;
      case "Emphasis":
        return void into.append(this.inline(c, el("em")));
      case "StrongEmphasis":
        return void into.append(this.inline(c, el("strong")));
      case "Strikethrough":
        return void into.append(this.inline(c, el("s")));
      case "InlineCode":
        return void into.append(el("code", "cm-doc-code", codeText(this.text(c))));
      case "Escape":
        return write(into, this.src, c.from + 1, c.to);
      case "Entity": {
        const t = this.text(c);
        const name = t.slice(1, -1);
        const num = /^#x([0-9a-f]+)$/i.exec(name) ?? /^#(\d+)$/.exec(name);
        let s = ENTITIES[name] ?? t;
        if (num) {
          const cp = parseInt(num[1], name[1] === "x" || name[1] === "X" ? 16 : 10);
          if (cp > 0 && cp <= 0x10ffff) s = String.fromCodePoint(cp);
        }
        return write(into, s);
      }
      case "HardBreak":
        return void into.append(el("br"));
      case "Link":
        return this.link(c, into);
      case "Image": {
        const { text, dest } = this.linkParts(c);
        return void into.append(el("span", "cm-doc-img", `[그림: ${text || "설명 없음"}]${dest ? ` (${dest})` : ""}`));
      }
      default:
        // HTML tags, autolinks, URLs, comments: their letters
        write(into, this.text(c));
    }
  }

  /** The text, destination and where the destination is (for a code link) of a link or image. */
  linkParts(c: SyntaxNode): { text: string; textFrom: number; textTo: number; dest: string; destFrom: number } {
    const marks = c.getChildren("LinkMark");
    const open = marks[0], close = marks.find((m) => this.text(m) === "]");
    const textFrom = open ? open.to : c.from, textTo = close ? close.from : c.to;
    const text = this.src.slice(textFrom, textTo);
    const url = c.getChild("URL");
    const label = c.getChild("LinkLabel");
    let dest = "", destFrom = -1;
    if (url) {
      dest = this.text(url);
      destFrom = url.from;
    } else if (label) {
      dest = this.refs.get(this.text(label).slice(1, -1).trim().toLowerCase()) ?? this.text(label).slice(1, -1);
      if (!this.refs.has(this.text(label).slice(1, -1).trim().toLowerCase())) destFrom = label.from + 1;
    } else {
      // [Foo] or [`Foo`]: a definition elsewhere, or the text itself (an intra-doc link)
      const ref = this.refs.get(text.trim().toLowerCase());
      dest = ref ?? text;
      if (ref === undefined) destFrom = textFrom;
    }
    return { text, textFrom, textTo, dest, destFrom };
  }

  link(c: SyntaxNode, into: HTMLElement) {
    const p = this.linkParts(c);
    const kind = linkKind(p.dest);
    if (kind === "code" && this.block.lang === "rust") {
      const span = el("span", "cm-doc-codelink");
      this.inline(c, span, p.textFrom, p.textTo);
      if (p.destFrom >= 0) {
        // where the language server is asked: the start of the path's last segment
        const raw = this.src.slice(p.destFrom, p.destFrom + p.dest.length);
        const path = codePath(p.dest) ?? "";
        const last = path.split("::").pop() ?? "";
        const idx = last ? raw.lastIndexOf(last) : -1;
        const at = sourceAt(this.block, p.destFrom + Math.max(0, idx));
        span.dataset.line = String(at.line);
        span.dataset.col = String(at.col);
      }
      span.dataset.dest = p.dest;
      span.title = dotted(p.dest);
      into.append(span);
      return;
    }
    const span = el("span", kind === "external" ? "cm-doc-ext" : "cm-doc-other");
    this.inline(c, span, p.textFrom, p.textTo);
    into.append(span);
    if (p.dest && p.dest !== p.text) into.append(el("span", "cm-doc-url", ` (${p.dest})`));
  }
}

/** A Rust doc block (CommonMark) as DOM. */
export function renderRust(block: DocBlock): HTMLElement {
  return new Md(block.text, block).render();
}

/** A Python docstring (PEP 257 paragraphs, `code` marks) as DOM. */
export function renderPython(block: DocBlock): HTMLElement {
  const root = el("div", "cm-doc-prose");
  return drawn(root, () => {
    for (const p of pyParagraphs(block.text)) {
      const para = el("p", p.keep ? "cm-doc-keep" : undefined);
      p.lines.forEach((line, i) => {
        if (i) para.append(el("br"));
        for (const seg of pyInline(line)) {
          if (seg.code) para.append(el("code", "cm-doc-code", seg.text));
          else write(para, seg.text);
        }
      });
      root.append(para);
    }
  });
}

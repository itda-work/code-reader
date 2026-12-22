// The declarations of a file before and after a change, and what happened to
// each. Rust and Python are split with the parsers of the code surface; any
// other text is one unit. The texts are not trusted: what looks odd must end in
// a row too many, never in a change that is not shown.
import type { SyntaxNode, TreeCursor } from "@lezer/common";
import { eagerLanguage } from "./cm/langs";
import { sha256 } from "./sha256";
import { dropEnd } from "./trim";

export interface Unit {
  /** container, kind and name; units may share it (cfg variants, overloads, several impls) */
  key: string;
  kind: string;
  name: string;
  container: string[];
  /** 1-based, among the units with this key; for display */
  ordinal: number;
  /** lines, 1-based, inclusive, docs and attributes included */
  from: number;
  to: number;
  /** its own line ranges: without its children */
  own: [number, number][];
  /** the same when only blanks and line breaks differ */
  hash: string;
  /** of the text as it is */
  rawHash: string;
  /** ":2" for the second of its key where a later one takes the place of an earlier one (Python), else "" */
  turn: string;
}

export type UnitClass = "added" | "removed" | "changed" | "comment" | "whitespace" | "same";

export interface UnitChange {
  key: string;
  cls: UnitClass;
  old: Unit | null;
  new: Unit | null;
  /** in another container, or in another place among its neighbours */
  moved: boolean;
  /** the old name, or "" */
  renamedFrom: string;
  /** a guess: a text has a syntax error, or too many units share the key */
  unsure: boolean;
}

export interface FileUnits {
  /** split into declarations; else the whole file is one unit */
  parsed: boolean;
  /** a side has a syntax error */
  broken: boolean;
  /** what differs in the file and in no declaration: a byte order mark, the line ends; "" if nothing */
  edges: string;
  /** in the order of the new text; a removed unit follows its old neighbour */
  changes: UnitChange[];
}

export const KEY_JOIN = " › ";
const MAX_SHARED = 200; // units with one key; the rest are guesses
const MAX_GROUP = 300; // changes with one key; the core takes 1,000 hashes for a key, and each has two
const MAX_UNITS = 10_000; // on one side
const MAX_NAME = 300;
const MAX_PATH = 600; // the containers in a key; the core takes keys of 4 KB
/** Rust or Python longer than this is not split: both sides of 500,000 signs take 0.2 to 0.26 s in the web view. */
export const MAX_TEXT = 500_000;
export const MAX_LINE = 20_000;
const MAX_DEPTH = 50; // containers in containers; a deeper one is not split
const MIN_TOKENS = 8; // a shorter declaration is found elsewhere by chance

type Lang = "rust" | "python" | "";
type Span = [number, number];
interface TextUnit {
  unit: Unit;
  draft: Draft;
  /** what the hash is made of: the code, and the comments with their place in it */
  code: string;
  comment: string;
  /** the text as it is, and with the common indentation taken off */
  exact: string;
  raw: string;
}
interface Side {
  units: TextUnit[];
  top: Draft | null;
  broken: boolean;
}

/** The file is better read as a whole; the message says why. */
export class TooLarge extends Error {}

function check(text: string | null) {
  if (!text) return;
  if (text.length > MAX_TEXT) throw new TooLarge(`글이 ${MAX_TEXT.toLocaleString()}자를 넘어`);
  for (let i = 0, start = 0; i < text.length; i++) {
    const c = text.charCodeAt(i);
    if (c === 10 || c === 13) start = i + 1;
    else if (i - start >= MAX_LINE) throw new TooLarge(`한 줄이 ${MAX_LINE.toLocaleString()}자를 넘어`);
  }
}

/** What clean() takes away before the sides are compared. */
function edges(old: string | null, now: string | null): string {
  if (old === null || now === null) return "";
  const bom = (s: string) => s.startsWith("\uFEFF");
  const ends = (s: string) => {
    const lf = /(^|[^\r])\n/.test(s);
    return s.includes("\r\n") ? (lf ? "mixed" : "crlf") : lf ? "lf" : "";
  };
  const out: string[] = [];
  if (bom(old) !== bom(now)) out.push(bom(now) ? "bom+" : "bom-");
  if (ends(old) && ends(now) && ends(old) !== ends(now)) out.push(ends(now));
  return out.join();
}

/** Throws TooLarge. */
export function splitFile(path: string, oldText: string | null, newText: string | null): FileUnits {
  const pick = eagerLanguage(path);
  const lang: Lang = pick?.name === "Rust" ? "rust" : pick?.name === "Python" ? "python" : "";
  const edge = edges(oldText, newText);
  const alone = oldText === null || newText === null;
  const read = (split: (text: string) => Side) => {
    const old = oldText === null ? null : split(oldText);
    const now = newText === null ? null : newText === oldText ? old : split(newText);
    const none: Side = { units: [], top: null, broken: false };
    return [old ?? none, now ?? none] as const;
  };
  if (lang) {
    check(oldText);
    check(newText);
    try {
      const [old, now] = read((t) => new Splitter(t, lang, pick!.support!.language.parser.parse(clean(t).text).topNode).side(alone));
      return { parsed: true, broken: old.broken || now.broken, edges: edge, changes: compare(old, now) };
    } catch (e) {
      if (!(e instanceof RangeError)) throw e; // nested too deep for the stack
    }
  }
  const [old, now] = read((t) => new Splitter(t, "", null).side(alone));
  return { parsed: false, broken: !!lang, edges: edge, changes: compare(old, now) };
}

export function unitLabel(u: Unit): string {
  return label(u.kind, u.name);
}

function label(kind: string, name: string): string {
  return kind === "file" ? "파일 전체" : name ? `${kind} ${name}` : kind;
}

/** Container and label of a unit that is only known by its key. */
export function readKey(key: string): { container: string[]; label: string } {
  const parts = key.split(KEY_JOIN);
  const last = parts.pop()!;
  return { container: parts, label: label(last, "") };
}

// ---- one text ----

// Not \s: U+00A0, U+200B and the like must count as text, and so must a
// carriage return on its own, which Rust does not take for a line break.
const BLANK = /[ \t\n\f]+/;
const notBlank = (s: string) => /[^ \t\n\f]/.test(s);
const flat = (s: string) => s.split(BLANK).filter(Boolean).join(" ");

/** src is the text to compare; text, of the same length, is the one to parse. */
function clean(input: string): { src: string; text: string } {
  const src = input.replace(/^\uFEFF/, "").replace(/\r\n/g, "\n");
  return { src, text: src.replace(/\r/g, "\n") };
}

/** A long name or path as its beginning and a hash, so that a key that holds it is short and still its own. */
function short(s: string, most: number): string {
  // not half a surrogate pair: the core would hand it back as another sign
  return s.length <= most ? s : `${s.slice(0, most - 20).replace(/[\ud800-\udbff]$/, "")}…${sha256(s).slice(0, 16)}`;
}

/** Drop trailing blanks and the indentation all lines share; `hang`: the first line has none. */
function dedent(s: string, hang: boolean): string {
  const lines = s.split("\n");
  if (hang && lines.length === 1) return dropEnd(s, " \t");
  let min = Infinity;
  lines.forEach((l, i) => {
    if (!(hang && i === 0) && notBlank(l)) min = Math.min(min, /^[ \t]*/.exec(l)![0].length);
  });
  return lines.map((l, i) => dropEnd(hang && i === 0 ? l : l.slice(Math.min(min, l.length)), " \t")).join("\n");
}

const STRINGS = new Set(["String", "RawString", "FormatString", "Char"]);
const COMMENTS = new Set(["LineComment", "BlockComment", "Comment"]);

// The parsers end an open string or comment at the end of the text without an error.
function stringEnds(s: string): boolean {
  const m = /^[A-Za-z]*(#*)("""|'''|"|')/.exec(s);
  if (!m) return true;
  const end = m[2] + m[1];
  if (s.length < m[0].length + end.length || !s.endsWith(end)) return false;
  const body = s.slice(0, -end.length);
  return /^[A-Za-z]*r/i.test(m[0]) || (body.length - dropEnd(body, "\\").length) % 2 === 0;
}
function commentEnds(s: string): boolean {
  let depth = 0;
  for (const m of s.matchAll(/\/\*|\*\//g)) depth += m[0] === "/*" ? 1 : -1;
  return depth <= 0;
}

const RUST: Record<string, string> = {
  FunctionItem: "fn", StructItem: "struct", EnumItem: "enum", UnionItem: "union", TraitItem: "trait", ImplItem: "impl",
  ModItem: "mod", ForeignModItem: "extern", ConstItem: "const", StaticItem: "static", TypeItem: "type", AssociatedType: "type",
  MacroDefinition: "macro", MacroInvocation: "macro call",
};
const RUST_BOX = new Set(["impl", "trait", "mod", "extern"]);
const RUST_IMPORT = new Set(["UseDeclaration", "ExternCrateDeclaration", "ModItem"]);
const PYTHON: Record<string, string> = { FunctionDefinition: "def", ClassDefinition: "class", TypeDefinition: "type" };
const PYTHON_BRANCH = new Set(["IfStatement", "TryStatement", "WithStatement", "ForStatement", "WhileStatement"]);

interface Draft {
  kind: string;
  name: string;
  container: string[];
  key: string;
  parent: Draft | null;
  /** cfg attributes, or decorators and branch: only helps to pair units of one key */
  qual: string;
  /** the if/try/with heads a Python declaration stands under */
  branch: string;
  span: Span;
  ranges: Span[];
  broken: boolean;
  tokens: string[];
  comments: string[];
  /** its nodes: the place in the text, and the parent's tokens and comments before it */
  spots: { pos: number; before: number }[];
}

class Splitter {
  src: string;
  text: string;
  drafts: Draft[] = [];
  /** the unit whose node or comment starts here */
  starts = new Map<number, { name: string; draft: Draft }>();
  broken = false;
  top: Draft;
  imports: Draft;

  constructor(input: string, readonly lang: Lang, readonly root: SyntaxNode | null) {
    const { src, text } = clean(input);
    this.src = src;
    this.text = text;
    this.top = this.draft(lang ? "top level" : "file", "", null, [0, text.length]);
    this.imports = this.draft("imports", "", this.top, [0, 0]);
  }

  draft(kind: string, name: string, parent: Draft | null, span: Span, qual = "", branch = ""): Draft {
    name = short(name, MAX_NAME);
    const inside = parent && parent !== this.top ? parent : null;
    const container = inside ? [...inside.container, label(inside.kind, inside.name)] : [];
    const key = (inside ? short(inside.key, MAX_PATH) + KEY_JOIN : "") + (name ? `${kind} ${name}` : kind);
    return { kind, name, container, key, parent, qual, branch, span, ranges: [], broken: false, tokens: [], comments: [], spots: [] };
  }

  /** alone: there is no other side, so an empty file must still be one unit. */
  side(alone: boolean): Side {
    if (!this.root) this.top.ranges = [this.top.span];
    else {
      const inner = this.lang === "rust" ? this.rust(this.root, this.top) : this.python(this.root, this.top, "");
      this.cut(this.top, inner);
      this.walk(this.root.cursor(), this.top, false);
      if (this.imports.ranges.length) this.drafts.push(this.imports);
    }
    this.drafts.push(this.top);
    return { units: this.finish(alone), top: this.top, broken: this.broken };
  }

  /** The own ranges of a unit: its span without its children, which come in order. */
  cut(d: Draft, inner: Span[]) {
    let at = d.span[0];
    for (const [a, b] of inner) {
      if (a > at) d.ranges.push([at, a]);
      at = Math.max(at, b);
    }
    if (at < d.span[1]) d.ranges.push([at, d.span[1]]);
  }

  lineStart(p: number): number {
    return this.text.lastIndexOf("\n", p - 1) + 1;
  }

  /** Whether p is the first thing on its line. */
  leads(p: number): boolean {
    while (p > 0 && !notBlank(this.src[p - 1])) if (this.src[--p] === "\n") return true;
    return p === 0 || this.text[p - 1] === "\n";
  }

  /** Take kids[i] as a unit, with the comments that go with it. floor: the end of the sibling before. */
  take(kids: SyntaxNode[], i: number, floor: number, d: Draft) {
    const { text } = this;
    const k = kids[i];
    const claim = (c: SyntaxNode) => this.starts.set(c.from, { name: c.name, draft: d });
    let from = k.from, to = k.to;
    for (let j = i - 1; j >= 0 && COMMENTS.has(kids[j].name) && kids[j].from >= floor; j--) {
      const c = kids[j], s = text.slice(c.from, c.to);
      if (!this.leads(c.from)) break; // it ends another line of code
      if (this.lang === "rust" && /^(\/\/!|\/\*!)/.test(s)) break; // about the container
      const doc = this.lang === "rust" && /^(\/\/\/(?!\/)|\/\*\*(?![*/]))/.test(s);
      if (!doc && text.slice(c.to, from).split("\n").length > 2) break; // a blank line parts them
      from = c.from;
      claim(c);
    }
    for (let j = i + 1; j < kids.length && COMMENTS.has(kids[j].name); j++) {
      const c = kids[j];
      const sameLine = !text.slice(to, c.from).includes("\n") && text[to - 1] !== "\n";
      // Python's parser puts a comment that ends a body after the body
      const deeper = this.lang === "python" && this.leads(c.from) && c.from - this.lineStart(c.from) > k.from - this.lineStart(k.from);
      if (!sameLine && !deeper) break;
      to = c.to;
      claim(c);
    }
    claim(k);
    d.span = [from, to];
    if (this.drafts.length >= MAX_UNITS) throw new TooLarge(`선언이 ${MAX_UNITS.toLocaleString()}개를 넘어`);
    this.drafts.push(d);
  }

  takeImport(k: SyntaxNode): Span {
    this.starts.set(k.from, { name: k.name, draft: this.imports });
    this.imports.ranges.push([k.from, k.to]);
    return [k.from, k.to];
  }

  rust(body: SyntaxNode, parent: Draft): Span[] {
    const { text } = this;
    const spans: Span[] = [];
    const kids = children(body);
    let floor = body.from;
    kids.forEach((k, i) => {
      if (COMMENTS.has(k.name)) return;
      let n = k, cfg = "";
      if (k.name === "AttributeItem") for (const c of children(k)) {
        if (c.name === "Attribute") {
          const s = flat(text.slice(c.from, c.to));
          if (s.startsWith("#[cfg")) cfg += s;
        } else if (!COMMENTS.has(c.name)) n = c;
      }
      const kind = RUST[n.name];
      if (!kind || (kind === "mod" && !n.getChild("DeclarationList"))) {
        if (parent === this.top && RUST_IMPORT.has(n.name)) spans.push(this.takeImport(k));
        floor = k.to;
        return;
      }
      const d = this.draft(kind, this.rustName(n, kind), parent, [k.from, k.to], cfg);
      this.take(kids, i, floor, d);
      floor = d.span[1];
      spans.push(d.span);
      const list = RUST_BOX.has(kind) && d.container.length < MAX_DEPTH ? n.getChild("DeclarationList") : null;
      this.cut(d, list ? this.rust(list, d) : []);
    });
    return spans;
  }

  rustName(n: SyntaxNode, kind: string): string {
    const { text } = this;
    if (kind === "macro call") return flat(text.slice(n.from, n.to).split("!", 1)[0] + "!");
    if (kind === "extern") return flat(text.slice(n.from, n.getChild("DeclarationList")?.from ?? n.to)).replace(/^(unsafe )?extern ?/, "");
    if (kind === "impl") { // trait and type, without the generics and the where clause: a new bound is not a new impl
      return children(n)
        .filter((c) => !/^(impl|unsafe|TypeParamList|WhereClause|DeclarationList|LineComment|BlockComment)$/.test(c.name))
        .map((c) => flat(text.slice(c.from, c.to))).join(" ");
    }
    const id = n.getChild("BoundIdentifier") ?? n.getChild("TypeIdentifier") ?? n.getChild("Identifier");
    // `const _` has no such node, and its type is no name
    return id && !n.getChild("_") ? text.slice(id.from, id.to) : "_";
  }

  python(body: SyntaxNode, parent: Draft, branch: string): Span[] {
    const { text } = this;
    const spans: Span[] = [];
    const kids = children(body);
    const top = body === this.root;
    let floor = body.from;
    kids.forEach((k, i) => {
      if (COMMENTS.has(k.name)) return;
      if (PYTHON_BRANCH.has(k.name)) { // what an if or try at this level declares belongs to this level
        let head = branch, at = k.from;
        for (const c of children(k)) if (c.name === "Body") {
          head = short(head + flat(text.slice(at, c.from)) + "|", MAX_NAME); // each of many branches has all heads before it
          spans.push(...this.python(c, parent, head));
          at = c.to;
        }
        floor = k.to;
        return;
      }
      let n = k, qual = "";
      if (k.name === "DecoratedStatement") for (const c of children(k)) {
        if (c.name === "Decorator") qual += flat(text.slice(c.from, c.to)) + ";";
        else if (!COMMENTS.has(c.name)) n = c;
      }
      let kind = PYTHON[n.name], id = n.getChild("VariableName");
      if (top && n.name === "ImportStatement") spans.push(this.takeImport(k));
      else if (top && n.name === "AssignStatement" && n.firstChild?.name === "VariableName" && /^(AssignOp|TypeDef)$/.test(n.firstChild.nextSibling?.name ?? "")) {
        kind = "variable";
        id = n.firstChild;
      }
      if (!kind) {
        floor = k.to;
        return;
      }
      const d = this.draft(kind, id ? text.slice(id.from, id.to) : "_", parent, [k.from, k.to], qual + branch, branch);
      this.take(kids, i, floor, d);
      floor = d.span[1];
      spans.push(d.span);
      const list = kind === "class" && d.container.length < MAX_DEPTH ? n.getChild("Body") : null;
      this.cut(d, list ? this.python(list, d, "") : []);
    });
    return spans;
  }

  /**
   * Hand the tokens under the cursor to the units they belong to. Text tokens
   * carry their length, so no text can pass for two tokens or for the marks
   * < ; > that stand for Python's blocks.
   */
  walk(cur: TreeCursor, owner: Draft, inBody: boolean) {
    const { from, to } = cur;
    const name = cur.name;
    const start = this.starts.get(from);
    const d = start?.name === name ? start.draft : owner;
    if (d !== owner && !COMMENTS.has(name)) d.spots.push({ pos: from, before: owner.tokens.length + owner.comments.length });
    const fail = () => {
      this.broken = d.broken = true;
    };
    const token = (s: string) => d.tokens.push(s.length + ":" + s);
    const comment = () => {
      const s = dedent(this.src.slice(from, to), true);
      // a comment at the end of a line speaks of that line, on its own line of the next
      d.comments.push(`${d.tokens.length}${this.leads(from) ? "," : "."}${s.length}:${s}`);
    };
    const gap = (a: number, b: number) => {
      if (a < b) for (const p of this.src.slice(a, b).split(BLANK)) if (p && !(this.lang === "python" && p === "\\")) token(p);
    };
    if (cur.type.isError) fail();
    if (COMMENTS.has(name)) {
      if (name === "BlockComment" && !commentEnds(this.src.slice(from, to))) fail();
      return comment();
    }
    if (STRINGS.has(name)) {
      const s = this.src.slice(from, to);
      if (!stringEnds(s)) fail();
      return void token(s);
    }
    if (inBody && name === "ExpressionStatement" && isDocstring(cur.node, this.text)) {
      if (!stringEnds(this.src.slice(from, to))) fail();
      return comment();
    }
    const body = this.lang === "python" && (name === "Body" || name === "Script");
    if (body) d.tokens.push("<");
    if (!cur.firstChild()) gap(from, to);
    else {
      let at = from;
      do {
        gap(at, cur.from);
        at = Math.max(at, cur.to);
        const ends = body && !COMMENTS.has(cur.name) && cur.name !== ":" && !this.starts.has(cur.from);
        this.walk(cur, d, body);
        if (ends) d.tokens.push(";");
      } while (cur.nextSibling());
      cur.parent();
      gap(at, to);
    }
    if (body) d.tokens.push(">");
  }

  finish(alone: boolean): TextUnit[] {
    const { src } = this;
    const starts = [0];
    for (let i = this.text.indexOf("\n"); i >= 0; i = this.text.indexOf("\n", i + 1)) starts.push(i + 1);
    const lineAt = (p: number) => {
      let a = 0, b = starts.length;
      while (b - a > 1) {
        const m = (a + b) >> 1;
        if (starts[m] <= p) a = m;
        else b = m;
      }
      return a + 1;
    };
    const out: TextUnit[] = [];
    const parents = new Set(this.drafts.map((d) => d.parent));
    for (const d of this.drafts) {
      const parts = d.ranges.map(([a, b]): Span => {
        while (a < b && !notBlank(src[a])) a++;
        while (b > a && !notBlank(src[b - 1])) b--;
        return [a, b];
      }).filter(([a, b]) => a < b);
      if (!parts.length && this.lang && !(alone && this.drafts.length === 1)) continue; // nothing outside the declarations
      const own: Span[] = [];
      for (const [a, b] of parts) {
        const from = lineAt(a), to = lineAt(b - 1), last = own.at(-1);
        if (last && from <= last[1] + 1) last[1] = Math.max(last[1], to);
        else own.push([from, to]);
      }
      const all = parts.map(([a, b]) => src.slice(a, b));
      const box = parents.has(d);
      const raw = parts.map(([a, b]) => {
        const s = dedent((this.leads(a) ? src.slice(this.lineStart(a), a) : "") + src.slice(a, b), false);
        // blank lines of a container come and go with its children
        return box ? s.replace(/\n[ \t\f]*(?=\n)/g, "") : s;
      }).join("\n");
      const exact = all.reduce((s, x) => s + x.length + ":" + x, d.branch.length + ":" + d.branch);
      // where the tree is a guess, or there is none, blanks count
      const plain = !this.lang || d.broken;
      const code = plain ? exact : d.branch.length + ":" + d.branch + d.tokens.join("");
      const comment = plain ? "" : d.comments.join("");
      const whole = d === this.top || d === this.imports;
      let end = d.span[1] - 1;
      while (end > d.span[0] && !notBlank(src[end])) end--;
      const lines: Span = whole ? [own[0]?.[0] ?? 1, own.at(-1)?.[1] ?? 1] : [lineAt(d.span[0]), lineAt(end)];
      const unit: Unit = {
        key: d.key, kind: d.kind, name: d.name, container: d.container, ordinal: 0, turn: "",
        from: lines[0], to: lines[1], own,
        hash: sha256(`${plain ? "text" : "code"} ${this.lang} ${code.length} ${code}${comment}`),
        rawHash: sha256("exact " + exact),
      };
      out.push({ unit, draft: d, code, comment, exact, raw });
    }
    // drafts are in the order of the text, a container before what is in it, but for the last two
    out.sort((a, b) => a.unit.from - b.unit.from);
    const seen = new Map<string, number>();
    for (const { unit } of out) {
      unit.ordinal = (seen.get(unit.key) ?? 0) + 1;
      if (this.lang === "python" && unit.ordinal > 1) unit.turn = ":" + unit.ordinal;
      seen.set(unit.key, unit.ordinal);
    }
    return out;
  }
}

function children(n: SyntaxNode): SyntaxNode[] {
  const out: SyntaxNode[] = [];
  for (let c = n.firstChild; c; c = c.nextSibling) out.push(c);
  return out;
}

/** A string that is the first statement of a body. */
function isDocstring(n: SyntaxNode, text: string): boolean {
  const s = n.firstChild;
  if (s?.name !== "String" || s.nextSibling || !/^[rRuU]?["']/.test(text.slice(s.from, s.from + 2))) return false;
  let p = n.prevSibling;
  while (p?.name === "Comment") p = p.prevSibling;
  return !p || p.name === ":";
}

// ---- two texts ----

function compare(old: Side, now: Side): UnitChange[] {
  const mates = pair(old, now);
  const moved = findMoved(old, now, mates);
  const broken = old.broken || now.broken; // the tree of a broken text may put any declaration in the wrong place
  const change = (o: TextUnit | null, n: TextUnit | null): UnitChange => {
    const u = (n ?? o)!.unit;
    const cls = !o ? "added" : !n ? "removed" : classify(o, n);
    const m = !!n && moved.has(n);
    const renamed = !!o && !!n && o.unit.name !== n.unit.name;
    return {
      key: u.key, cls, old: o?.unit ?? null, new: n?.unit ?? null, moved: m, renamedFrom: renamed ? o.unit.name : "",
      unsure: (cls !== "same" || m) && (broken || u.ordinal > MAX_SHARED),
    };
  };
  const taken = new Map([...mates].map(([n, o]) => [o, n]));
  // removed units, by the unit of the new text they follow
  const after = new Map<TextUnit | null, TextUnit[]>();
  let last: TextUnit | null = null;
  for (const o of old.units) {
    const n = taken.get(o);
    if (n) last = n;
    else add(after, last, o);
  }
  const gone = (n: TextUnit | null) => (after.get(n) ?? []).map((o) => change(o, null));
  const all = [...gone(null), ...now.units.flatMap((n) => [change(mates.get(n) ?? null, n), ...gone(n)])];
  const group = new Map<string, number>();
  for (const { key } of all) {
    const n = (group.get(key) ?? 0) + 1;
    if (n > MAX_GROUP) throw new TooLarge(`이름이 같은 선언이 ${MAX_GROUP}개를 넘어`);
    group.set(key, n);
  }
  return all;
}

function classify(o: TextUnit, n: TextUnit): UnitClass {
  if (o.exact === n.exact) return "same"; // also when only one side is broken
  if (o.code !== n.code) return "changed";
  if (o.comment !== n.comment) return "comment";
  return o.raw !== n.raw ? "whitespace" : "same";
}

function add<K, V>(m: Map<K, V[]>, k: K, v: V) {
  const l = m.get(k);
  if (l) l.push(v);
  else m.set(k, [v]);
}

/** For each unit of the new text, the old one it continues. */
function pair(old: Side, now: Side): Map<TextUnit, TextUnit> {
  const mates = new Map<TextUnit, TextUnit>(), used = new Set<TextUnit>();
  const link = (olds: TextUnit[], news: TextUnit[], id: (u: TextUnit) => string) => {
    const by = new Map<string, TextUnit[]>();
    for (let i = olds.length - 1; i >= 0; i--) if (!used.has(olds[i])) add(by, id(olds[i]), olds[i]);
    for (const n of news) {
      const o = mates.has(n) ? undefined : by.get(id(n))?.pop();
      if (!o) continue;
      mates.set(n, o);
      used.add(o);
    }
  };
  const groups = (l: TextUnit[]) => {
    const m = new Map<string, TextUnit[]>();
    for (const u of l) add(m, u.unit.key, u);
    return m;
  };
  // what is declared in a container tells two impls of one type apart
  const inner = new Map<Draft, string>();
  for (const { unit, draft } of [...old.units, ...(now === old ? [] : now.units)]) {
    if (draft.parent) inner.set(draft.parent, (inner.get(draft.parent) ?? "") + unit.key + "\n");
  }
  const olds = groups(old.units);
  for (const [key, news] of groups(now.units)) {
    const l = olds.get(key);
    if (!l) continue;
    if (l.length > 1 || news.length > 1) {
      link(l, news, (u) => u.unit.hash + (inner.get(u.draft) ?? ""));
      link(l, news, (u) => u.unit.hash);
      link(l, news, (u) => u.code);
      link(l, news, (u) => u.draft.qual);
    }
    link(l, news, () => "");
  }
  // left over: the same code elsewhere, then the same but for its name
  const rest = (l: TextUnit[]) => l.filter((u) => !mates.has(u) && !used.has(u) && u.draft.tokens.length >= MIN_TOKENS && u.unit.name);
  const lo = rest(old.units), ln = rest(now.units);
  link(lo, ln, (u) => JSON.stringify([u.unit.kind, u.unit.name, u.code]));
  link(lo, ln, ({ unit, draft }) => {
    const own = unit.name.length + ":" + unit.name;
    return JSON.stringify([unit.container, unit.kind, draft.branch, draft.tokens.map((t) => (t === own ? "" : t))]);
  });
  return mates;
}

/** Units that stand elsewhere: under another key, in another container, or in another order. */
function findMoved(old: Side, now: Side, mates: Map<TextUnit, TextUnit>): Set<TextUnit> {
  const out = new Set<TextUnit>();
  if (!old.top || !now.top) return out;
  const oldOf = new Map<Draft, Draft>([[now.top, old.top]]);
  for (const [n, o] of mates) oldOf.set(n.draft, o.draft);
  const families = new Map<Draft, TextUnit[]>();
  for (const [n, o] of mates) {
    const p = n.draft.parent;
    if (!p) continue;
    const renamed = o.unit.name !== n.unit.name;
    if (oldOf.get(p) !== o.draft.parent || (o.unit.key !== n.unit.key && !renamed)) out.add(n);
    else if (o.draft.spots.length === n.draft.spots.length) add(families, p, n);
  }
  const units = new Map(now.units.map((u) => [u.draft, u]));
  for (const [p, kids] of families) {
    const spots = kids.flatMap((n) => n.draft.spots.map((spot, i) => ({ n, spot, was: mates.get(n)!.draft.spots[i] })));
    spots.sort((a, b) => a.spot.pos - b.spot.pos);
    const stay = longestRun(spots.map((s) => s.was.pos));
    spots.forEach((s, i) => {
      if (!stay.has(i)) out.add(s.n);
    });
    // A statement of the container that went past a declaration changes neither
    // text, but `main()` before or after a def is not the same program.
    const u = units.get(p), o = u && mates.get(u);
    if (o && ["same", "whitespace"].includes(classify(o, u)) && spots.some((s) => !out.has(s.n) && s.spot.before !== s.was.before)) out.add(u);
  }
  return out;
}

/** The places of a longest rising run in s. */
function longestRun(s: number[]): Set<number> {
  const ends: number[] = [], before: number[] = [];
  s.forEach((x, i) => {
    let a = 0, b = ends.length;
    while (a < b) {
      const m = (a + b) >> 1;
      if (s[ends[m]] < x) a = m + 1;
      else b = m;
    }
    before[i] = a ? ends[a - 1] : -1;
    ends[a] = i;
  });
  const out = new Set<number>();
  for (let i = ends.at(-1) ?? -1; i >= 0; i = before[i]) out.add(i);
  return out;
}

// What the hover box shows, as nodes: errors at the place first, then what the
// language server says. Drawn like a doc comment (docRender.ts): every piece of
// text goes in as a text node, nothing in it is fetched, and only places the
// core named (Location with a path or a source) can be pressed.
import type { SyntaxNode } from "@lezer/common";
import type { HoverAnswer, Location, Problem } from "../bridge/types";
import type { DocBlock } from "../doctext";
import { canOpen } from "../nav";
import { dotted } from "../paint";
import { MODULE_HINT } from "../problems";
import { colour, crowded, drawn, el, Md } from "./docRender";
import { languageNamed } from "./langs";

/** Most text drawn; the core cuts there too. */
export const HOVER_MAX = 20_000;
/** Code longer than this stays without colours. */
const COLOURED = 20_000;

/** side: pressed with ⌥⌘, to open it in the side pane. */
export type OpenPlace = (to: Location, side: boolean) => void;

const none = { text: "", lang: "" } as unknown as DocBlock;

/** Where a place is, for the reader: a path of the folder, or the library and the path in it. */
export function placeName(l: Location): string {
  const at = l.source ? `저장소 밖 · ${l.source.label} · ${l.source.rel}` : l.path ?? `저장소 밖 · ${l.outside ?? ""}`;
  return `${at}:${l.start.line}`;
}

/**
 * The server's markdown. It differs from a Rust doc comment in its code (a
 * fence without a name is of the file's language, and no line is hidden) and
 * in its links ("place:N" names places[N]).
 */
export class HoverMd extends Md {
  constructor(src: string, readonly fenceLang: string, readonly places: Location[], readonly open: OpenPlace) {
    super(src, none);
  }

  blockNode(n: SyntaxNode, into: HTMLElement): void {
    if (n.name === "FencedCode") {
      const info = n.getChild("CodeInfo");
      const name = info ? /^[^\s,{]*/.exec(this.text(info).trim())![0] : "";
      into.append(this.code(n.getChildren("CodeText").map((t) => this.text(t)).join(""), name || this.fenceLang));
    } else if (n.name === "CodeBlock") {
      into.append(this.code(this.text(n).split("\n").map((l) => l.replace(/^(?: {4}|\t)/, "")).join("\n"), this.fenceLang));
    } else super.blockNode(n, into);
  }

  code(text: string, name: string): HTMLElement {
    const pre = el("pre", "cm-doc-pre", text);
    if (name && text.length <= COLOURED && !crowded()) languageNamed(name).then((lang) => lang && colour(pre, text, lang)).catch(() => {});
    return pre;
  }

  link(c: SyntaxNode, into: HTMLElement) {
    const p = this.linkParts(c);
    const to = /^place:(\d{1,6})$/.exec(p.dest);
    const place = to ? this.places[Number(to[1])] : undefined;
    const live = !!place && canOpen(place);
    const span = el("span", live ? "cm-hover-link" : "cm-doc-other");
    this.inline(c, span, p.textFrom, p.textTo);
    if (live) {
      span.setAttribute("role", "button");
      span.title = dotted(`${placeName(place)} (누르면 열기)`);
      span.onmousedown = (e) => {
        if (e.button !== 0) return;
        e.preventDefault();
        e.stopPropagation();
        this.open(place, e.metaKey && e.altKey);
      };
    } else if (place) span.title = dotted(`${placeName(place)} (열지 않음)`);
    // an address is read, not followed; one that names no place says nothing
    else if (!to && p.dest !== p.text) span.title = dotted(p.dest);
    into.append(span);
  }
}

/** The server's answer as nodes; null when it says nothing. */
export function hoverDom(a: Pick<HoverAnswer, "text" | "lang" | "places" | "truncated">, open: OpenPlace): HTMLElement | null {
  if (!a.text.trim()) return null;
  const cut = a.text.length > HOVER_MAX;
  const root = new HoverMd(cut ? a.text.slice(0, HOVER_MAX) : a.text, a.lang, a.places, open).render();
  if (cut || a.truncated) root.append(el("p", "cm-hover-cut", "길어서 뒤를 줄였습니다"));
  return root;
}

/** "error", "warning", or "module": one that was not found, for it is not installed here or its name is wrong. */
export type ProblemLook = "error" | "warning" | "module";
export const lookOf = (p: Problem): ProblemLook => (p.missingModule ? "module" : p.severity);
export const lookWord: Record<ProblemLook, string> = { error: "오류", warning: "경고", module: "찾지 못한 모듈" };

/** The errors of a place, the worst first. tool: who found them. */
export function problemDom(items: Problem[], tool: string): HTMLElement {
  const rank: ProblemLook[] = ["error", "warning", "module"];
  const box = el("div", "cm-hover-problems");
  return drawn(box, () => {
    for (const p of [...items].sort((a, b) => rank.indexOf(lookOf(a)) - rank.indexOf(lookOf(b)))) {
      const row = el("div", `cm-hover-problem cm-hover-${lookOf(p)}`);
      row.append(el("b", "", lookWord[lookOf(p)]), el("span", "cm-hover-message", p.message));
      const from = [tool, p.code].filter(Boolean).join(" · ");
      if (from) row.append(el("span", "cm-hover-from", from));
      box.append(row);
    }
    if (items.some((p) => lookOf(p) === "module")) box.append(el("div", "cm-hover-hint", MODULE_HINT));
  });
}

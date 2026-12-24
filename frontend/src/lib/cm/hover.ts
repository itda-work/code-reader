// The box with the type and the docs of a name, and the errors at a place. The
// pointer opens it after a rest of 300 ms, F1 opens it at the selection. It is
// CodeMirror's hover tooltip, with what that leaves open: it closes when the
// code moves under it, and it does not take a line-end hint or a typeset
// comment for the name in front of it.
import { foldedRanges } from "@codemirror/language";
import { type EditorState, Prec, type Extension } from "@codemirror/state";
import {
  activateHover, closeHoverTooltips, EditorView, hasHoverTooltips, hoverTooltip, keymap, repositionTooltips, type Tooltip, tooltips, ViewPlugin, type ViewUpdate,
} from "@codemirror/view";
import type { HoverAnswer } from "../bridge/types";
import type { Lang, Spot } from "../nav";
import { isKeywordAt, wordAt } from "../samename";
import { docTheme } from "./docTypeset";
import { el } from "./docRender";
import { hoverDom, type OpenPlace, problemDom } from "./hoverRender";
import { type PlacedProblem, problemsAt, problemsIn } from "./marks";

export interface HoverHooks {
  /** Asks the language server; null: there is none to ask. */
  ask(at: Spot): Promise<HoverAnswer | null>;
  open: OpenPlace;
  /** The pointer opens the box (a setting; F1 always does). */
  on(): boolean;
  lang(): Lang;
  /** Who found the errors. */
  tool(): string;
}

/** ms the pointer rests on a name before the box opens. */
export const HOVER_REST = 300;
/** ms an answer is waited for. */
const PATIENCE = 3000;

/** What is drawn over or beside the code: the pointer on it is on no name. */
const NOT_CODE = ".cm-inlay, .cm-doc-block, .cm-peek-wrap, .cm-sticky, .cm-minimap, .cm-gutters, .cm-panels, .cm-foldPlaceholder, .cm-tooltip";

/** What the server said: something to draw, or why there is nothing. */
interface Said {
  dom: HTMLElement | null;
  why: string;
}

interface Found {
  /** the range the pointer may stay on */
  from: number;
  to: number;
  problems: PlacedProblem[];
  word: boolean;
}

/** What there is at pos. side as in wordAt: 0 for the caret, which only touches a word. */
export function lookAt(state: EditorState, pos: number, side: -1 | 0 | 1): Found {
  const word = wordAt(state.doc, pos, side);
  const problems = problemsAt(state, pos, side);
  const at = word ?? (problems.length ? { from: Math.max(...problems.map((p) => p.from)), to: Math.min(...problems.map((p) => p.to)) } : { from: pos, to: pos });
  return { from: at.from, to: at.to, problems, word: !!word };
}

/** What a typeset comment or the dots of a fold stand for: the errors in it have no other place to be read at. */
function shutAt(view: EditorView, pos: number, target: Element | null): { from: number; to: number } | null {
  if (target?.closest(".cm-doc-block")) return view.lineBlockAt(pos);
  let at: { from: number; to: number } | null = null;
  if (target?.closest(".cm-foldPlaceholder")) foldedRanges(view.state).between(pos, pos, (from, to) => void (at = { from, to }));
  return at;
}

/** Is the pointer's place one to stay silent at? */
export function silentAt(target: Element | null, buttons: number): boolean {
  return buttons !== 0 || !!target?.closest(NOT_CODE);
}

/** Watches the pointer and the scroller of one view. */
class Guard {
  target: Element | null = null;
  buttons = 0;
  /** the pointer is on this pane: an answer that comes after it left opens nothing */
  inside = false;
  private moved = 0;
  /** grows when what was asked for is not wanted any more */
  gen = 0;
  /** where the code stood when the box opened or was asked for; null: not yet at rest */
  private at: { top: number; left: number } | null = null;
  /** what F1 opens */
  given: Tooltip | null = null;

  constructor(readonly view: EditorView) {
    view.dom.addEventListener("mousemove", this.move, true);
    view.dom.addEventListener("mouseleave", this.leave);
    view.scrollDOM.addEventListener("scroll", this.scroll, { passive: true });
    view.scrollDOM.addEventListener("wheel", this.wheel, { passive: true });
    view.dom.ownerDocument.addEventListener("mousedown", this.press, true);
  }

  /** The code stands where it is to stay: from now on scrolling closes. */
  rest() {
    this.at = { top: this.view.scrollDOM.scrollTop, left: this.view.scrollDOM.scrollLeft };
  }

  /** Another text comes in at its own place: that is no scrolling of the reader's, and what waits is asked again. */
  update(u: ViewUpdate) {
    if (u.docChanged) this.at = null;
  }

  /** CodeMirror asks again as soon as the view changes while an answer is awaited, also of a pointer on its way. */
  get resting(): boolean {
    return this.inside && Date.now() - this.moved >= HOVER_REST;
  }

  private leave = () => {
    this.inside = false;
  };
  private move = (e: MouseEvent) => {
    this.inside = true;
    this.moved = Date.now();
    this.target = e.target instanceof Element ? e.target : null;
    this.buttons = e.buttons;
  };
  private scroll = () => {
    const s = this.view.scrollDOM;
    if (this.at && (Math.abs(s.scrollTop - this.at.top) > 1 || Math.abs(s.scrollLeft - this.at.left) > 1)) this.drop();
  };
  private wheel = () => {
    if (this.at) this.drop();
  };
  private press = (e: MouseEvent) => {
    if (this.at && !(e.target instanceof Element && e.target.closest(".cm-tooltip") && this.view.dom.contains(e.target))) this.drop();
  };

  /** Close the box and forget what was asked for it. */
  drop(): boolean {
    this.gen++;
    this.at = null;
    if (!hasHoverTooltips(this.view.state)) return false;
    this.view.dispatch({ effects: closeHoverTooltips });
    return true;
  }

  destroy() {
    this.gen++;
    this.view.dom.removeEventListener("mousemove", this.move, true);
    this.view.dom.removeEventListener("mouseleave", this.leave);
    this.view.scrollDOM.removeEventListener("scroll", this.scroll);
    this.view.scrollDOM.removeEventListener("wheel", this.wheel);
    this.view.dom.ownerDocument.removeEventListener("mousedown", this.press, true);
  }
}

/** Resolves once the code has stood still for a few frames (a jump scrolls in the frames after it). */
function still(view: EditorView): Promise<void> {
  return new Promise((done) => {
    let last = NaN, same = 0, n = 0;
    const look = () => {
      const top = view.scrollDOM.scrollTop;
      same = top === last ? same + 1 : 0;
      last = top;
      if (same >= 3 || ++n > 40) done();
      else requestAnimationFrame(look);
    };
    look();
  });
}

export class HoverBox {
  readonly extension: Extension;
  private readonly guard = ViewPlugin.fromClass(Guard);
  private readonly tip;

  constructor(private readonly hooks: HoverHooks) {
    this.tip = hoverTooltip((view, pos, side) => this.byPointer(view, pos, side), { hoverTime: HOVER_REST, hideOnChange: true });
    this.extension = [
      this.guard,
      this.tip,
      docTheme,
      hoverTheme,
      // inside its own pane: the pane beside it is painted over what leaves this one
      tooltips({ tooltipSpace: (v) => v.scrollDOM.getBoundingClientRect() }),
      Prec.highest(keymap.of([{ key: "Escape", run: (v) => this.close(v) }])),
    ];
  }

  private byPointer(view: EditorView, pos: number, side: -1 | 1): Tooltip | null | Promise<Tooltip | null> {
    const g = view.plugin(this.guard);
    if (!g) return null;
    if (g.given) return g.given;
    if (!g.resting || !this.hooks.on()) return null;
    const shut = g.buttons === 0 && shutAt(view, pos, g.target);
    if (shut) {
      const problems = problemsIn(view.state, shut.from, shut.to);
      if (!problems.length) return null;
      g.rest();
      return this.box({ from: shut.from, to: shut.to, problems, word: false }, { dom: null, why: "" });
    }
    if (silentAt(g.target, g.buttons)) return null;
    const at = lookAt(view.state, pos, side);
    // the docs of `let` in the way of every pause help nobody; F1 has them
    const name = at.word && !isKeywordAt(view.state, { from: at.from, to: at.to, text: view.state.sliceDoc(at.from, at.to) }, this.hooks.lang());
    if (!name && !at.problems.length) return null;
    const my = ++g.gen;
    g.rest();
    const asked = name ? this.ask(view, pos) : Promise.resolve<Said>({ dom: null, why: "" });
    if (at.problems.length) return this.box(at, asked);
    return asked.then((s) => (my === g.gen && g.inside && s.dom ? this.box(at, s) : null));
  }

  /**
   * F1: the box at the start of the selection. Gives why there is none, "" when it opens (or is not wanted any more).
   * again: how often it is asked anew when the text is read again from the disk meanwhile: the answer was for another place.
   */
  async here(view: EditorView, again = 2): Promise<string> {
    const g = view.plugin(this.guard);
    if (!g) return "";
    this.close(view);
    const my = ++g.gen;
    const { doc } = view.state, pos = view.state.selection.main.from;
    const other = () => (again ? this.here(view, again - 1) : "파일이 계속 바뀌어 설명을 열지 못했습니다. 잠시 뒤 다시 열어 보세요.");
    const b = view.lineBlockAt(pos), top = view.scrollDOM.scrollTop - view.documentPadding.top;
    if (b.top < top || b.bottom > top + view.scrollDOM.clientHeight) view.dispatch({ effects: EditorView.scrollIntoView(pos, { y: "center" }) });
    await still(view);
    if (my !== g.gen) return "";
    if (view.state.doc !== doc) return other();
    g.rest();
    const at = lookAt(view.state, pos, 0);
    const asked = this.ask(view, pos);
    let said: Said | Promise<Said> = asked;
    if (!at.problems.length) {
      said = await asked;
      if (my !== g.gen) return "";
      if (view.state.doc !== doc) return other();
      if (!said.dom) return said.why;
    }
    g.given = this.box(at, said);
    try {
      activateHover(view, pos, 1, { tooltip: this.tip });
    } finally {
      g.given = null;
    }
    return "";
  }

  isOpen(view: EditorView): boolean {
    return hasHoverTooltips(view.state);
  }

  close(view: EditorView): boolean {
    return view.plugin(this.guard)?.drop() ?? false;
  }

  private async ask(view: EditorView, pos: number): Promise<Said> {
    const none = (why: string): Said => ({ dom: null, why });
    const l = view.state.doc.lineAt(pos);
    let timer: ReturnType<typeof setTimeout> | undefined;
    const late = new Promise<"late">((r) => (timer = setTimeout(() => r("late"), PATIENCE)));
    try {
      const a = await Promise.race([this.hooks.ask({ line: l.number, col: pos - l.from }), late]);
      if (a === "late") return none("언어 서버가 3초 안에 답하지 않았습니다.");
      if (!a) return none("이 파일에는 설명을 줄 언어 서버가 없습니다.");
      if (a.state === "unavailable") return none(a.reason || "언어 서버의 답이 없습니다.");
      // an answer from before the index is there can be wrong
      if (a.state !== "final" && a.state !== "provisional") return none("언어 서버가 색인 중입니다. 준비되면 다시 열어 보세요.");
      const dom = hoverDom(a, (to, side) => {
        this.close(view);
        this.hooks.open(to, side);
      });
      return dom ? { dom, why: "" } : none("이 자리에는 언어 서버가 줄 설명이 없습니다.");
    } catch (e) {
      return none(`설명을 묻지 못했습니다: ${(e as Error)?.message ?? e}`);
    } finally {
      clearTimeout(timer);
    }
  }

  private box(at: Found, said: Said | Promise<Said>): Tooltip {
    return {
      pos: at.from, end: at.to, above: true,
      create: (view) => {
        const dom = el("div", "cm-hover-box");
        dom.dataset.testid = "hover";
        dom.style.maxWidth = `min(calc(var(--code-font-size) * 40), ${Math.max(200, view.scrollDOM.clientWidth - 16)}px)`;
        if (at.problems.length) dom.append(problemDom(at.problems.map((p) => p.problem), this.hooks.tool()));
        const add = (s: Said) => {
          if (!s.dom) return;
          dom.append(s.dom);
          if (dom.isConnected) repositionTooltips(view);
        };
        if (said instanceof Promise) said.then(add);
        else add(said);
        return { dom };
      },
    };
  }
}

const hoverTheme = EditorView.theme({
  ".cm-tooltip.cm-tooltip-hover": {
    display: "flex",
    flexDirection: "column",
    border: "1px solid #4a4f78",
    borderRadius: "5px",
    backgroundColor: "#22232d",
    boxShadow: "0 4px 16px rgba(0, 0, 0, 0.45)",
    overflow: "hidden",
  },
  ".cm-hover-box": {
    boxSizing: "border-box",
    minHeight: "0",
    maxHeight: "calc(var(--code-font-size) * 20)",
    overflow: "auto",
    overscrollBehavior: "contain",
    padding: "7px 11px",
    cursor: "auto",
    WebkitUserSelect: "text",
    userSelect: "text",
  },
  // not "anywhere": the box is as wide as its text asks for, and to find that width a long text without blanks takes seconds
  ".cm-hover-box .cm-doc-prose": { borderLeft: "none", paddingLeft: "0", overflowWrap: "break-word" },
  ".cm-hover-box .cm-doc-prose .cm-doc-pre": { padding: "0", backgroundColor: "transparent", fontSize: "calc(var(--code-font-size) * 0.875)", lineHeight: "1.5", whiteSpace: "pre-wrap" },
  ".cm-hover-link": { color: "#8be9fd", cursor: "pointer", textDecoration: "underline", textDecorationColor: "#5c6a90", textUnderlineOffset: "3px" },
  ".cm-hover-link .cm-doc-code": { color: "inherit" },
  ".cm-hover-link:hover": { textDecorationColor: "#8be9fd" },
  ".cm-hover-cut": { color: "#7f86ad", margin: "0.4em 0 0" },
  ".cm-hover-problems": {
    fontFamily: '-apple-system, "Apple SD Gothic Neo", sans-serif',
    fontSize: "calc(var(--code-font-size) * 0.8125)",
    lineHeight: "1.5",
    color: "#e1e5fb",
  },
  ".cm-hover-problems + .cm-doc-prose": { borderTop: "1px solid #3a3c4e", marginTop: "6px", paddingTop: "6px" },
  ".cm-hover-problem + .cm-hover-problem": { marginTop: "4px" },
  ".cm-hover-problem b": { marginRight: "0.6em", fontWeight: "600" },
  ".cm-hover-error b": { color: "#ff7b7b" },
  ".cm-hover-warning b": { color: "#e0b26a" },
  ".cm-hover-module b": { color: "#a3a4b7" },
  ".cm-hover-message": { whiteSpace: "pre-wrap", overflowWrap: "anywhere" },
  ".cm-hover-from": { marginLeft: "0.8em", color: "#7f86ad" },
  ".cm-hover-hint": { marginTop: "4px", color: "#a3a4b7" },
});

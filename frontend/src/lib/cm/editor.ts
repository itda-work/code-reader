// The read-only code surface. No caret and no input; selection, copy (⌘C),
// folding and find (⌘F, no replace) work.
import { Compartment, EditorSelection, EditorState, StateEffect, StateField, type Extension } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, highlightSpecialChars, keymap, lineNumbers } from "@codemirror/view";
import { codeFolding, foldEffect, foldedRanges, foldGutter, foldKeymap, forceParsing, syntaxHighlighting, indentUnit } from "@codemirror/language";
import { openSearchPanel, search, searchKeymap } from "@codemirror/search";
import { docComments } from "./docComments";
import { indentGuides } from "./indentGuides";
import { editorTheme, highlight } from "./theme";
import { lineEndField, markField, overlayTheme } from "./overlays";
import { stickyScopes } from "./sticky";
import { proseWrap } from "./wrap";
import { minimap } from "./minimap";
import { peekField, peekTheme } from "./peek";
import { keepTop } from "./keepTop";
import { readingMarks } from "./marks";
import { docTypeset, linkResolver, type LinkResolver } from "./docTypeset";

export const language = new Compartment();
/** Reading aids that can be switched without a new state. */
export const wrapSlot = new Compartment();
export const minimapSlot = new Compartment();
export const docSlot = new Compartment();
/** Themes that say nothing: a change from one to the other has the view measure its lines. */
const sizeSlot = new Compartment();
const sizeMarks = [EditorView.theme({}), EditorView.theme({})];

export interface Aids {
  /** wrap long lines (prose files only; the caller decides) */
  wrap: boolean;
  minimap: boolean;
  /** doc comments as prose (Rust and Python files only; the caller decides) */
  doc: boolean;
}

export const noAids: Aids = { wrap: false, minimap: false, doc: false };

export function aidExtensions(a: Aids, links: LinkResolver | null = null): Extension[] {
  return [
    wrapSlot.of(a.wrap ? proseWrap : []),
    minimapSlot.of(a.minimap ? minimap : []),
    docSlot.of(a.doc ? docTypeset : []),
    linkResolver.of(links),
  ];
}

/** Effects that switch the reading aids of a shown state. */
export function setAids(a: Aids): StateEffect<unknown>[] {
  return [
    wrapSlot.reconfigure(a.wrap ? proseWrap : []),
    minimapSlot.reconfigure(a.minimap ? minimap : []),
    docSlot.reconfigure(a.doc ? docTypeset : []),
  ];
}

function baseExtensions(): Extension[] {
  return [
    EditorState.readOnly.of(true), // blocks input; also hides "replace" in the find panel
    EditorView.editable.of(false), // no caret, no contenteditable
    EditorView.contentAttributes.of({ tabindex: "0", "aria-label": "code" }), // still focusable for keys
    EditorState.tabSize.of(4),
    EditorState.phrases.of({
      // find panel, in the same plain wording as the rest of the screen
      Find: "찾기", next: "다음", previous: "이전", all: "모두 고르기", "match case": "대소문자 구분",
      regexp: "정규식", "by word": "단어 단위", close: "닫기",
      "current match": "지금 찾은 곳", "on line": "줄", "Go to line": "줄로 가기", go: "가기",
      "Folded lines": "접힌 줄", "Unfolded lines": "펼친 줄", "Fold line": "줄 접기", "Unfold line": "줄 펼치기",
    }),
    indentUnit.of("    "),
    lineNumbers(),
    codeFolding({ placeholderText: "⋯" }),
    foldGutter({ openText: "⌄", closedText: "›" }),
    highlightSpecialChars(),
    search({ top: true }),
    keymap.of([
      // going to a line is the app's own (it goes into the history)
      ...searchKeymap.filter((k) => k.key !== "Mod-Alt-g"),
      ...foldKeymap,
      {
        key: "Mod-a",
        run: (v) => {
          v.dispatch({ selection: EditorSelection.single(0, v.state.doc.length) });
          return true;
        },
      },
    ]),
    syntaxHighlighting(highlight),
    docComments,
    indentGuides,
    targetField,
    peekField,
    lineEndField,
    markField,
    readingMarks,
    stickyScopes,
    editorTheme,
    overlayTheme,
    peekTheme,
    keepTop,
    sizeSlot.of(sizeMarks[0]),
  ];
}

/**
 * The letters changed size through CSS, which the view does not see. Asking it
 * to measure is not enough: it looks at its lines only when the height of the
 * whole content differs, and a file shorter than the screen is as high as the
 * screen at every size (the line numbers stayed where they were: 78 px off).
 */
export function lettersChanged(view: EditorView) {
  const was = sizeSlot.get(view.state);
  view.dispatch({ effects: sizeSlot.reconfigure(sizeMarks[was === sizeMarks[0] ? 1 : 0]) });
  view.plugin(keepTop)?.hold();
}

export function makeState(doc: string, lang: Extension | null, aids: Aids = noAids, links: LinkResolver | null = null, more: Extension = []): EditorState {
  return EditorState.create({ doc, extensions: [baseExtensions(), language.of(lang ?? []), aidExtensions(aids, links), more] });
}

export function makeView(parent: HTMLElement): EditorView {
  return new EditorView({ parent, state: makeState("", null) });
}

/** 1-based number of the first line that is at least half visible at the top. */
export function topLine(view: EditorView): number {
  const y = view.scrollDOM.getBoundingClientRect().top - view.documentTop + view.defaultLineHeight / 2;
  const block = view.lineBlockAtHeight(Math.max(0, y));
  return view.state.doc.lineAt(block.from).number;
}

/** Scroll so that 1-based line n is at the top. */
export function scrollToLine(view: EditorView, n: number) {
  const line = view.state.doc.line(Math.max(1, Math.min(n, view.state.doc.lines)));
  view.dispatch({ effects: EditorView.scrollIntoView(line.from, { y: "start", yMargin: 0 }) });
}

/**
 * Parse as far as the screen shows, before it is drawn. The rest is left to
 * the time the page is idle, and WebKit does not tell: a place far down a file
 * just opened stood without colours for half a second.
 */
export function parseShown(view: EditorView) {
  forceParsing(view, view.viewport.to, 50);
}

/** The most folds that are kept of a file. */
const MAX_FOLDS = 200;

/** What is folded, as pairs of offsets. */
export function foldsOf(state: EditorState): [number, number][] {
  const out: [number, number][] = [];
  foldedRanges(state).between(0, state.doc.length, (from, to) => {
    if (out.push([from, to]) >= MAX_FOLDS) return false;
  });
  return out;
}

/** Put a new state back to where it was read: folds and selection first (they change heights), then the line at the top. */
export function goBack(view: EditorView, line: number, folds: [number, number][], anchor: number, head: number) {
  const { doc } = view.state;
  const at = doc.line(Math.max(1, Math.min(line, doc.lines)));
  view.dispatch({
    // the start of the file is where a selection is that nobody made
    selection: anchor || head ? EditorSelection.single(Math.min(anchor, doc.length), Math.min(head, doc.length)) : undefined,
    effects: [
      ...folds.slice(0, MAX_FOLDS).filter(([a, b]) => a >= 0 && a < b && b <= doc.length).map(([from, to]) => foldEffect.of({ from, to })),
      EditorView.scrollIntoView(at.from, { y: "start", yMargin: 0 }),
    ],
  });
}

/**
 * Replace the document, keeping the reading line. Only the part that differs
 * is replaced, so CodeMirror's scroll anchor keeps the line at the top where
 * it is to the pixel, also when a block above it changes height. When the
 * line at the top itself changed, it is put back at the top by number.
 */
export function replaceDoc(view: EditorView, doc: string) {
  const old = view.state.doc.toString();
  const max = Math.min(old.length, doc.length);
  let a = 0;
  while (a < max && old.charCodeAt(a) === doc.charCodeAt(a)) a++;
  let b = 0;
  while (b < max - a && old.charCodeAt(old.length - 1 - b) === doc.charCodeAt(doc.length - 1 - b)) b++;
  const keep = topLine(view);
  const top = view.state.doc.line(keep);
  view.dispatch({ changes: { from: a, to: old.length - b, insert: doc.slice(a, doc.length - b) } });
  if (top.to >= a && top.from <= old.length - b) scrollToLine(view, keep);
}

/** 1-based line and UTF-16 column of a document offset. */
export function lineCol(view: EditorView, pos: number): { line: number; col: number } {
  const l = view.state.doc.lineAt(pos);
  return { line: l.number, col: pos - l.from };
}

/** Document offset of a 1-based line and UTF-16 column, clamped to the document. */
export function offsetOf(view: EditorView, line: number, col: number): number {
  const doc = view.state.doc;
  const l = doc.line(Math.max(1, Math.min(line, doc.lines)));
  return Math.min(l.from + Math.max(0, col), l.to);
}

const setTarget = StateEffect.define<{ from: number; to: number } | null>();

/** The place a jump landed on, marked with a background (no change to metrics). */
export const targetField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(deco, tr) {
    deco = deco.map(tr.changes);
    for (const e of tr.effects) {
      if (e.is(setTarget)) {
        deco = e.value && e.value.to > e.value.from
          ? Decoration.set([Decoration.mark({ class: "cm-target" }).range(e.value.from, e.value.to)])
          : Decoration.none;
      }
    }
    return deco;
  },
  provide: (f) => EditorView.decorations.from(f),
});

/** Mark from..to, select it, and scroll it a few lines below the top. */
export function reveal(view: EditorView, from: number, to: number) {
  const line = view.state.doc.lineAt(from).number;
  const top = view.state.doc.line(Math.max(1, line - 6));
  view.dispatch({
    selection: EditorSelection.single(from, to),
    effects: [setTarget.of({ from, to }), EditorView.scrollIntoView(top.from, { y: "start", yMargin: 0 })],
  });
  // Six lines of context above suit code; wrapped prose lines (or tall doc
  // blocks) can be many rows each and push the target below the screen.
  // Once laid out, if the target is not on screen, centre it instead. A view
  // measures before it scrolls, so the first look can be at the place left.
  const look = (last: boolean) => view.requestMeasure({
    read: (v) => {
      if (from > v.state.doc.length) return false; // another text by now
      const b = v.lineBlockAt(from);
      const top = v.scrollDOM.scrollTop - v.documentPadding.top;
      return b.top < top || b.bottom > top + v.scrollDOM.clientHeight;
    },
    write: (off, v) => {
      // not inside the measure: a new transaction must wait until it is done
      if (off) setTimeout(() => {
        if (!last) look(true);
        else if (from <= v.state.doc.length) v.dispatch({ effects: EditorView.scrollIntoView(from, { y: "center" }) });
      });
    },
  });
  look(false);
}

export function clearTarget(view: EditorView) {
  view.dispatch({ effects: setTarget.of(null) });
}

export function openFind(view: EditorView) {
  view.focus();
  openSearchPanel(view);
}

const peekLine = Decoration.line({ class: "cm-peek-target" });

/** The small read-only code in a peek: the same face, numbers and colours, the target line marked. */
export function makePeekState(doc: string, lang: Extension | null, target: number): EditorState {
  const marks = StateField.define<DecorationSet>({
    create: (s) => {
      const n = Math.max(1, Math.min(target, s.doc.lines));
      return Decoration.set([peekLine.range(s.doc.line(n).from)]);
    },
    update: (d, tr) => d.map(tr.changes),
    provide: (f) => EditorView.decorations.from(f),
  });
  return EditorState.create({
    doc,
    extensions: [
      EditorState.readOnly.of(true),
      EditorView.editable.of(false),
      EditorView.contentAttributes.of({ tabindex: "-1", "aria-label": "peek" }),
      EditorState.tabSize.of(4),
      lineNumbers(),
      highlightSpecialChars(),
      syntaxHighlighting(highlight),
      docComments,
      indentGuides,
      marks,
      editorTheme,
      EditorView.theme({ ".cm-peek-target": { backgroundColor: "#3d3f55" }, ".cm-content": { padding: "0" } }),
      language.of(lang ?? []),
    ],
  });
}

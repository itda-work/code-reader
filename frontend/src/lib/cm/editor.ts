// The read-only code surface. No caret and no input; selection, copy (⌘C),
// folding and find (⌘F, no replace) work.
import { Compartment, EditorSelection, EditorState, type StateEffect, StateField, type Extension } from "@codemirror/state";
import { Decoration, type DecorationSet, EditorView, keymap, lineNumbers } from "@codemirror/view";
import { codeFolding, foldEffect, foldedRanges, foldGutter, foldKeymap, forceParsing, syntaxHighlighting, indentUnit, unfoldEffect } from "@codemirror/language";
import { openSearchPanel, search, searchKeymap, searchPanelOpen } from "@codemirror/search";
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
import { blocksOf, docTypeset, linkResolver, type LinkResolver } from "./docTypeset";
import { byHand, picked, setTarget, targetField } from "./target";
import { unseenSigns } from "./unseen";
import { lineChanges } from "../linediff";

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

/** ⌘D: the word at the caret. The reader selects it (byHand), which CodeMirror's own does not say. */
export function selectWord(view: EditorView): boolean {
  const { main } = view.state.selection, word = main.empty ? view.state.wordAt(main.head) : null;
  if (word) view.dispatch({ selection: EditorSelection.single(word.from, word.to), userEvent: "select" });
  return true;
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
    unseenSigns,
    search({ top: true }),
    keymap.of([
      // going to a line is the app's own (it goes into the history); there is one selection, so none is added to it
      ...searchKeymap.filter((k) => !["Mod-Alt-g", "Mod-d", "Mod-Shift-l"].includes(k.key ?? "")),
      { key: "Mod-d", run: selectWord },
      ...foldKeymap,
      {
        key: "Mod-a",
        run: (v) => {
          v.dispatch({ selection: EditorSelection.single(0, v.state.doc.length), userEvent: "select" });
          return true;
        },
      },
    ]),
    syntaxHighlighting(highlight),
    docComments,
    indentGuides,
    targetField,
    picked,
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
    userEvent: "select", // only what the reader selected is kept (CodeView.where)
    effects: [
      ...folds.slice(0, MAX_FOLDS).filter(([a, b]) => a >= 0 && a < b && b <= doc.length).map(([from, to]) => foldEffect.of({ from, to })),
      EditorView.scrollIntoView(at.from, { y: "start", yMargin: 0 }),
    ],
  });
}

/**
 * Replace the document. Only the lines that differ are replaced, each run of
 * them on its own, so what is selected, painted, folded or open between two of
 * them stays. The line at the top stays where it is to the pixel, or what took
 * its place does (keepTop.ts).
 */
export function replaceDoc(view: EditorView, doc: string) {
  const changes = lineChanges(view.state.doc.toJSON(), doc.split(/\r\n?|\n/)); // as CodeMirror takes a text apart
  if (changes.length) view.dispatch({ changes });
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

/** Mark from..to, select it, and scroll it a few lines below the top. */
export function reveal(view: EditorView, from: number, to: number) {
  const line = view.state.doc.lineAt(from).number;
  const top = view.state.doc.line(Math.max(1, line - 6));
  view.dispatch({
    selection: EditorSelection.single(from, to),
    effects: [setTarget.of({ from, to }), EditorView.scrollIntoView(top.from, { y: "start", yMargin: 0 })],
  });
  keepInSight(view, from);
}

/** Folds that hide something of the whole lines from..to: a letter, or the line break before them. */
function foldsOver(state: EditorState, from: number, to: number): { from: number; to: number }[] {
  const out: { from: number; to: number }[] = [];
  foldedRanges(state).between(from, to, (a, b) => {
    if ((a < from && b >= from) || Math.max(a, from) < Math.min(b, to)) out.push({ from: a, to: b });
  });
  return out;
}

/** Whether 1-based lines first..last are on screen from end to end: not folded, not drawn as prose, not under the sticky rows. */
export function inSight(view: EditorView, first: number, last: number): boolean {
  const { doc } = view.state;
  if (first < 1 || last > doc.lines || first > last) return false;
  const from = doc.line(first).from, to = doc.line(last).to;
  if (foldsOver(view.state, from, to).length) return false;
  // of a comment drawn as prose the lines are not seen; painted, it opens and pushes what is below it away
  const docs = blocksOf(view.state);
  if (docs?.blocks.some((b) => b.from <= to && b.to >= from && !docs.raw(b))) return false;
  const s = view.scrollDOM;
  const top = s.scrollTop - view.documentPadding.top;
  const cover = view.dom.querySelectorAll(".cm-sticky-row").length * view.defaultLineHeight;
  return view.lineBlockAt(from).top >= top + cover - 1 && view.lineBlockAt(to).bottom <= top + s.clientHeight + 1;
}

/**
 * Go to 1-based lines first..last without selecting them. What the reader has
 * selected stays (byHand); else the caret goes to the first line.
 * paint: give them their mark, else no line has it. scroll: bring them into
 * view, as reveal does. still: not even the caret moves, so a comment that is
 * open for it and the hover box stay.
 */
export function showLines(view: EditorView, first: number, last: number, o: { paint: boolean; scroll: boolean; still?: boolean }) {
  const { doc } = view.state;
  const line = Math.max(1, Math.min(first, doc.lines));
  const from = doc.line(line).from, to = doc.line(Math.max(line, Math.min(last, doc.lines))).to;
  const top = doc.line(Math.max(1, line - 6));
  view.dispatch({
    selection: view.state.field(byHand) || o.still ? undefined : EditorSelection.single(from),
    effects: [
      setTarget.of(o.paint ? { from, to, only: true } : null),
      ...foldsOver(view.state, from, to).map((f) => unfoldEffect.of(f)),
      ...(o.scroll ? [EditorView.scrollIntoView(top.from, { y: "start", yMargin: 0 })] : []),
    ],
  });
  if (o.scroll) keepInSight(view, from);
}

/** Once it is laid out: the line at from is on screen. */
function keepInSight(view: EditorView, from: number) {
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

export const finding = (view: EditorView) => searchPanelOpen(view.state);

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
      unseenSigns,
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

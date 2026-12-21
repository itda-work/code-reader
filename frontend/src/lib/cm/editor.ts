// The read-only code surface. No caret and no input; selection, copy (⌘C),
// folding and find (⌘F, no replace) work.
import { Compartment, EditorSelection, EditorState, type Extension } from "@codemirror/state";
import { EditorView, highlightSpecialChars, keymap, lineNumbers } from "@codemirror/view";
import { codeFolding, foldGutter, foldKeymap, syntaxHighlighting, indentUnit } from "@codemirror/language";
import { openSearchPanel, search, searchKeymap } from "@codemirror/search";
import { docComments } from "./docComments";
import { indentGuides } from "./indentGuides";
import { editorTheme, highlight } from "./theme";

export const language = new Compartment();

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
      ...searchKeymap.filter((k) => !/replace/i.test(k.run?.name ?? "")),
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
    editorTheme,
  ];
}

export function makeState(doc: string, lang: Extension | null): EditorState {
  return EditorState.create({ doc, extensions: [baseExtensions(), language.of(lang ?? [])] });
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

/** Replace the document, keeping the reading line. */
export function replaceDoc(view: EditorView, doc: string) {
  const keep = topLine(view);
  view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: doc } });
  scrollToLine(view, keep);
}

export function openFind(view: EditorView) {
  view.focus();
  openSearchPanel(view);
}

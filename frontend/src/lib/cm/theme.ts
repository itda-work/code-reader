// Dark scheme. Colours start from spikes/0a-typography/index.html (Dracula
// Colorful as measured in step 0 a). Glyph metrics come from CSS variables set
// from the typography profile (lib/profile.ts); nothing here may change line
// height or advance width.
import { HighlightStyle } from "@codemirror/language";
import { EditorView } from "@codemirror/view";
import { tags as t, type Tag } from "@lezer/highlight";

export const colors = {
  bg: "#292a35",
  fg: "#f8f8f3",
  gutter: "#a3a4b7",
  keyword: "#e786c2",
  doc: "#9fb0f9",
  comment: "#7682b8",
  string: "#f3f89a",
  number: "#a089d7",
  attr: "#95f38b",
  self: "#c994b1",
  selection: "#44475a",
  /** lines an answer led to: #1f4468 over the background, and lighter over what the reader has selected */
  shown: "rgba(12, 116, 199, 0.35)",
  searchMatch: "#5b5f2c",
  searchMatchSelected: "#8a8f3a",
  indentGuide: "#373847",
  activeFile: "#3a3c4e",
};

/** Tag → colour, shared by the code and the minimap. */
export const highlightSpec: { tag: Tag | Tag[]; color: string }[] = [
  { tag: [t.keyword, t.controlKeyword, t.moduleKeyword, t.definitionKeyword, t.operatorKeyword, t.modifier, t.bool, t.null], color: colors.keyword },
  { tag: [t.self], color: colors.self },
  { tag: [t.string, t.special(t.string), t.character], color: colors.string },
  { tag: [t.escape, t.regexp], color: colors.keyword },
  { tag: [t.number, t.integer, t.float], color: colors.number },
  { tag: [t.comment, t.lineComment, t.blockComment], color: colors.comment },
  { tag: [t.docComment], color: colors.doc },
  { tag: [t.meta, t.annotation, t.attributeName], color: colors.attr },
  { tag: [t.invalid], color: "#ff5555" },
];

export const highlight = HighlightStyle.define(highlightSpec);

export const editorTheme = EditorView.theme(
  {
    "&": {
      height: "100%",
      color: colors.fg,
      backgroundColor: colors.bg,
      "--indent-guide": colors.indentGuide,
      "--line-pad-left": "6px",
    },
    "&.cm-focused": { outline: "none" },
    ".cm-scroller": {
      fontFamily: "var(--code-font-family)",
      fontSize: "var(--code-font-size)",
      lineHeight: "var(--code-line-height)",
      WebkitFontSmoothing: "var(--code-smoothing)",
      fontVariantLigatures: "var(--code-ligatures)",
      fontKerning: "none",
      letterSpacing: "normal",
    },
    ".cm-content": { caretColor: "transparent", padding: "8px 0 24px" },
    ".cm-line": { padding: "0 16px 0 var(--line-pad-left)" },
    ".cm-indent-guides": { backgroundSize: "1px 100%", backgroundRepeat: "no-repeat" },
    ".cm-gutters": { backgroundColor: colors.bg, color: colors.gutter, border: "none" },
    ".cm-lineNumbers .cm-gutterElement": { padding: "0 8px 0 16px", minWidth: "3ch" },
    ".cm-foldGutter .cm-gutterElement": { padding: "0 4px", cursor: "pointer", color: "#6b6d82" },
    ".cm-foldPlaceholder": { backgroundColor: "#3a3c4e", border: "none", color: colors.gutter, padding: "0 4px" },
    ".cm-content ::selection, .cm-line::selection": { backgroundColor: colors.selection },
    ".cm-searchMatch": { backgroundColor: colors.searchMatch, outline: "none" },
    ".cm-searchMatch.cm-searchMatch-selected": { backgroundColor: colors.searchMatchSelected },
    ".cm-doc-comment, .cm-doc-comment *": { color: `${colors.doc} !important` },
    ".cm-panels": { backgroundColor: "#21222c", color: colors.fg },
    ".cm-panels.cm-panels-top": { borderBottom: "1px solid #191a21" },
    ".cm-search": { fontFamily: "-apple-system, sans-serif", fontSize: "13px" },
    ".cm-search input, .cm-search button": { fontSize: "13px" },
    ".cm-textfield": { backgroundColor: "#191a21", color: colors.fg, border: "1px solid #44475a", borderRadius: "3px" },
    ".cm-button": { backgroundImage: "none", backgroundColor: "#343746", color: colors.fg, border: "1px solid #44475a", borderRadius: "3px" },
    ".cm-specialChar": { color: "#ff79c6" },
    // the place a jump landed on: background only, so metrics stay
    ".cm-target": { backgroundColor: "#44475a", borderRadius: "2px" },
    ".cm-target.cm-target-only": { backgroundColor: colors.shown, borderRadius: "0" },
    ".cm-picked": { backgroundColor: colors.selection },
    "&.cm-nav-hover .cm-content": { cursor: "pointer" },
  },
  { dark: true },
);

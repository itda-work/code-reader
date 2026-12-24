// The keys of the shell: tabs, the side pane, recent files, going to a line, the
// size of the letters, the settings, errors, the box with type and docs, the
// places of an answer. The menu 보기 (main.go) names the same keys; a key the page
// takes (preventDefault) does not reach the menu.
//
// Keys are known by their place on the keyboard (e.code): with a Korean layout
// e.key is a Hangul letter. Only + = - are looked for by e.key too, because
// their place differs between keyboards.
import type { MenuCommand } from "./bridge/types";

/** What the menu can ask, and three more that only a key asks. */
export type ShellCommand = MenuCommand | "definitionSide" | "focusMain" | "focusSide";

export function shellCommand(e: KeyboardEvent): ShellCommand | null {
  const mods = `${e.ctrlKey ? "C" : ""}${e.altKey ? "A" : ""}${e.shiftKey ? "S" : ""}${e.metaKey ? "M" : ""}`;
  switch (mods) {
    case "M":
      switch (e.code) {
        case "KeyW": return "closeTab";
        case "KeyE": return "recent";
        case "KeyL": return "goto";
        case "Comma": return "settings";
        case "Backslash": return "side";
        case "Digit6": return "problems";
        case "NumpadAdd": return "bigger";
        case "NumpadSubtract": return "smaller";
      }
      return size(e);
    case "SM":
      if (e.code === "BracketLeft") return "prevTab";
      if (e.code === "BracketRight") return "nextTab";
      return size(e);
    case "AM":
      if (e.code === "KeyG") return "goto";
      if (e.code === "ArrowLeft") return "focusMain";
      if (e.code === "ArrowRight") return "focusSide";
      if (e.code === "KeyJ") return "nextPlace";
      if (e.code === "KeyK") return "prevPlace";
      return null;
    case "C":
      if (e.code === "Tab") return "nextTab";
      if (e.code === "Digit0" || e.code === "Numpad0") return "resetSize";
      if (e.code === "KeyJ") return "hover";
      return null;
    case "CS":
      return e.code === "Tab" ? "prevTab" : null;
    case "CA":
      return e.code === "KeyB" ? "definitionSide" : null;
    case "":
      return e.code === "F1" ? "hover" : e.code === "F2" ? "nextProblem" : null;
    case "S":
      return e.code === "F2" ? "prevProblem" : null;
  }
  return null;
}

/** ⌘+ is ⌘= on most keyboards, with ⇧ or without. */
function size(e: KeyboardEvent): ShellCommand | null {
  if (e.code === "Equal" || e.key === "=" || e.key === "+") return "bigger";
  if (e.code === "Minus" || e.key === "-" || e.key === "_") return "smaller";
  return null;
}

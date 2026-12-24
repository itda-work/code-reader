import { expect, test } from "vitest";
import { shellCommand, type ShellCommand } from "./keys";

/** "cmd+shift+KeyW" as the web view reports it; key is what the layout makes of it. */
function press(spec: string, key = "ㅁ"): ShellCommand | null {
  const parts = spec.split("+");
  const code = parts.pop()!;
  return shellCommand({ code, key, metaKey: parts.includes("cmd"), shiftKey: parts.includes("shift"), altKey: parts.includes("alt"), ctrlKey: parts.includes("ctrl") } as KeyboardEvent);
}

const keys: Record<string, ShellCommand> = {
  "cmd+KeyW": "closeTab", "cmd+shift+BracketLeft": "prevTab", "cmd+shift+BracketRight": "nextTab", "ctrl+Tab": "nextTab", "ctrl+shift+Tab": "prevTab",
  "cmd+KeyE": "recent", "cmd+KeyL": "goto", "cmd+alt+KeyG": "goto", "cmd+Comma": "settings", "cmd+Backslash": "side",
  "cmd+Equal": "bigger", "cmd+shift+Equal": "bigger", "cmd+NumpadAdd": "bigger", "cmd+Minus": "smaller", "cmd+NumpadSubtract": "smaller", "ctrl+Digit0": "resetSize",
  "ctrl+alt+KeyB": "definitionSide", "cmd+alt+ArrowLeft": "focusMain", "cmd+alt+ArrowRight": "focusSide",
  F1: "hover", "ctrl+KeyJ": "hover", F2: "nextProblem", "shift+F2": "prevProblem", "cmd+Digit6": "problems",
  "cmd+alt+KeyJ": "nextPlace", "cmd+alt+KeyK": "prevPlace",
};

test("every key by its place, whatever letter the layout gives", () => {
  for (const [k, want] of Object.entries(keys)) expect(press(k), k).toBe(want);
});

test("plus and minus by their letter too, where they are elsewhere", () => {
  expect(press("cmd+shift+Digit1", "+")).toBe("bigger");
  expect(press("cmd+Slash", "-")).toBe("smaller");
});

test("the keys there were before stay with what they did", () => {
  for (const k of ["cmd+BracketLeft", "cmd+BracketRight", "cmd+KeyP", "cmd+Digit1", "cmd+Digit0", "cmd+shift+Digit0", "cmd+alt+Digit0", "cmd+KeyB", "cmd+alt+KeyB",
    "ctrl+KeyH", "ctrl+alt+KeyH", "ctrl+alt+KeyM", "ctrl+alt+KeyC", "alt+Space", "alt+Enter", "cmd+KeyF", "cmd+KeyG", "cmd+shift+KeyG", "cmd+alt+BracketLeft",
    "ctrl+alt+BracketLeft", "cmd+alt+ArrowDown", "F7", "alt+F7", "F3", "cmd+F12", "cmd+KeyQ", "cmd+KeyC", "Tab", "shift+Tab", "alt+Tab", "KeyW", "Digit6", "Equal"])
    expect(press(k), k).toBeNull();
});

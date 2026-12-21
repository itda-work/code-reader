import { describe, expect, it } from "vitest";
import { bars, boxRect, dragTo, lineAtY, mapOffset, MAX_COLS, ROW, rowsShown } from "./minimap";
import { hangingIndent, hasLineOver, isProseFile } from "./prose";

describe("prose files", () => {
  it("wraps prose and not code", () => {
    for (const p of ["README.md", "docs/guide.markdown", "notes.txt", "a/b.rst", "manual.adoc", "README", "LICENSE", "CHANGELOG", "LICENSE-MIT", "sub/COPYING"])
      expect(isProseFile(p), p).toBe(true);
    for (const p of ["main.rs", "app.py", "Makefile", "Dockerfile", "README.rs", "license.py", "src/readme_test.go", ".gitignore", "data.json"])
      expect(isProseFile(p), p).toBe(false);
  });
  it("hangs list items and quotes after their bullet", () => {
    expect(hangingIndent("- item text")).toBe(2);
    expect(hangingIndent("  * nested")).toBe(4);
    expect(hangingIndent("12. twelfth")).toBe(4);
    expect(hangingIndent("3) third")).toBe(3);
    expect(hangingIndent("> quoted")).toBe(2);
    expect(hangingIndent("> > deeper")).toBe(4);
    expect(hangingIndent("\t- tab")).toBe(6);
    expect(hangingIndent("plain paragraph")).toBe(0);
    expect(hangingIndent("-not a bullet")).toBe(0);
    expect(hangingIndent("- ")).toBe(0);
    expect(hangingIndent("    indented code")).toBe(0);
  });
});

describe("minimap arithmetic", () => {
  it("does not scroll the map while every row fits", () => {
    expect(mapOffset({ lines: 100, mapH: 600, scrollTop: 500, scrollMax: 1700 })).toBe(0);
  });
  it("scrolls the map in proportion to the code", () => {
    const g = { lines: 10000, mapH: 600, scrollTop: 0, scrollMax: 230000 };
    expect(mapOffset(g)).toBe(0);
    expect(mapOffset({ ...g, scrollTop: 230000 })).toBe(10000 * ROW - 600);
    expect(mapOffset({ ...g, scrollTop: 115000 })).toBe((10000 * ROW - 600) / 2);
  });
  it("places the box over the lines on screen", () => {
    expect(boxRect(1, 30, 0)).toEqual({ top: 0, height: 30 * ROW });
    expect(boxRect(101, 130, 50)).toEqual({ top: 100 * ROW - 50, height: 30 * ROW });
  });
  it("finds the line under a point, clamped", () => {
    expect(lineAtY(0, 0, 50)).toBe(1);
    expect(lineAtY(ROW * 10 + 1, 0, 50)).toBe(11);
    expect(lineAtY(5, ROW * 20, 50)).toBe(23);
    expect(lineAtY(10000, 0, 50)).toBe(50);
  });
  it("drags the box: its full travel is the code's full scroll", () => {
    const g = { lines: 10000, mapH: 600, scrollTop: 0, scrollMax: 230000 };
    const boxH = 30 * ROW;
    expect(dragTo(0, 600 - boxH, g, boxH)).toBe(230000);
    expect(dragTo(0, (600 - boxH) / 2, g, boxH)).toBe(115000);
    expect(dragTo(1000, -5000, g, boxH)).toBe(0);
    // few lines: the box travels over the rows only
    const small = { lines: 100, mapH: 600, scrollTop: 0, scrollMax: 1610 };
    expect(dragTo(0, 100 * ROW - boxH, small, boxH)).toBe(1610);
  });
  it("draws only the rows the map shows", () => {
    expect(rowsShown(0, 600, 10000)).toEqual({ first: 1, last: 300 });
    expect(rowsShown(1000, 600, 10000)).toEqual({ first: 501, last: 800 });
    expect(rowsShown(0, 600, 40)).toEqual({ first: 1, last: 40 });
  });
  it("turns a line into coloured bars of cells", () => {
    const text = "    let x = \"한글\";";
    const b = bars(text, [{ from: 4, to: 7, color: "k" }, { from: 12, to: 16, color: "s" }], "f");
    expect(b).toEqual([
      { col: 4, len: 3, color: "k" },
      { col: 8, len: 1, color: "f" },
      { col: 10, len: 1, color: "f" },
      { col: 12, len: 6, color: "s" }, // the quotes and two wide letters
      { col: 18, len: 1, color: "f" },
    ]);
    expect(bars("\tx", [], "f", 4)).toEqual([{ col: 4, len: 1, color: "f" }]);
    const long = bars("x".repeat(500), [], "f");
    expect(long).toEqual([{ col: 0, len: MAX_COLS, color: "f" }]);
  });
});

describe("hasLineOver", () => {
  it("finds a line longer than the limit, first, middle or last", () => {
    const long = "가".repeat(11);
    expect(hasLineOver("a\nb\n", 10)).toBe(false);
    expect(hasLineOver(long, 10)).toBe(true);
    expect(hasLineOver(`a\n${long}\nb`, 10)).toBe(true);
    expect(hasLineOver(`a\nb\n${long}`, 10)).toBe(true);
    expect(hasLineOver("0123456789\n0123456789", 10)).toBe(false);
    expect(hasLineOver("", 10)).toBe(false);
  });
});

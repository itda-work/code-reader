import { describe, expect, it } from "vitest";
import { authorText, lineEnds } from "./overlays";

describe("line ends with authors", () => {
  it("adds the author to what is on the line, and alone where nothing is", () => {
    const e = lineEnds(new Map([["3:4", 2]]), [{ line: 3, col: 9, label: "u8" }], undefined, [
      { line: 3, col: 4, name: "Ann", commit: "0123abcd", date: "2026-01-02", subject: "first" },
      { line: 7, col: 0, uncommitted: true },
    ]);
    expect(e.get(3)).toEqual({ types: ["u8"], uses: { count: 2, col: 4 }, author: { text: "Ann", title: "0123abcd · 2026-01-02 · first", col: 4 } });
    expect(e.get(7)!.author!.text).toBe("커밋 안 됨");
    expect(e.get(7)!.uses).toBeUndefined();
  });

  it("carries why a count can be short, only where it can", () => {
    const e = lineEnds(new Map([["3:4", 2], ["5:0", 1]]), [], undefined, [], new Map([["3:4", "까닭"]]));
    expect(e.get(3)!.uses).toEqual({ count: 2, col: 4, short: "까닭" });
    expect(e.get(5)!.uses).toEqual({ count: 1, col: 0 });
  });

  it("shows the first declaration's author when a line has two", () => {
    const e = lineEnds(new Map(), [], undefined, [{ line: 1, col: 20, name: "B" }, { line: 1, col: 4, name: "A" }]);
    expect(e.get(1)!.author!.text).toBe("A");
  });

  it("leaves markup as the text it is", () => {
    expect(authorText({ line: 1, col: 0, name: "<img src=x onerror=…" }).text).toBe("<img src=x onerror=…");
  });
});

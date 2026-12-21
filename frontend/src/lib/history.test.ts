import { describe, expect, it } from "vitest";
import { History } from "./history";

describe("History", () => {
  it("goes back and forward remembering the reading line", () => {
    const h = new History();
    h.visit({ path: "a.rs", line: 1 });
    h.visit({ path: "b.rs", line: 1 }, 40); // left a.rs at line 40
    h.visit({ path: "c.rs", line: 10 }, 7);
    expect(h.back(12)).toEqual({ path: "b.rs", line: 7 });
    expect(h.back()).toEqual({ path: "a.rs", line: 40 });
    expect(h.back()).toBeNull();
    expect(h.forward(41)).toEqual({ path: "b.rs", line: 7 });
    expect(h.forward()).toEqual({ path: "c.rs", line: 12 });
    expect(h.forward()).toBeNull();
    expect(h.back()).toEqual({ path: "b.rs", line: 7 });
    expect(h.back()).toEqual({ path: "a.rs", line: 41 });
  });

  it("drops forward entries on a new visit", () => {
    const h = new History();
    h.visit({ path: "a", line: 1 });
    h.visit({ path: "b", line: 1 });
    h.visit({ path: "c", line: 1 });
    h.back();
    h.back();
    h.visit({ path: "d", line: 5 });
    expect(h.canForward).toBe(false);
    expect(h.back()).toEqual({ path: "a", line: 1 });
  });

  it("reopening the current file only moves the line", () => {
    const h = new History();
    h.visit({ path: "a", line: 1 });
    h.visit({ path: "a", line: 30 });
    expect(h.canBack).toBe(false);
    expect(h.current).toEqual({ path: "a", line: 30 });
  });

  it("is bounded", () => {
    const h = new History(3);
    for (const p of ["a", "b", "c", "d"]) h.visit({ path: p, line: 1 });
    expect(h.back()?.path).toBe("c");
    expect(h.back()?.path).toBe("b");
    expect(h.back()).toBeNull();
  });
});

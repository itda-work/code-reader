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

  it("a jump in the same file is its own entry", () => {
    const h = new History();
    h.visit({ path: "a.rs", line: 1 });
    h.jump({ path: "a.rs", line: 40, target: 46 }, 90);
    expect(h.canBack).toBe(true);
    expect(h.back(40)).toEqual({ path: "a.rs", line: 90 });
    expect(h.forward()).toEqual({ path: "a.rs", line: 40, target: 46 });
    h.jump({ path: "a.rs", line: 40, target: 46 }, 40);
    expect(h.canForward).toBe(false);
    expect(h.back()).toEqual({ path: "a.rs", line: 90 });
  });

  it("a jump in a short file (top line unchanged) is still recorded", () => {
    const h = new History();
    h.visit({ path: "a.rs", line: 1 });
    h.jump({ path: "a.rs", line: 1, target: 4 }, 1);
    expect(h.canBack).toBe(true);
  });

  it("is bounded", () => {
    const h = new History(3);
    for (const p of ["a", "b", "c", "d"]) h.visit({ path: p, line: 1 });
    expect(h.back()?.path).toBe("c");
    expect(h.back()?.path).toBe("b");
    expect(h.back()).toBeNull();
  });

  it("takes out places that cannot be gone to, wherever one is", () => {
    const out = (p: string) => p.startsWith("/");
    const at = (steps: string[], back: number) => {
      const h = new History();
      steps.forEach((path, i) => h.visit({ path, line: i + 1 }));
      for (let i = 0; i < back; i++) h.back();
      h.drop(out);
      return [h.current?.path ?? null, h.canBack, h.canForward];
    };
    expect(at(["a", "b", "/x"], 0)).toEqual(["b", true, false]);
    expect(at(["a", "/x", "b"], 1)).toEqual(["a", false, true]);
    expect(at(["/x", "a", "/y", "b"], 0)).toEqual(["b", true, false]);
    expect(at(["/x", "a"], 1)).toEqual(["a", false, false]); // nothing before it
    expect(at(["/x"], 0)).toEqual([null, false, false]);
    expect(at(["a", "b"], 1)).toEqual(["a", false, true]); // control
  });
});

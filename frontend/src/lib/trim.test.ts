import { describe, expect, it } from "vitest";
import { codeText, dropEnd, headingText } from "./trim";
import { nameEnds } from "./changewords";

describe("cutting the end of a text", () => {
  it("does what the regexes did", () => {
    const signs = ["a", " ", "\t", "`", "#", "\n", "="];
    let seed = 5;
    for (let i = 0; i < 20_000; i++) {
      let s = "";
      for (let n = i % 9; n; n--) s += signs[(seed = (seed * 48271) % 2147483647) % signs.length];
      expect(dropEnd(s, " \t")).toBe(s.replace(/[ \t]+$/, ""));
      expect(codeText("`" + s + "`")).toBe(("`" + s + "`").replace(/^`+ ?| ?`+$/g, ""));
      expect(headingText(s)).toBe(s.replace(/^#+[ \t]*|[ \t]+#+[ \t]*$/g, "").replace(/\n[=-]+\s*$/, ""));
    }
  });
  it("takes no longer for a long run in the middle", () => {
    const t = performance.now();
    for (const c of [" ", "`", "#"]) for (const f of [codeText, headingText]) f("a" + c.repeat(300_000) + "b");
    expect(performance.now() - t).toBeLessThan(500);
  });
});

describe("the end of a name that must stay", () => {
  it("is its last signs, never parted from what is put on them", () => {
    expect(nameEnds("fn fill")).toEqual(["", "fn fill"]);
    expect(nameEnds("calculate_opening_balance.rs")).toEqual(["calculate_openin", "g_balance.rs"]);
    // two that end alike keep what tells them apart, if it is near the end
    expect(nameEnds("calculate_opening_balance.rs", ["calculate_closing_balance.rs"])).toEqual(["calculate_", "opening_balance.rs"]);
    expect(nameEnds("the_opening_window_of_closing", ["the_closing_window_of_closing"])[1]).toBe("w_of_closing");
    const s = "가나다라마바사아자차카타파하".normalize("NFD"), [a, b] = nameEnds(s);
    expect([a + b, a.normalize("NFC") + b.normalize("NFC")]).toEqual([s, s.normalize("NFC")]);
  });
});

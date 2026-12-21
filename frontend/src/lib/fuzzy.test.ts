import { describe, expect, it } from "vitest";
import { prepare, rank, score } from "./fuzzy";

const order = (q: string, paths: string[]) => rank(q, paths.map(prepare)).map((m) => m.path);

describe("fuzzy ranking", () => {
  it("prefers the file name", () => {
    expect(order("main", ["maintenance/notes.rs", "src/domain/aimin.rs", "src/main.rs"])[0]).toBe("src/main.rs");
  });
  it("prefers an exact file name over a folder match", () => {
    expect(order("lib", ["src/library/mod.rs", "src/lib.rs"])).toEqual(["src/lib.rs", "src/library/mod.rs"]);
  });
  it("rewards word starts (initials)", () => {
    expect(order("fmr", ["src/formatter.rs", "src/file_manager.rs"])[0]).toBe("src/file_manager.rs");
  });
  it("rewards camel case humps", () => {
    expect(order("qo", ["src/quota.ts", "src/QuickOpen.svelte"])[0]).toBe("src/QuickOpen.svelte");
  });
  it("uses folder segments when the query has a slash", () => {
    expect(order("py/app", ["app/py.rs", "py/app.py"])[0]).toBe("py/app.py");
  });
  it("prefers consecutive runs", () => {
    expect(order("parse", ["p/a/r/s/e.rs", "src/parser.rs"])[0]).toBe("src/parser.rs");
  });
  it("breaks ties by length", () => {
    expect(order("mod", ["a/b/mod.rs", "a/mod.rs"])).toEqual(["a/mod.rs", "a/b/mod.rs"]);
  });
  it("matches Hangul names", () => {
    expect(order("설명", ["docs/guide.md", "한글 폴더/설명.md"])).toEqual(["한글 폴더/설명.md"]);
  });
  it("matches decomposed (NFD) Hangul names with a composed query and opens the original path", () => {
    const nfd = "한글 폴더/설명.md".normalize("NFD");
    const m = rank("설명", [prepare(nfd)]);
    expect(m.map((x) => x.path)).toEqual([nfd]);
    expect(m[0].text).toBe("한글 폴더/설명.md");
  });
  it("ignores case and spaces in the query", () => {
    expect(order("SRC Main", ["src/main.rs"])).toEqual(["src/main.rs"]);
  });
  it("rejects non-matches", () => {
    expect(score("xyz", prepare("src/main.rs"))).toBeNull();
    expect(order("zz", ["a.rs", "b.rs"])).toEqual([]);
  });
  it("reports positions of the chosen alignment", () => {
    const m = rank("mr", [prepare("src/main.rs")])[0];
    expect(m.positions).toEqual([4, 9]); // m of main, r of .rs (word start)
  });
  it("returns the first items for an empty query", () => {
    expect(order("", ["a", "b"])).toEqual(["a", "b"]);
  });
  it("ranks 20 000 paths within budget", () => {
    const paths: string[] = [];
    for (let i = 0; i < 20000; i++) paths.push(`crates/pkg_${i % 97}/src/module_${i % 211}/file_${i}.rs`);
    const items = paths.map(prepare);
    for (const q of ["f", "fi", "file", "file_1999", "pkgmod", "crates/pkg_5/src"]) {
      const t0 = performance.now();
      rank(q, items);
      const dt = performance.now() - t0;
      expect(dt, `query ${q}`).toBeLessThan(150); // the 50 ms target is measured in the web view (test 5)
    }
  });
});

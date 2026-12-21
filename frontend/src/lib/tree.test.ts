import { describe, expect, it } from "vitest";
import { ancestors, buildTree, visibleRows } from "./tree";

describe("tree", () => {
  const t = buildTree(["src/main.rs", "README.md", "src/a/b.rs", "한글/파일.py", "Cargo.toml", "src/Lib.rs"]);
  it("puts folders first, then names ignoring case", () => {
    expect(visibleRows(t, new Set()).map((r) => r.node.path)).toEqual(["src", "한글", "Cargo.toml", "README.md"]);
  });
  it("expands open folders", () => {
    const rows = visibleRows(t, new Set(["src", "src/a"]));
    expect(rows.map((r) => `${r.depth}:${r.node.name}`)).toEqual([
      "0:src", "1:a", "2:b.rs", "1:Lib.rs", "1:main.rs", "0:한글", "0:Cargo.toml", "0:README.md",
    ]);
  });
  it("lists ancestors", () => {
    expect(ancestors("a/b/c.rs")).toEqual(["a", "a/b"]);
    expect(ancestors("c.rs")).toEqual([]);
  });
});

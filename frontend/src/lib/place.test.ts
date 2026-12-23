import { expect, test } from "vitest";
import { MAX_FILES, parsePlace, placesOf, Recent, startOf } from "./place";

test("what is typed after a colon", () => {
  expect(parsePlace(":120")).toEqual({ path: "", line: 120, col: null });
  expect(parsePlace(":120:5")).toEqual({ path: "", line: 120, col: 5 });
  expect(parsePlace("core.go:120:5")).toEqual({ path: "core.go", line: 120, col: 5 });
  expect(parsePlace(" internal/core/core.go:7 ")).toEqual({ path: "internal/core/core.go", line: 7, col: null });
  expect(parsePlace("core.go:120:5:")).toEqual({ path: "core.go", line: 120, col: 5 });
  // being typed
  expect(parsePlace(":")).toEqual({ path: "", line: null, col: null });
  expect(parsePlace("core.go:")).toEqual({ path: "core.go", line: null, col: null });
  expect(parsePlace(":12:")).toEqual({ path: "", line: 12, col: null });
  // counted from 1, and no number too large to be one
  expect(parsePlace(":0:0")).toEqual({ path: "", line: 1, col: 1 });
  expect(parsePlace(":" + "9".repeat(400))).toEqual({ path: "", line: 1e9, col: null });
  // no place
  for (const q of ["core.go", "", "a:b.rs", ":x", "std::io", ":1:2:3", "core.go:-1"]) expect(parsePlace(q), q).toBeNull();
});

test("the last seen file is first, with its place", () => {
  const r = new Recent();
  r.put(startOf("a", 3));
  r.put(startOf("b", 5));
  r.visit("a");
  expect(r.files.map((f) => [f.path, f.line])).toEqual([["a", 3], ["b", 5]]);
  r.update(startOf("b", 9)); // left some time ago: it does not come first for it
  expect(r.files.map((f) => [f.path, f.line])).toEqual([["a", 3], ["b", 9]]);
  r.restore([startOf("c"), startOf("a", 100)]);
  expect(r.files.map((f) => [f.path, f.line])).toEqual([["a", 3], ["b", 9], ["c", 1]]);
  for (let i = 0; i < 2 * MAX_FILES; i++) r.visit(`f${i}`);
  expect(r.files.length).toBe(MAX_FILES);
  r.aside("side");
  r.aside("f98"); // known: it keeps its turn
  expect(r.files.slice(0, 4).map((f) => f.path)).toEqual(["f99", "f98", "side", "f97"]); // ⌘E ⏎ goes to the second
  expect(r.files.length).toBe(MAX_FILES);
  r.forget((p) => p !== "f99");
  expect(r.files.map((f) => f.path)).toEqual(["f99"]);
});

test("files outside the folder are not kept", () => {
  const r = new Recent();
  for (const p of ["a.rs", "b.rs", "/lib/std/map.rs"]) r.visit(p);
  const tabs = [{ path: "a.rs", keep: true }, { path: "/lib/std/map.rs", keep: false }, { path: "b.rs", keep: true }];
  const p = placesOf(tabs, "/lib/std/map.rs", "/lib/std/map.rs", r);
  expect(p.tabs.map((t) => t.path)).toEqual(["a.rs", "b.rs"]);
  expect([p.active, p.side]).toEqual(["b.rs", ""]);
  expect(JSON.stringify(p)).not.toContain("/lib/");
  expect(placesOf(tabs, "a.rs", "b.rs", r)).toMatchObject({ active: "a.rs", side: "b.rs" }); // control
  expect(placesOf([], "", "", new Recent())).toEqual({ version: 1, tabs: [], active: "", side: "", files: [] });
});

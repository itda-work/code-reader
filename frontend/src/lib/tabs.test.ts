import { expect, test } from "vitest";
import { MAX_TABS, Tabs } from "./tabs.svelte";

const names = (t: Tabs) => t.list.map((x) => (x.keep ? x.path : `(${x.path})`) + (x.path === t.active ? "*" : "")).join(" ");

test("pressing files in the tree uses one passing tab", () => {
  const t = new Tabs();
  for (const p of ["a", "b", "c"]) t.open(p, "browse");
  expect(names(t)).toBe("(c)*");
});

test("following definitions from a file leaves that file and one passing tab", () => {
  const t = new Tabs();
  t.open("start", "browse");
  for (let i = 0; i < 10; i++) {
    t.leave("jump");
    t.open(`def${i}`, "jump");
  }
  expect(names(t)).toBe("start (def9)*");
});

test("without a jump the file picked in the tree does not stay", () => {
  const t = new Tabs();
  t.open("a", "browse");
  t.leave("browse");
  t.open("b", "browse");
  expect(names(t)).toBe("(b)*");
});

test("a file opened by its name stays, beside the one in front", () => {
  const t = new Tabs();
  t.open("a", "name");
  t.open("b", "name");
  t.open("a", "jump");
  t.open("c", "name");
  expect(names(t)).toBe("a c* b");
  t.open("d", "jump");
  t.open("d", "name");
  expect(names(t)).toBe("a c d* b");
});

test("a tab that is there is gone to, and stays what it was", () => {
  const t = new Tabs();
  t.open("a", "name");
  t.open("b", "jump");
  t.open("a", "browse");
  t.open("b", "browse");
  expect(names(t)).toBe("a (b)*");
  t.keep("b");
  t.open("c", "browse");
  expect(names(t)).toBe("a b (c)*");
});

test("closing goes to the one seen before, and to none after the last", () => {
  const t = new Tabs();
  for (const p of ["a", "b", "c"]) t.open(p, "name");
  t.open("a", "jump");
  expect(t.close("a")).toBe("c");
  expect(t.close("b")).toBe("c"); // another than the one in front
  expect(t.close("c")).toBe("");
  expect(t.close("c")).toBe("");
  expect(t.list).toEqual([]);
});

test("the neighbours go around the ends", () => {
  const t = new Tabs();
  expect(t.beside(1)).toBe("");
  t.open("a", "name");
  expect(t.beside(1)).toBe("");
  t.open("b", "name");
  t.open("c", "name");
  expect([t.beside(1), t.beside(-1)]).toEqual(["a", "b"]);
  expect([t.beside(1, "a"), t.beside(-1, "a")]).toEqual(["b", "c"]); // from the one that is being read, not in front yet
});

test("over the limit the one not seen for longest is closed", () => {
  const t = new Tabs();
  for (let i = 0; i < MAX_TABS; i++) t.open(`f${i}`, "name");
  t.open("f0", "jump");
  t.open("one more", "jump");
  expect(t.list.length).toBe(MAX_TABS);
  expect(t.has("f1")).toBe(false);
  expect(t.has("f0") && t.has("one more")).toBe(true);
});

test("the tabs of the last time come back, before what was opened meanwhile", () => {
  const t = new Tabs();
  t.open("new", "browse");
  t.restore([{ path: "a", keep: true }, { path: "b", keep: false }], ["b", "x", "a"]);
  expect(names(t)).toBe("a b (new)*");
  expect(t.close("new")).toBe("b");

  const u = new Tabs();
  u.restore([{ path: "a", keep: false }, { path: "b", keep: false }], ["b", "a"]);
  expect(names(u)).toBe("(a) b"); // one passing tab at most, whatever is in the file
  u.open("a", "jump");
  u.open("c", "jump");
  expect(names(u)).toBe("(c)* b");
});

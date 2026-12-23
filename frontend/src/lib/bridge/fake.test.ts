import { describe, expect, it } from "vitest";
import { fakeBackend } from "./fake";
import type { Places } from "./types";

// The made-up backend answers the reading questions as the core does, so that
// the screen's own tests can stand on it.
describe("fakeBackend", () => {
  const at = { line: 1, col: 3 };

  it("says nothing complete until a test gives it words", async () => {
    const b = fakeBackend({ "a.rs": "fn a() {}\n" });
    expect((await b.hover("a.rs", 1, 3)).state).toBe("unavailable");
    expect((await b.highlights("a.rs", 1, 3)).state).toBe("unavailable");
    expect(await b.problems("a.rs")).toMatchObject({ state: "missing", file: "none", items: [], checkedAt: 0 });
    b.hovers.set("a.rs:1:3", { text: "fn a()", lang: "rust" });
    b.same.set("a.rs:1:3", { items: [{ start: at, end: { line: 1, col: 4 }, kind: "write" }] });
    b.found.set("a.rs", { state: "done", file: "checked", tool: "cargo check" });
    b.found.set("lang:rust", { state: "running", checkedAt: 5 });
    expect(await b.hover("a.rs", 1, 3)).toMatchObject({ state: "final", text: "fn a()", lang: "rust", start: at });
    expect(await b.highlights("a.rs", 1, 3)).toMatchObject({ state: "final", hash: (await b.readFile("a.rs")).hash });
    expect(await b.problems("a.rs")).toMatchObject({ state: "done", file: "checked", items: [] });
    expect(await b.folderProblems("rust")).toMatchObject({ state: "running", checkedAt: 5 });
    expect((await b.folderProblems("go")).state).toBe("missing");
  });

  it("tells of problems and of the menu until nobody listens", async () => {
    const b = fakeBackend();
    const heard: string[] = [];
    const off = [b.onProblems((m) => heard.push(m.lang)), b.onMenu((c) => heard.push(c))];
    b.problemsMoved("go");
    b.menu("side");
    off.forEach((f) => f());
    b.problemsMoved("rust");
    b.menu("goto");
    await b.checkNow("go");
    expect([heard, b.checks]).toEqual([["go", "side"], ["go"]]);
  });

  it("gives only what an answer named outside, by its whole path", async () => {
    const b = fakeBackend({ "a.rs": "" });
    b.library.set("/lib/x/src/lib.rs", { content: "pub fn x() {}\n", label: "x 1.0.0", rel: "src/lib.rs", lang: "rust" });
    expect(await b.readOutside("/lib/x/src/lib.rs")).toMatchObject({ path: "/lib/x/src/lib.rs", kind: "text", outside: { label: "x 1.0.0", rel: "src/lib.rs" } });
    await expect(b.readOutside("/etc/hosts")).rejects.toThrow("언어 서버의 답에 없는 파일입니다");
    await expect(b.readOutside("a.rs")).rejects.toThrow();
    expect([(await b.readImage("a.rs")).reason, (await b.readImage("b.png")).reason]).toEqual(["notImage", "missing"]);
  });

  it("keeps the places of the open folder, without files that are gone", async () => {
    const b = fakeBackend({ "a.rs": "", "b.rs": "" });
    const p: Places = {
      version: 1, tabs: [{ path: "a.rs", keep: true }, { path: "b.rs", keep: false }], active: "b.rs", side: "a.rs",
      files: [{ path: "b.rs", line: 4, anchor: [4, 0], head: [4, 2], folds: [], hash: "" }],
    };
    expect((await b.places()).tabs).toEqual([]);
    await b.setPlaces("/other", p);
    expect((await b.places()).tabs).toEqual([]);
    await b.setPlaces("/repo", p);
    expect(await b.places()).toEqual(p);
    b.change("b.rs", null);
    expect(await b.places()).toEqual({ ...p, tabs: [p.tabs[0]], active: "", files: [] });
    await b.openRepo("/other");
    expect([(await b.places()).tabs, (await b.currentRepo())?.path]).toEqual([[], "/other"]);
  });

  it("keeps the settings", async () => {
    const b = fakeBackend();
    expect(await b.screen()).toEqual({ codeSize: 0, reopen: true });
    await b.setCodeSize(20);
    await expect(b.setCodeSize(9)).rejects.toThrow();
    expect(await b.setReopen(false)).toEqual({ codeSize: 20, reopen: false });
    await b.setView({ ...(await b.view()), hover: false });
    expect(await b.view()).toMatchObject({ hover: false, sameName: true, problems: "auto", wrap: true });
    await b.copySettingsPath();
    await b.watchSide("a.rs", "");
    expect([b.copied, b.side]).toEqual([1, "a.rs"]);
  });
});

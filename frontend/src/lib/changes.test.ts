import testPaths from "../../../internal/changes/testdata/testpaths.json";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { Backend, ChangedFile } from "./bridge/types";
import { fakeBackend, sampleNew, sampleOld, type FakeBackend } from "./bridge/fake";
import { Changes, EAGER, rank, type Entry } from "./changes.svelte";
import { linesOf, paneLines, textOf } from "./changeview";
import { splitFile } from "./units";

const settle = async (c: Changes) => {
  for (let i = 0; i < 4000; i++) {
    await new Promise((r) => setTimeout(r, 0));
    const n = c.counts;
    if (!c.scanning && c.set && !n.checking && !c.entries.some((e) => e.loading || (e.eager && e.status === "wait"))) return;
  }
  throw new Error("never settled");
};

let clock = 1e6;
let said: string[] = [];
let unsaid: string[] = [];
let all: Changes[] = [];
beforeEach(() => {
  clock = 1e6;
  said = [];
  unsaid = [];
  all = [];
});
afterEach(() => all.forEach((c) => c.hide()));

function made(b: Backend): Changes {
  const c = new Changes(b, { say: (m) => said.push(m), unsay: (m) => unsaid.push(m), pause: async () => {}, now: () => clock });
  all.push(c);
  return c;
}
async function opened(old: Record<string, string>, now: Record<string, string>, over: (b: FakeBackend) => Partial<Backend> = () => ({})) {
  const b = fakeBackend(now, true, old);
  const c = made(Object.assign(b, over(b)));
  c.show();
  await settle(c);
  return { b, c };
}
/** The list as words: "unread pot.rs fn fill". */
const list = (c: Changes) => c.items.flatMap((i) => (i.t === "row" ? [`${i.shown.state} ${i.entry.path} ${i.shown.row.label}`] : i.t === "file" ? [] : [i.t]));
const row = (c: Changes, label: string) => c.items.find((i) => i.t === "row" && i.shown.row.label === label)!;
const cur = (c: Changes) => (c.current?.t === "row" ? c.current.shown.row.label : c.current?.t ?? null);

const old = { "a.rs": "fn one() {}\n\nfn two() {}\n\nfn three() {}\n" };
const v = (n: number, m = n) => ({ "a.rs": `fn one() { ${n} }\n\nfn two() { ${m} }\n\nfn three() {}\n` });

describe("the list", () => {
  it("lists source, other text, tests, and folds lock files", async () => {
    const { c } = await opened(sampleOld, sampleNew);
    expect([...new Set(c.items.flatMap((i) => (i.t === "file" ? [i.entry.path] : i.t === "fold" ? ["fold"] : [])))])
      .toEqual(["src/brew.py", "src/cup.rs", "src/old.rs", "src/pot.rs", "docs/tea.md", "tests/pot_test.rs", "fold"]);
    expect(list(c).filter((l) => l.includes("pot.rs"))).toEqual([
      "unread src/pot.rs fn fill", "unread src/pot.rs fn pour", "unread src/pot.rs fn is_empty", "unread src/pot.rs fn drain",
    ].sort((x, y) => list(c).indexOf(x) - list(c).indexOf(y)));
    expect(c.counts).toMatchObject({ folded: 1, waiting: 0, unknown: 0, read: 0 });
    expect(c.allRead).toBe(false);
  });
  it("orders by path alone", () => {
    expect(["src/a.rs", "README.md", "tests/a.rs", "src/test_x.py", "ui/a.test.ts", "contest.py"].map(rank)).toEqual([0, 1, 2, 2, 2, 0]);
  });
  it("knows a test by its path as the core does", () => {
    expect(testPaths.length).toBeGreaterThan(20);
    expect(testPaths.filter((x) => (rank(x.path) === 2) !== x.test)).toEqual([]);
  });
  it("is empty without trust and without git, and asks for no text", async () => {
    let asked = 0;
    const { c } = await opened(old, v(1), (b) => ({
      changes: async () => ({ id: 1, scope: "work", state: "untrusted", reason: "", base: "", head: "", ahead: 0, files: [], skipped: 0, notes: [], marksProblem: "" }),
      changeText: (...a) => (asked++, b.changeText(...a)),
    }));
    expect([c.set!.state, c.items.length, c.allRead, asked]).toEqual(["untrusted", 0, false, 0]);
  });
  it("shows a difference no declaration holds as the file's own row", async () => {
    const { c } = await opened({ "b.rs": "fn a() {}\n" }, { "b.rs": "\ufefffn a() {}\n", "empty.rs": "" });
    expect(list(c)).toEqual(["unread b.rs 파일 전체", "unread empty.rs top level"]);
    c.select(c.items[1].id);
    await c.markCurrent();
    await c.markCurrent();
    expect([c.counts.read, c.allRead]).toEqual([2, true]);
  });
  it("does not trust text with bytes that are not UTF-8 to be the same", async () => {
    const { c } = await opened({ "b.rs": "fn a() { \"\ufffd\" }\n" }, { "b.rs": "fn a()  { \"\ufffd\" }\n" });
    // control: taken as it looks, only a blank line differs, so it is folded
    expect(c.counts).toMatchObject({ folded: 1, unread: 0 });
    const f = fakeBackend({ "b.rs": "fn a()  { \"\ufffd\" }\n" }, true, { "b.rs": "fn a() { \"\ufffd\" }\n" });
    const real = f.changeText;
    const d = made(Object.assign(f, { changeText: async (id: number, p: string) => { const s = await real(id, p); return { ...s, old: { ...s.old!, invalidUtf8: true } }; } }));
    d.show();
    await settle(d);
    expect(d.counts).toMatchObject({ folded: 0, unread: 1 });
  });
});

describe("reading", () => {
  it("reads to the end with the one key, and says so", async () => {
    const { c } = await opened(sampleOld, sampleNew);
    const n = c.counts.unread;
    await c.markCurrent(); // nothing chosen: goes to the first
    expect([c.counts.read, c.pane, cur(c)]).toEqual([0, true, "def brew"]);
    for (let i = 0; i < n; i++) await c.markCurrent();
    expect(c.counts).toMatchObject({ unread: 0, read: n });
    expect([c.allRead, said]).toEqual([true, ["모두 읽었습니다"]]);
  });
  it("only shows the row again while the pane is away", async () => {
    const { b, c } = await opened(old, v(1));
    c.select(row(c, "fn one").id);
    c.pane = false;
    await c.markCurrent();
    expect([c.pane, b.marks.size]).toEqual([true, 0]);
    await c.markCurrent();
    expect([b.marks.size, cur(c)]).toEqual([1, "fn two"]);
  });
  it("comes back unread when it changes again; the others stay read", async () => {
    const { b, c } = await opened(old, v(1));
    c.select(row(c, "fn one").id);
    await c.markCurrent();
    await c.markCurrent();
    expect(list(c)).toEqual(["read a.rs fn one", "read a.rs fn two"]);
    b.files.set("a.rs", v(1, 2)["a.rs"]);
    await c.rescan();
    await settle(c);
    expect(list(c)).toEqual(["read a.rs fn one", "again a.rs fn two"]);
    // back to the text that was read, after the other was read: unread again
    c.select(row(c, "fn two").id);
    clock += 1000;
    await c.markCurrent();
    b.files.set("a.rs", v(1)["a.rs"]);
    await c.rescan();
    await settle(c);
    expect(list(c)).toEqual(["read a.rs fn one", "again a.rs fn two"]);
  });
  it("tells what was read and then taken back", async () => {
    const { b, c } = await opened(old, v(1));
    c.select(row(c, "fn one").id);
    await c.markCurrent();
    b.files.set("a.rs", old["a.rs"]);
    await c.rescan();
    await settle(c);
    expect(list(c)).toEqual(["reverted a.rs fn one", "left a.rs fn two"]);
    expect(c.counts.unread).toBe(1);
    clock += 1000;
    c.select(row(c, "fn one").id);
    await since(c);
    await c.markCurrent();
    expect([list(c)[0], c.allRead]).toEqual(["read a.rs fn one", true]);
    c.select(row(c, "fn one").id);
    await c.undo();
    expect([list(c)[0], c.allRead]).toEqual(["reverted a.rs fn one", false]);
  });
  it("takes a mark back to what it was", async () => {
    const { b, c } = await opened(old, v(1));
    const id = row(c, "fn one").id;
    c.select(id);
    await c.undo();
    expect(said.pop()).toBe("이 행에는 되돌릴 표시가 없습니다");
    await c.markCurrent();
    b.files.set("a.rs", v(3, 1)["a.rs"]);
    await c.rescan();
    await settle(c);
    clock += 1000;
    c.select(id);
    await since(c);
    await c.markCurrent();
    expect(list(c)[0]).toBe("read a.rs fn one");
    c.select(id);
    await c.undo();
    expect(list(c)[0]).toBe("again a.rs fn one"); // not "unread": it had been read once
  });
  it("takes back only one of two declarations with one key", async () => {
    const twins = (a: number, b: number) => ({ "a.rs": `#[cfg(unix)]\nfn os() { ${a} }\n#[cfg(windows)]\nfn os() { ${b} }\n` });
    const { c } = await opened(twins(0, 0), twins(1, 2));
    const [one] = c.items.filter((i) => i.t === "row");
    c.select(one.id);
    await c.markCurrent();
    await c.markCurrent();
    expect(c.counts.read).toBe(2);
    c.select(one.id);
    await c.undo();
    expect(list(c).map((l) => l.split(" ")[0])).toEqual(["unread", "read"]);
  });
  it("marks a whole file, and nothing else", async () => {
    const { c } = await opened(sampleOld, sampleNew);
    const e = c.entries.find((x) => x.path === "src/pot.rs")!;
    await c.markFile(e);
    expect(e.rows.map((s) => s.state)).toEqual(e.rows.map(() => "read"));
    expect(c.counts.read).toBe(e.rows.length);
  });
});

describe("F7 and its like", () => {
  it("bring back the unread row the keys are on when its pane is away", async () => {
    const { c } = await opened(old, v(1));
    c.select(row(c, "fn two").id);
    c.pane = false;
    await c.step(1);
    expect([c.pane, cur(c), said]).toEqual([true, "fn two", []]);
    await c.step(1); // control: with the pane there it goes on
    expect(cur(c)).toBe("fn one");
    await c.markCurrent();
    c.pane = false;
    c.select(row(c, "fn one").id, false);
    await c.step(1); // a read one is passed
    expect([c.pane, cur(c)]).toEqual([true, "fn two"]);
  });
  it("say to choose a base when there is none", async () => {
    const { c } = await opened(old, v(1), () => ({
      changes: async () => ({ id: 1, scope: "work", state: "noBase", reason: "x", base: "", head: "", ahead: 0, files: [], skipped: 0, notes: [], marksProblem: "" }),
    }));
    await c.markCurrent();
    expect([said, c.allRead]).toEqual([["기준을 먼저 고르세요"], false]);
  });
});

describe("whole files", () => {
  it("a new file that was read and then deleted says so, also when opened again", async () => {
    const { b, c } = await opened(old, { ...old, "n.rs": "fn n() {}\n\nfn m() {}\n" });
    c.select(row(c, "fn n").id);
    await c.markCurrent();
    b.files.delete("n.rs");
    await c.rescan();
    await settle(c);
    expect([list(c), c.allRead]).toEqual([["gone n.rs fn n", "left n.rs fn m"], false]);
    c.hide();
    c.show();
    await settle(c);
    expect([list(c), c.allRead]).toEqual([["gone n.rs fn n"], false]);
    clock += 1000;
    c.select(row(c, "fn n").id);
    await since(c);
    await c.markCurrent();
    expect([list(c), c.allRead, b.marks.get("n.rs")]).toEqual([["read n.rs fn n"], true, {}]);
  });
  it("one that is too large is one row that says so, and can be read", async () => {
    const big = (n: number) => ({ "a.rs": `fn a() { ${n} }\n` + "// made up\n".repeat(50_000) });
    const { b, c } = await opened(big(1), big(2));
    expect([list(c), c.entries[0].large]).toEqual([["unread a.rs 파일 전체"], "글이 500,000자를 넘어"]);
    c.select(row(c, "파일 전체").id);
    await c.markCurrent();
    expect(c.allRead).toBe(true);
    b.files.set("a.rs", big(3)["a.rs"]);
    await c.rescan();
    await settle(c);
    expect(list(c)).toEqual(["again a.rs 파일 전체"]);
  });
  it("one that did not move keeps what is drawn from it", async () => {
    const { b, c } = await opened({ ...old, "b.rs": "fn b() {}\n" }, { ...v(1), "b.rs": "fn b() { 1 }\n" });
    c.select(row(c, "fn one").id);
    const drawn = () => { const i = c.current!; return i.t === "row" ? [i.entry.sides, i.entry.units, i.shown.row.change] : []; };
    const was = drawn();
    b.files.set("b.rs", "fn b() { 2 }\n");
    await c.rescan();
    await settle(c);
    expect(drawn().every((x, i) => x === was[i])).toBe(true);
  });
});

describe("the disk moves on", () => {
  it("marks nothing when the file changed since it was drawn", async () => {
    const { b, c } = await opened(old, v(1));
    c.select(row(c, "fn one").id);
    b.files.set("a.rs", v(2)["a.rs"]);
    await c.markCurrent();
    expect([said, b.marks.size]).toEqual([["방금 파일이 바뀌어 표시하지 않았습니다"], 0]);
    await settle(c);
    // drawn anew, but a moment ago: the press was meant for the text before
    await c.markCurrent();
    expect(b.marks.size).toBe(0);
    clock += 1000; // control: once it has been there a while, it counts
    await c.markCurrent();
    expect([b.marks.size, cur(c)]).toEqual([1, "fn two"]);
  });
  it("marks all the same when only a scan came between", async () => {
    const { b, c } = await opened(old, v(1));
    c.select(row(c, "fn one").id);
    const scan = c.rescan();
    await c.markCurrent();
    await scan;
    expect([said, b.marks.size]).toEqual([[], 1]);
  });
  it("keeps every row in its place while open, and sorts when opened again", async () => {
    const { b, c } = await opened(old, v(1));
    b.files.set("a.rs", `fn zero() {}\n\n${v(1)["a.rs"].replace("fn two() { 1 }", "fn two() {}")}`);
    b.files.set("0.rs", "fn first() {}\n");
    await c.rescan();
    await settle(c);
    expect(list(c)).toEqual(["unread a.rs fn one", "left a.rs fn two", "unread a.rs fn zero", "arrived", "unread 0.rs fn first"]);
    c.hide();
    c.show();
    await settle(c);
    expect(list(c)).toEqual(["unread 0.rs fn first", "unread a.rs fn zero", "unread a.rs fn one"]);
  });
  it("does not ask git again for files that did not move", async () => {
    let asked: string[] = [];
    const { b, c } = await opened(sampleOld, sampleNew, (b) => {
      const real = b.changeText;
      return { changeText: (id, p) => (asked.push(p), real(id, p)) };
    });
    expect(asked.length).toBe(6); // not the lock file
    asked = [];
    b.files.set("docs/tea.md", "# Tea\n");
    await c.rescan();
    await settle(c);
    expect(asked).toEqual(["docs/tea.md"]);
  });
  it("asks for the change itself when the file cannot be read as text", async () => {
    const { b, c } = await opened(old, v(1));
    b.readFile = async () => { throw new Error("path escapes from parent"); }; // a link that leads out
    b.files.set("a.rs", v(1, 2)["a.rs"]);
    await c.rescan();
    await settle(c);
    expect([c.counts.unknown, c.counts.unread]).toEqual([0, 2]);
  });
  it("follows the core's word, gathered, only while open", async () => {
    let scans = 0;
    const { b, c } = await opened(old, v(1), (b) => {
      const real = b.changes;
      return { changes: (x) => (scans++, real(x)) };
    });
    expect(scans).toBe(1);
    for (let i = 0; i < 5; i++) c.moved();
    await new Promise((r) => setTimeout(r, 200));
    expect(scans).toBe(2);
    c.hide();
    c.moved();
    await new Promise((r) => setTimeout(r, 200));
    expect(scans).toBe(2);
    void b;
  });
  it("keeps the base when the agent commits", async () => {
    const { b, c } = await opened(old, v(1));
    b.commit("work");
    await c.rescan();
    await settle(c);
    expect([c.set!.ahead, list(c)]).toEqual([1, ["unread a.rs fn one", "unread a.rs fn two"]]);
    await c.setBase(c.set!.head); // control: from the new commit nothing differs
    await settle(c);
    expect([c.set!.ahead, list(c), c.allRead]).toEqual([0, [], true]);
  });
});

describe("what is not known is said", () => {
  it("a file that was not split is not marked whole before its rows were seen", async () => {
    const { b, c } = await opened(sampleOld, sampleNew);
    const e = c.entries.find((x) => x.path === "Cargo.lock")!;
    expect(e.status).toBe("wait");
    await c.markFile(e);
    expect([e.status, b.marks.size]).toEqual(["split", 0]);
    await c.markFile(e);
    expect(b.marks.size).toBe(1);
  });
  const many = (n: number) => Object.fromEntries(Array.from({ length: n }, (_, i) => [`f${String(i).padStart(4, "0")}.rs`, `fn f${i}() {}\n`]));
  it("splits the first files by itself and the rest when they are reached", async () => {
    const { c } = await opened({}, many(EAGER + 2));
    expect(c.counts).toMatchObject({ waiting: 2, unread: EAGER });
    expect(c.entries.filter((e) => e.sides).length).toBeLessThanOrEqual(16); // texts are not all kept
    c.select(c.items[c.items.findIndex((i) => i.t === "row" && i.entry.path === `f0${EAGER - 1}.rs`)].id);
    await c.markCurrent();
    expect([cur(c), c.counts.waiting]).toEqual([`fn f${EAGER}`, 1]);
  });
  it("never says all is read with files left out, unknown or unread", async () => {
    const read = async (more: Partial<Awaited<ReturnType<Backend["changes"]>>>, extra: ChangedFile[] = []) => {
      const { c } = await opened(old, v(1), (b) => {
        const real = b.changes;
        return { changes: async (x) => { const s = await real(x); return { ...s, ...more, files: [...s.files, ...extra] }; } };
      });
      await c.markFile(c.entries.find((e: Entry) => e.path === "a.rs")!);
      return c.allRead;
    };
    expect(await read({})).toBe(true); // control
    expect(await read({ skipped: 1 })).toBe(false);
    expect(await read({ marksProblem: "x" })).toBe(false);
    expect(await read({}, [{ path: "big.bin", oldPath: "", kind: "unknown", reason: "변환되는 파일", fold: "" }])).toBe(false);
  });
  it("counts a file it could not read, and tries again", async () => {
    let fail = true;
    const { c } = await opened(old, v(1), (b) => {
      const real = b.changeText;
      return { changeText: async (id, p) => { if (fail) throw new Error("no"); return real(id, p); } };
    });
    expect([c.counts.unknown, c.allRead, c.entries[0].reason]).toEqual([1, false, "no"]);
    fail = false;
    await c.openFile(c.entries[0]);
    expect([c.counts.unknown, cur(c)]).toEqual([0, "fn one"]);
  });
  it("lets go of every text when trust is taken back, also of one on its way", async () => {
    let back: () => void = () => {};
    const { b, c } = await opened(old, v(1));
    const real = b.changeText;
    b.changeText = async (id, p) => { const s = await real(id, p); await new Promise<void>((r) => (back = r)); return s; };
    b.files.set("a.rs", v(5)["a.rs"]);
    await c.rescan();
    await new Promise((r) => setTimeout(r, 5));
    await b.setTrust(false);
    c.trust(false);
    back();
    await settle(c);
    expect([c.set!.state, c.entries.length, c.items.length, c.pane]).toEqual(["untrusted", 0, 0, false]);
  });
});

describe("all is read", () => {
  const words = "모두 읽었습니다";
  const read = async () => {
    const o = await opened(old, v(1));
    await o.c.markCurrent();
    for (let i = 0; i < 3 && !o.c.allRead; i++) await o.c.markCurrent();
    expect([said.at(-1), unsaid]).toEqual([words, []]);
    return o;
  };
  it("is taken back when a file changes, a file comes, a mark goes or the inbox closes, and not by a scan", async () => {
    let { b, c } = await read();
    await c.rescan();
    await settle(c);
    expect(unsaid).toEqual([]);
    b.files.set("a.rs", v(2)["a.rs"]);
    await c.rescan();
    await settle(c);
    expect(unsaid).toEqual([words]);

    ({ b, c } = (unsaid = [], await read()));
    b.files.set("b.rs", "fn b() {}\n");
    await c.rescan();
    expect(unsaid).toEqual([words]);
    await settle(c);

    ({ b, c } = (unsaid = [], await read()));
    c.select(row(c, "fn two").id);
    await c.undo();
    expect(unsaid).toEqual([words]);

    ({ b, c } = (unsaid = [], await read()));
    c.hide();
    expect(unsaid).toEqual([words]);
  });
});

describe("the menu", () => {
  it("stays when trust is told while the first look is out", async () => {
    const b = fakeBackend(v(1), true, old);
    const { changes } = b;
    let answer = () => {};
    const held = new Promise<void>((r) => (answer = r));
    const c = made(Object.assign(b, { changes: async (scope: Parameters<typeof changes>[0]) => (await held, changes(scope)) }));
    c.show();
    const menu = c.openMenu();
    expect([c.menu, c.scanning, c.set]).toEqual([true, true, null]);
    c.trust(true);
    answer();
    await menu;
    await settle(c);
    expect([c.menu, c.set!.state !== "untrusted", c.items.length > 0]).toEqual([true, true, true]);
    c.trust(false); // control: otherwise what is told starts it over
    expect(c.menu).toBe(false);
  });
  it("opens in a folder that is not trusted, is no repository or was not scanned: the kept texts are deleted there", async () => {
    const open = async (b: FakeBackend) => {
      const c = made(b);
      c.show();
      for (let i = 0; i < 100 && c.scanning; i++) await new Promise((r) => setTimeout(r, 0));
      await c.openMenu();
      await until(() => c.sizes !== null);
      const was = c.sizes!.all;
      await c.clearTexts(true);
      return [c.set?.state ?? null, c.menu, c.noCommits, was, c.sizes!.all];
    };
    const kept = (b: FakeBackend) => (b.kept.set("x", "12345"), b);
    const untrusted = kept(fakeBackend(v(1), true, old));
    await untrusted.setTrust(false);
    expect(await open(untrusted)).toEqual(["untrusted", true, "이 폴더를 신뢰하면 커밋을 고를 수 있습니다.", 5, 0]);
    expect(await open(kept(fakeBackend(v(1))))).toEqual(["none", true, "git 저장소가 아니라 커밋이 없습니다.", 5, 0]);
    const no = async () => { throw new Error("no"); };
    expect(await open(Object.assign(kept(fakeBackend(v(1), true, old)), { changes: no, recentCommits: no })))
      .toEqual([null, true, "커밋 목록을 얻지 못했습니다: no", 5, 0]);
  });
});

describe("commits", () => {
  const f = (one: number, two = 0) => ({ "a.rs": `fn one() { ${one} }\n\nfn two() { ${two} }\n` });
  /** The commits: one 1, one 2, two 1. The work tree has more. */
  async function history(over?: (b: FakeBackend) => Partial<Backend>) {
    const b = fakeBackend(f(0), true, f(0));
    for (const [subject, files] of [["one is 1", f(1)], ["one is 2", f(2)], ["two is 1", f(2, 1)]] as const) {
      b.files.set("a.rs", files["a.rs"]);
      b.commit(subject);
    }
    await b.setBase(b.commits[0].row.hash);
    b.files.set("a.rs", f(3, 1)["a.rs"]);
    const c = made(Object.assign(b, over?.(b)));
    c.show();
    await settle(c);
    const go = async (first: number, last = first) => {
      const [from, to] = [Math.min(first, last), Math.max(first, last)];
      const all = b.commits.slice(from, to + 1).map((x) => x.row).reverse();
      await c.readCommits(first > last ? all.reverse() : all);
      await settle(c);
    };
    return { b, c, go };
  }

  it("one, read to its end by the one key, and the way back to the row that was left", async () => {
    const { b, c, go } = await history();
    c.select(row(c, "fn two").id);
    const was = [list(c), c.cursor, c.pane, c.set!.base];
    await go(2);
    expect([list(c), c.cursor, c.pane, b.watching, c.set!.scope]).toEqual([["unread a.rs fn one"], "", false, false, "commits"]);
    await c.markCurrent();
    const e = c.current!;
    expect(e.t === "row" && [textOf(e.entry.sides!, "old"), textOf(e.entry.sides!, "new")]).toEqual([f(1)["a.rs"], f(2)["a.rs"]]);
    expect(c.allRead).toBe(false);
    await c.markCurrent();
    expect([c.allRead, said.pop()]).toEqual([true, "이 커밋을 모두 읽었습니다"]);
    await c.toWork();
    await settle(c);
    expect([list(c), c.cursor, c.pane, c.set!.base]).toEqual(was); // neither read nor another base
    expect([b.watching, b.marks.size, b.commitMarks.size]).toEqual([true, 0, 1]);
    // and the other way: what is read here is not read there
    await c.markFile(c.entries[0]);
    expect(c.allRead).toBe(true);
    await go(1);
    expect(list(c)).toEqual(["unread a.rs fn one"]);
  });
  it("several: the same change is read there, and what they made of it is not", async () => {
    const { c, go } = await history();
    await go(3);
    await c.markFile(c.entries[0]);
    await go(2, 3);
    expect(list(c)).toEqual(["unread a.rs fn one", "read a.rs fn two"]);
    await c.markFile(c.entries[0]);
    await go(1, 3); // from 0 to 2 at once: nobody read that
    expect(list(c)).toEqual(["unread a.rs fn one", "read a.rs fn two"]);
    await go(2);
    expect(list(c)).toEqual(["read a.rs fn one"]);
  });
  it("undo takes the mark of this change alone", async () => {
    const { b, c, go } = await history();
    await go(1);
    await c.markFile(c.entries[0]);
    await go(2);
    c.select(row(c, "fn one").id);
    await c.markCurrent();
    c.select(row(c, "fn one").id);
    await c.undo();
    expect(list(c)).toEqual(["unread a.rs fn one"]);
    await go(1);
    expect(list(c)).toEqual(["read a.rs fn one"]);
    expect(b.commitMarks.get("a.rs")!["fn one"].base).toBe("");
  });
  it("does not follow the disk, and asks for no kept text", async () => {
    let asked = 0;
    const { b, c, go } = await history((b) => { const real = b.commitChanges, text = b.readText; return {
      commitChanges: (x) => (asked++, real(x)), readText: (...a) => (asked += 100, text(...a)),
    }; });
    await go(2);
    b.change("a.rs", f(3)["a.rs"]);
    c.moved();
    await new Promise((r) => setTimeout(r, 200));
    expect([asked, list(c)]).toEqual([1, ["unread a.rs fn one"]]);
    c.hide();
    c.show(); // they are there again, and still nothing is watched
    await settle(c);
    expect([c.range?.n, b.watching, list(c)]).toEqual([1, false, ["unread a.rs fn one"]]);
    await c.toWork();
    await settle(c);
    expect(list(c)).toEqual(["unread a.rs fn one", "left a.rs fn two"]); // seen on the way back
  });
  it("a scan of the work tree that ends late is not put in the commits' place, nor theirs in its", async () => {
    let slow: (() => void)[] = [];
    let hold = false;
    const { c, go } = await history((b) => { const real = b.changes; return { changes: async (x) => { const s = await real(x); if (hold) await new Promise<void>((r) => slow.push(r)); return s; } }; });
    hold = true;
    c.rescan();
    await go(2);
    slow.forEach((r) => r());
    const scopes = new Set<string>(); // it would be put right by the next scan, but not be seen
    for (let i = 0; i < 50; i++) scopes.add((await null, c.set!.scope));
    expect([[...scopes], list(c)]).toEqual([["commits"], ["unread a.rs fn one"]]);
    slow = [];
    const back = c.toWork();
    await new Promise((r) => setTimeout(r, 5));
    hold = false;
    slow.forEach((r) => r());
    await back;
    await settle(c);
    expect([c.set!.scope, c.range, c.counts.unread]).toEqual(["work", null, 2]);
  });
  it("commits that do not follow each other: why, and nothing is called read", async () => {
    const { c, go } = await history();
    await go(3, 1);
    expect([c.set!.state, c.set!.reason, c.allRead, c.items.length]).toEqual(["failed", "고른 커밋들이 이어져 있지 않습니다", false, 0]);
    await c.toWork();
    await settle(c);
    expect(c.counts.unread).toBe(2);
  });
  it("a new base from their menu, a folder that is dropped, and trust taken back all end them", async () => {
    const { b, c, go } = await history();
    await go(1);
    await c.setBase(b.commits[3].row.hash);
    await settle(c);
    expect([c.range, c.set!.scope, list(c), b.watching]).toEqual([null, "work", ["unread a.rs fn one"], true]);
    await go(1);
    c.trust(true); // nothing new: they stay
    expect(c.range).not.toBe(null);
    await b.setTrust(false);
    c.trust(false);
    await settle(c);
    expect([c.range, c.set!.state, c.items.length, b.watching]).toEqual([null, "untrusted", 0, true]);
    c.drop();
    expect([c.range, c.items.length]).toEqual([null, 0]);
  });
  it("sends every commit that was chosen, the newest first", async () => {
    const sent: string[][] = [];
    const { b, c, go } = await history((b) => { const real = b.commitChanges; return { commitChanges: (x) => (sent.push(x), real(x)) }; });
    await go(1, 3);
    expect(sent).toEqual([[3, 2, 1].map((i) => b.commits[i].row.hash)]);
    expect([c.range!.n, c.range!.first, c.range!.last]).toEqual([3, b.commits[1].row, b.commits[3].row]);
  });
  it("shows why commits were refused, also when the call itself fails", async () => {
    const { b, c } = await history(() => ({ commitChanges: async () => { throw new Error("1개는 다른 가지의 것입니다"); } }));
    await c.readCommits([3, 2, 1].map((i) => b.commits[i].row));
    expect([c.error, c.set, c.allRead, c.items.length]).toEqual(["1개는 다른 가지의 것입니다", null, false, 0]);
    await c.toWork();
    await settle(c);
    expect([c.error, c.counts.unread]).toEqual(["", 2]);
  });
  it("the menu opens at the base or at the commit that is read, and knows which were read to their end", async () => {
    const { b, c, go } = await history();
    const open = async () => { const i = await c.openMenu(); c.menu = false; return c.commits![i].subject; };
    expect([await open(), c.done.size]).toEqual(["Pour tea", 0]); // the base, the oldest
    await go(2);
    expect([await open(), c.done.size]).toEqual(["one is 2", 0]);
    await c.markFile(c.entries[0]);
    await open();
    expect([...c.done]).toEqual([b.commits[2].row.hash]);
    await go(1, 3);
    await c.markFile(c.entries[0]);
    expect([await open(), c.done.size]).toEqual(["two is 1", 1]); // several at once were not read one by one
    await go(2);
    c.select(row(c, "fn one").id);
    await c.undo();
    await c.toWork();
    expect(c.done.size).toBe(0);
  });
  it("a mark taken back in one commit may have been another's: none is called read to its end any more", async () => {
    const { b, c, go } = await history();
    for (const one of [1, 2]) (b.files.set("a.rs", f(one, 1)["a.rs"]), b.commit(`one is ${one} again`));
    await go(2);
    await c.markFile(c.entries[0]);
    await go(5); // the same change
    expect([c.allRead, c.done.size]).toEqual([true, 1]);
    c.select(row(c, "fn one").id);
    await c.undo();
    await c.toWork();
    expect(c.done.size).toBe(0);
  });
  it("the menu finds a commit that is not among the first hundred", async () => {
    const { b, c, go } = await history();
    for (let i = 0; i < 120; i++) b.commit("made up");
    await go(2);
    const i = await c.openMenu();
    expect([c.commits![i].subject, c.commits!.length]).toEqual(["one is 2", 124]);
  });
  it("lists more commits when asked", async () => {
    const { b, c } = await history();
    for (let i = 0; i < 120; i++) b.commit("made up");
    await c.setBase(b.commits.at(-1)!.row.hash);
    await c.openMenu();
    expect(c.commits!.length).toBe(100);
    await c.listMore();
    expect(c.commits!.length).toBe(124);
  });
});

/** The current row as the pane draws it. */
const drawn = (c: Changes) => {
  const it = c.current;
  if (it?.t !== "row" || !it.entry.sides) return null;
  const v = c.since?.state === "ok" && !c.fromBase ? c.since.view : null;
  const { row } = it.shown;
  return v ? paneLines(v.change, v.units, v.sides) : paneLines(row.change, row.key ? it.entry.units : null, it.entry.sides);
};
const until = async (is: () => boolean) => {
  for (let i = 0; i < 500 && !is(); i++) await new Promise((r) => setTimeout(r, 0));
  expect(is()).toBe(true);
};
const since = async (c: Changes) => {
  for (let i = 0; i < 200 && (c.since?.state === "wait" || c.current?.entry.loading); i++) await new Promise((r) => setTimeout(r, 0));
  return drawn(c)!.filter((l) => l.kind === "old" || l.kind === "new").map((l) => `${l.kind === "old" ? "-" : "+"}${l.oldNo || l.newNo} ${l.text.trim()}`);
};

describe("since it was read", () => {
  const f = (n: number, top = "") => ({ "a.rs": `${top}fn one() {\n    ${n};\n    same();\n}\n` });
  const to = async (b: FakeBackend, c: Changes, files: Record<string, string>) => {
    for (const [p, t] of Object.entries(files)) b.files.set(p, t);
    await c.rescan();
    await settle(c);
    clock += 1000;
  };
  it("v1 is read, then v2 and v3: from v1; v3 is read, then v4: from v3; taken back: from v1", async () => {
    const { b, c } = await opened(f(0), f(1));
    const id = row(c, "fn one").id;
    c.select(id);
    expect([c.since, await since(c)]).toEqual([null, ["-2 0;", "+2 1;"]]); // never read: no choice
    await c.markCurrent();
    expect(c.since).toBe(null);
    await to(b, c, f(2));
    await to(b, c, f(3, "// more above\n\n"));
    expect(await since(c)).toEqual(["-2 1;", "+4 3;"]); // the old number is the one of the text that was read
    c.turn();
    expect([c.fromBase, await since(c)]).toEqual([true, ["-2 0;", "+4 3;"]]);
    c.turn();
    expect(c.fromBase).toBe(false);
    await c.markCurrent();
    c.select(id);
    await c.undo();
    expect(await since(c)).toEqual(["-2 1;", "+4 3;"]);
    await c.markCurrent();
    c.select(id);
    expect(c.since).toBe(null);
    await to(b, c, f(4, "// more above\n\n"));
    expect(await since(c)).toEqual(["-4 3;", "+4 4;"]);
  });
  it("is chosen for one row, and the next begins since it was read again", async () => {
    const two = (n: number) => ({ "a.rs": `fn one() { ${n} }\n\nfn two() { ${n} }\n` });
    const { b, c } = await opened(two(0), two(1));
    await c.markFile(c.entries[0]);
    await to(b, c, two(2));
    c.select(row(c, "fn one").id);
    await since(c);
    c.turn();
    expect(c.fromBase).toBe(true);
    c.select(row(c, "fn two").id);
    expect([c.fromBase, await since(c)]).toEqual([false, ["-3 fn two() { 1 }", "+3 fn two() { 2 }"]]);
  });
  it("tells what was taken back and what is gone", async () => {
    const { b, c } = await opened(f(0), { "a.rs": f(1)["a.rs"] + "\nfn more() { 7 }\n" });
    await c.markFile(c.entries[0]);
    await to(b, c, f(0));
    c.select(row(c, "fn one").id);
    expect(await since(c)).toEqual(["-2 1;", "+2 0;"]);
    c.select(row(c, "fn more").id);
    expect(await since(c)).toEqual(["-6 fn more() { 7 }"]);
    // the whole file
    b.files.delete("a.rs");
    await to(b, c, {});
    c.select(row(c, "fn more").id);
    expect(await since(c)).toEqual(["-6 fn more() { 7 }"]);
  });
  it("a text without declarations, and one too large to split", async () => {
    const md = (n: number) => ({ "a.md": `one\n${n}\n`, "big.rs": `fn a() { ${n} }\n` + "// made up\n".repeat(50_000) });
    const { b, c } = await opened(md(0), md(1));
    for (const e of c.entries) await c.markFile(e);
    await to(b, c, md(2));
    for (const [path, lines] of [["a.md", ["-2 1", "+2 2"]], ["big.rs", ["-1 fn a() { 1 }", "+1 fn a() { 2 }"]]] as const) {
      c.select(c.items.find((i) => i.t === "row" && i.entry.path === path)!.id);
      expect(await since(c)).toEqual(lines);
    }
  });
  it("without a kept text it says so and shows the change from the base", async () => {
    const { b, c } = await opened(f(0), f(1));
    c.select(row(c, "fn one").id);
    await c.markCurrent();
    await to(b, c, f(2));
    expect(await since(c)).toEqual(["-2 1;", "+2 2;"]);
    await c.openMenu();
    await c.clearTexts(false);
    expect(await since(c)).toEqual(["-2 0;", "+2 2;"]);
    expect([c.since?.state === "no" && c.since.reason, list(c)]).toEqual(["읽은 글의 사본이 남아 있지 않아 읽은 뒤 바뀐 줄을 따로 보일 수 없습니다.", ["again a.rs fn one"]]);
    expect(c.sizes).toEqual({ here: 0, all: 0 });
    c.turn();
    expect([c.fromBase, said.pop()?.includes("사본")]).toEqual([false, true]);
  });
  it("marks nothing while the text that was read is on its way, not by the key and not the whole file", async () => {
    let let_go = () => {};
    const { b, c } = await opened(f(0), f(1), (b) => { const real = b.readText; return {
      readText: async (...a) => { await new Promise<void>((r) => (let_go = r)); return real(...a); },
    }; });
    const id = row(c, "fn one").id;
    c.select(id);
    await c.markCurrent();
    await to(b, c, f(2));
    expect(c.since).toEqual({ state: "wait" });
    await c.markCurrent();
    await c.markFile(c.entries[0]);
    expect([list(c), c.cursor, said.pop()]).toEqual([["again a.rs fn one"], id, "이 파일의 변경을 아직 여는 중입니다. 보인 뒤에 다시 누르세요"]);
    let_go();
    expect(await since(c)).toEqual(["-2 1;", "+2 2;"]);
    await c.markCurrent(); // control
    expect(list(c)).toEqual(["read a.rs fn one"]);
  });
  it("does not wait for a scan to show it", async () => {
    let hold = false, let_go = () => {};
    const { b, c } = await opened(f(0), f(1), (b) => { const real = b.changes; return {
      changes: async (x) => { if (hold) await new Promise<void>((r) => (let_go = r)); return real(x); },
    }; });
    await c.markFile(c.entries[0]);
    await to(b, c, f(2));
    hold = true;
    c.rescan();
    c.select(row(c, "fn one").id);
    await until(() => c.since?.state === "ok");
    expect(c.scanning).toBe(true);
    hold = false;
    let_go();
    await settle(c);
  });
  it("a mark made under another base: from the base, and why", async () => {
    const md = (top: string, end: number) => ({ "a.md": `${top}\n${"same\n".repeat(20)}end ${end}\n` });
    const { b, c } = await opened(md("top old", 0), md("top NEW", 0));
    const [c0] = b.commits;
    b.commit("top");
    await c.setBase(b.commits[1].row.hash);
    await to(b, c, md("top NEW", 1));
    await c.markFile(c.entries[0]);
    await to(b, c, md("top NEW", 2));
    c.select(c.items.find((i) => i.t === "row")!.id);
    expect(await since(c)).toEqual(["-22 end 1", "+22 end 2"]); // control: under its own base
    await c.setBase(c0.row.hash);
    await settle(c);
    const id = c.items.find((i) => i.t === "row")!.id;
    c.select(id);
    expect(await since(c)).toEqual(["-1 top old", "+1 top NEW", "-22 end 0", "+22 end 2"]);
    expect(c.since?.state === "no" && c.since.reason).toContain("다른 기준에서");
    // read here and taken back: it is the mark of the other base again
    await c.markCurrent();
    c.select(id);
    await c.undo();
    expect([list(c), c.since?.state]).toEqual([["again a.md 파일 전체"], "no"]);
  });
  it("a mark that returns after the base moved is the one of the old base", async () => {
    const twins = (a: number, b: number) => ({ "a.py": `def f():\n    return ${a}\n\ndef f():\n    return ${b}\n` });
    const { b, c } = await opened(twins(0, 0), twins(1, 1));
    const rows = () => c.items.filter((i) => i.t === "row").map((i) => i.id);
    for (const i of [0, 1]) {
      c.select(rows()[i]);
      await c.markCurrent();
    }
    b.commit("later");
    b.files.set("a.py", twins(2, 2)["a.py"]);
    b.commit("later still");
    b.files.set("a.py", twins(1, 1)["a.py"]);
    await c.setBase(b.commits[2].row.hash);
    await settle(c);
    c.select(rows()[1]);
    await c.undo(); // the first of the two stays read, by a mark made under the first commit
    expect(c.entries[0].marks["def f"].base).toBe(b.commits[0].row.hash);
    expect(c.entries[0].marks).toEqual(b.marks.get("a.py"));
    await to(b, c, twins(3, 1));
    c.select(rows()[0]);
    expect(await since(c)).toEqual(["-2 return 2", "+2 return 3"]);
    expect(c.since?.state === "no" && c.since.reason).toContain("다른 기준에서");
  });
  it("without the pane there is nothing to turn, and it says so", async () => {
    const { b, c } = await opened(f(0), f(1));
    await c.markFile(c.entries[0]);
    await to(b, c, f(2));
    c.select(row(c, "fn one").id);
    await since(c);
    c.pane = false;
    c.turn();
    expect([c.fromBase, said.pop()]).toEqual([false, "변경 면이 닫혀 있습니다. ⌘⏎로 연 뒤에 바꿀 수 있습니다"]);
    c.pane = true;
    c.turn();
    expect(c.fromBase).toBe(true);
  });
  it("tells the core which marks are taken back", async () => {
    const sent: boolean[] = [];
    const { c } = await opened(f(0), f(1), (b) => { const real = b.setRead; return { setRead: (i, p, t, u, undo) => (sent.push(undo), real(i, p, t, u, undo)) }; });
    c.select(row(c, "fn one").id);
    await c.markCurrent();
    await c.undo();
    expect([sent, list(c)]).toEqual([[false, true], ["unread a.rs fn one"]]);
  });
  it("asks again when a scan made its question old", async () => {
    let first = true;
    const { b, c } = await opened(f(0), f(1), (b) => { const real = b.readText; return {
      readText: async (id, p, k) => { if (first) { first = false; c2().rescan(); await new Promise((r) => setTimeout(r, 2)); } return real(id, p, k); },
    }; });
    function c2() { return c; }
    c.select(row(c, "fn one").id);
    await c.markCurrent();
    await to(b, c, f(2));
    expect([first, await since(c)]).toEqual([false, ["-2 1;", "+2 2;"]]);
  });
  it("two declarations of one name, read one by one", async () => {
    const twins = (a: number, b: number) => ({ "a.py": `def f():\n    return ${a}\n\ndef f():\n    return ${b}\n` });
    const { b, c } = await opened(twins(0, 0), twins(1, 1));
    const rows = () => c.items.filter((i) => i.t === "row").map((i) => i.id);
    c.select(rows()[0]);
    await c.markCurrent();
    await to(b, c, twins(2, 1)); // the first changes, and nobody reads that
    c.select(rows()[1]);
    await c.markCurrent(); // the text kept now has the first as nobody read it
    await to(b, c, twins(3, 3));
    c.select(rows()[0]);
    expect(await since(c)).toEqual(["-2 return 0", "+2 return 3"]);
    expect(c.since?.state).toBe("no");
    c.select(rows()[1]);
    expect(await since(c)).toEqual(["-5 return 1", "+5 return 3"]);
  });

  it("never starts from a text that was not on screen when it was marked", async () => {
    // the oracle: every declaration that was on screen, whole, when a mark of its key was made
    let rnd = 7;
    const pick = (n: number) => (rnd = (rnd * 48271) % 2147483647) % n;
    const tight = (ls: string[]) => ls.join("").replace(/\s+/g, "");
    let shown = 0, refused = 0, naive = 0;
    for (const py of [true, false]) for (let go = 0; go < 12; go++) {
      const path = py ? "a.py" : "a.rs";
      const one = (name: string, n: number, gap: string) => (py ? `def ${name}():\n    x = 1\n    return ${n}${gap}\n` : `#[cfg(x${n % 2})]\nfn ${name}() {\n    x();\n    ${n};${gap}\n}\n`);
      type D = [string, number, string];
      let ds: D[] = [["f", 0, ""], ["f", 1, ""], ["g", 2, ""]];
      const text = () => ds.map((d) => one(...d)).join("\n");
      const seen = new Map<string, Set<string>>();
      const { b, c } = await opened({ [path]: text() }, { [path]: text() });
      let n = 10;
      for (let i = 0; i < 25; i++) {
        const at = pick(ds.length || 1);
        switch (pick(6)) {
          case 0: if (ds.length > 1) ds = ds.filter((_, k) => k !== at); break;
          case 1: if (ds.length < 5) ds = [...ds.slice(0, at), [["f", "g"][pick(2)], n++, ""], ...ds.slice(at)]; break;
          case 2: ds = ds.map((d, k): D => (k === at ? [d[0], d[1], d[2] ? "" : "  "] : d)); break;
          case 3: ds = [...ds.slice(at), ...ds.slice(0, at)]; break;
          default: ds = ds.map((d, k): D => (k === at ? [d[0], pick(3) ? n++ : pick(4), d[2]] : d));
        }
        await to(b, c, { [path]: text() });
        for (const it of c.items.filter((x) => x.t === "row")) {
          c.select(it.id);
          await since(c);
          const cur = c.current;
          if (cur?.t !== "row" || !cur.entry.sides) continue;
          const { key } = cur.shown.row;
          if (c.since?.state === "ok") {
            shown++;
            const { change, sides } = c.since.view;
            const old = drawn(c)!.filter((l) => l.oldNo).map((l) => l.text);
            if (change?.old) expect(seen.get(key), `${path} ${go} ${i} ${key}`).toContain(tight(old));
            // nothing it hides: what it calls the same was on screen too, and what it shows is all of now
            expect(tight(drawn(c)!.filter((l) => l.newNo).map((l) => l.text))).toBe(change?.new ? tight(linesOf(textOf(sides, "new")!).slice(change.new.from - 1, change.new.to)) : "");
          } else if (c.since?.state === "no") {
            refused++;
            // control: the kept text's declaration in that place, without a look at the mark
            const kept = await b.readText(c.set!.id, path, key), now = cur.shown.row.change?.new;
            const old = kept && now && splitFile(path, kept, text()).changes.find((x) => x.new?.key === key && x.new.ordinal === now.ordinal)?.old;
            if (old && !seen.get(key)?.has(tight(linesOf(kept).slice(old.from - 1, old.to)))) naive++;
          }
          if (pick(3)) continue;
          const lines = drawn(c)!, before = c.cursor;
          await c.markCurrent();
          const after = c.items.find((x) => x.id === before);
          if (after?.t === "row" && after.shown.state === "read" && cur.shown.row.change?.new)
            seen.set(key, (seen.get(key) ?? new Set()).add(tight(lines.filter((l) => l.newNo).map((l) => l.text))));
        }
      }
      c.hide();
    }
    console.info(`${shown} shown since read, ${refused} refused, ${naive} of these wrong without the rule`);
    expect([shown > 200, refused > 10, naive > 0], `${shown} shown, ${refused} refused, ${naive} wrong without the rule`).toEqual([true, true, true]);
  }, 60_000);
});

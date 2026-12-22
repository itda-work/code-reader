import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { Backend, ChangedFile } from "./bridge/types";
import { fakeBackend, sampleNew, sampleOld, type FakeBackend } from "./bridge/fake";
import { Changes, EAGER, rank, type Entry } from "./changes.svelte";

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
let all: Changes[] = [];
beforeEach(() => {
  clock = 1e6;
  said = [];
  all = [];
});
afterEach(() => all.forEach((c) => c.hide()));

function made(b: Backend): Changes {
  const c = new Changes(b, { say: (m) => said.push(m), pause: async () => {}, now: () => clock });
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
  it("is empty without trust and without git, and asks for no text", async () => {
    let asked = 0;
    const { c } = await opened(old, v(1), (b) => ({
      changes: async () => ({ id: 1, state: "untrusted", reason: "", base: "", head: "", ahead: 0, files: [], skipped: 0, notes: [], marksProblem: "" }),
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
      changes: async () => ({ id: 1, state: "noBase", reason: "x", base: "", head: "", ahead: 0, files: [], skipped: 0, notes: [], marksProblem: "" }),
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

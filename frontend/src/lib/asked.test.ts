import { afterEach, describe, expect, it } from "vitest";
import { Asker } from "./asked.svelte";
import type { AskedReasons, ReasonRow } from "./bridge/types";
import { fakeBackend, type FakeBackend } from "./bridge/fake";
import { Changes } from "./changes.svelte";
import type { Want } from "./reasons.svelte";

const wait = (ms = 0) => new Promise((r) => setTimeout(r, ms));
const until = async (f: () => unknown) => {
  for (let i = 0; i < 3000; i++) {
    if (f()) return;
    await wait();
  }
  throw new Error("never");
};
const still = (c: Changes) => until(() => !c.scanning && c.set && !c.counts.checking && !c.counts.waiting && !c.entries.some((e) => e.loading));
let all: Changes[] = [];
afterEach(() => { all.forEach((c) => c.hide()); all = []; });

/** Each file has a function that changed in a commit with a body, and one that is not committed and has a comment. */
const before = (n: number) => `fn a${n}() {}\n\nfn b${n}() {}\n`;
const after = (n: number) => `fn a${n}() { 1 }\n\nfn b${n}() {}\n`;
const now = (n: number) => `fn a${n}() { 1 }\n\nfn b${n}() {\n    // why ${n}\n    2\n}\n`;
const of = (n: number, f: (i: number) => string, more: Record<string, string> = {}) => ({ ...Object.fromEntries(Array.from({ length: n }, (_, i) => [`src/f${String(i).padStart(2, "0")}.rs`, f(i)])), ...more });

async function made(n: number, more: { old?: Record<string, string>; now?: Record<string, string>; noticed?: boolean; over?: (b: FakeBackend) => void } = {}) {
  const b = fakeBackend(of(n, after, more.now), true, of(n, before, more.old));
  b.commit("One more", ["The pot was empty."]);
  for (let i = 0; i < n; i++) b.change(`src/f${String(i).padStart(2, "0")}.rs`, now(i));
  await b.setBase(b.commits[0].row.hash);
  const noticed = more.noticed ?? true;
  await b.setChatPanel({ open: false, width: 400, noticed: false, reasonsNoticed: noticed });
  const calls: { kind: "ask" | "known" | "stop"; path: string; rows: ReasonRow[] }[] = [];
  const { askReasons, knownReasons } = b;
  b.askReasons = (id, path, token, rows) => (calls.push({ kind: "ask", path, rows }), askReasons(id, path, token, rows));
  b.knownReasons = (id, path, token, rows) => (calls.push({ kind: "known", path, rows }), knownReasons(id, path, token, rows));
  b.stopReasons = async () => void calls.push({ kind: "stop", path: "", rows: [] });
  more.over?.(b);
  const said: string[] = [];
  const c = new Changes(b, { say: (m) => said.push(m), pause: async () => {}, now: () => 1e9 });
  all.push(c);
  let yes = noticed, shown = 0;
  const a = new Asker(b, c, { say: (m) => said.push(m), noticed: () => yes, show: () => shown++, agree: async () => { yes = true; await b.setChatPanel({ ...(await b.chatPanel()), reasonsNoticed: true }); } });
  c.show();
  await still(c);
  const at = (label: string) => c.select(c.items.find((i) => i.t === "row" && i.shown.row.label === label)!.id);
  const asked = () => calls.filter((x) => x.kind === "ask").map((x) => x.path);
  /** the row on screen, as the pane tells of it; by what was sent for it */
  const want = (path: string, name: string): [Want, ReasonRow] => {
    const row = calls.flatMap((x) => (x.path === path ? x.rows : [])).find((r) => r.name === name)!;
    const e = c.entries.find((x) => x.path === path)!;
    return [{ set: c.set!, row: e.shown.find((s) => (s.row.change?.new ?? s.row.change?.old)?.name === name)!.id, path, token: e.token, name, hunks: row.hunks }, row];
  };
  const gloss = () => a.answer?.got.rows[0]?.map((g) => g.gloss || g.state) ?? null;
  return { b, c, a, said, calls, at, asked, want, gloss, shown: () => shown };
}
/** An answer that comes when it is let. */
function gate() {
  let go!: (a: Partial<AskedReasons> | null) => void;
  const p = new Promise<Partial<AskedReasons> | null>((r) => (go = r));
  return { p: p as Promise<Partial<AskedReasons>>, go };
}

describe("a press", () => {
  it("asks nothing before it is seen where it goes, and nothing after a no", async () => {
    const m = await made(2, { noticed: false });
    m.at("fn a0");
    await m.a.press();
    expect([m.a.notice, m.a.on, m.shown(), m.calls]).toEqual([true, false, 0, []]);
    m.a.decline();
    await m.a.agree(); // a late one
    expect([m.a.notice, m.calls]).toEqual([false, []]);
    await m.a.press();
    await m.a.agree();
    expect([m.a.on, m.shown(), m.asked()]).toEqual([true, 1, ["src/f00.rs", "src/f01.rs"]]);
  });
  it("asks once for a file, with its rows, the one it stands on first in line", async () => {
    const m = await made(3);
    m.at("fn b1");
    await m.a.press();
    expect(m.asked()).toEqual(["src/f01.rs", "src/f02.rs", "src/f00.rs"]); // down the list, and from its end to its start
    const [first] = m.calls.filter((x) => x.kind === "ask");
    expect(first.rows.map((r) => [r.name, r.groups.length, r.groups[0].comments])).toEqual([["b1", 1, [{ from: 4, to: 4 }]], ["a1", 1, []]]);
    expect(m.a.run).toBe(null);
  });
  it("asks ten files from where it stands, no known answer again, and more only from further down", async () => {
    const m = await made(13), none = "여기부터 파일 10개에는 더 물을 것이 없습니다";
    m.at("fn a0");
    await m.a.press();
    const ten = Array.from({ length: 10 }, (_, i) => `src/f0${i}.rs`);
    expect([m.b.sent, m.said]).toEqual([ten, []]);
    await m.a.press();
    expect([m.b.sent.length, m.said]).toEqual([10, [none]]);
    m.at("fn b9");
    await m.a.press();
    expect([m.b.sent.slice(10), m.said]).toEqual([["src/f10.rs", "src/f11.rs", "src/f12.rs"], [none]]);
    expect(m.asked().slice(20)).toEqual([...["09", "10", "11", "12"].map((n) => `src/f${n}.rs`), ...ten.slice(0, 6)]);
  });
  it("says that there is no more to ask where the list has fewer than ten", async () => {
    const m = await made(3);
    m.at("fn b2");
    await m.a.press();
    expect([m.b.sent, m.said]).toEqual([["src/f02.rs", "src/f00.rs", "src/f01.rs"], []]);
    await m.a.press();
    expect([m.b.sent.length, m.said]).toEqual([3, ["더 물을 변경이 없습니다"]]);
  });
  it("leaves tests and other text out, but for the row it stands on", async () => {
    const m = await made(1, { old: { "tests/t.rs": "fn t() {}\n", "a.md": "one\n" }, now: { "tests/t.rs": "fn t() { 1 }\n", "a.md": "two\n" } });
    m.at("fn a0");
    await m.a.press();
    expect(m.asked()).toEqual(["src/f00.rs"]);
    m.at("fn t");
    await m.a.press();
    expect([m.asked(), m.b.sent]).toEqual([["src/f00.rs", "tests/t.rs", "src/f00.rs"], ["src/f00.rs", "tests/t.rs"]]);
  });
  it("leaves out what was read, and what changed again after that, but for the row it stands on from the base", async () => {
    const m = await made(2);
    m.at("fn a0");
    await m.c.markCurrent();
    m.at("fn a1");
    await m.c.markCurrent();
    m.b.change("src/f01.rs", now(1).replace("{ 1 }", "{ 3 } // less"));
    await m.c.rescan();
    await still(m.c);
    m.at("fn b0");
    await m.a.press();
    expect(m.calls.filter((x) => x.kind === "ask").map((x) => [x.path, x.rows.map((r) => r.name)])).toEqual([["src/f00.rs", ["b0"]], ["src/f01.rs", ["b1"]]]);
    m.at("fn a1");
    await until(() => m.c.since?.state === "ok");
    await m.a.press();
    expect([m.asked().length, m.said.at(-1)]).toEqual([2, "기준부터(⌥⌘0)에서 물을 수 있습니다"]);
    m.c.turn();
    await m.a.press();
    expect(m.calls.filter((x) => x.kind === "ask").slice(2).map((x) => [x.path, x.rows.map((r) => r.name)])).toEqual([["src/f01.rs", ["a1", "b1"]], ["src/f00.rs", ["b0"]]]);
  });
  it("asks about what was read from another base as about the unread: it opens from the base", async () => {
    const m = await made(2);
    const read = async () => { for (const l of ["fn a0", "fn b0", "fn a1", "fn b1"]) { m.at(l); await m.c.markCurrent(); } };
    const edit = async (v: number) => {
      for (const i of [0, 1]) m.b.change(`src/f0${i}.rs`, `fn a${i}() {\n    // why ${v}\n    ${v}\n}\n\nfn b${i}() {\n    // and ${v}\n    ${v}\n}\n`);
      await m.c.rescan();
      await still(m.c);
    };
    const states = () => m.c.items.flatMap((i) => (i.t === "row" ? [i.shown.state] : []));
    const asks = () => m.calls.filter((x) => x.kind === "ask").map((x) => [x.path, x.rows.map((r) => r.name)]);
    await read();
    m.b.commit("Read");
    await m.c.setBase(m.b.commits.at(-1)!.row.hash);
    await edit(5);
    m.at("fn a0");
    expect([states(), m.c.since?.state]).toEqual([Array(4).fill("again"), "no"]);
    const g = gate();
    m.b.onAsk = (p) => (p === "src/f00.rs" ? g.p : null);
    const done = m.a.press();
    await until(() => asks().length);
    const { entry, shown } = m.c.items.flatMap((i) => (i.t === "row" && i.shown.row.label === "fn b1" ? [i] : []))[0];
    expect(m.a.phase(entry.path, shown.id)).toBe("waiting");
    g.go(null);
    await done;
    expect(asks()).toEqual([["src/f00.rs", ["a0", "b0"]], ["src/f01.rs", ["a1", "b1"]]]);
    // control: read from this base they open as they changed since, and only the one it stands on is asked about
    await read();
    await edit(6);
    m.at("fn a0");
    await until(() => m.c.since?.state === "ok");
    m.c.turn();
    await m.a.press();
    expect([states(), asks().slice(2)]).toEqual([Array(4).fill("again"), [["src/f00.rs", ["a0"]]]]);
  });
  it("asks again about a file that moved, and not where all of it is known", async () => {
    const m = await made(2);
    m.at("fn a0");
    await m.a.press();
    m.b.change("src/f01.rs", "// a line more\n" + now(1));
    await m.c.rescan();
    await still(m.c);
    const { length } = m.b.sent;
    await m.a.press();
    // its first lines are new and are asked about; the others are known to the core, and not sent
    expect(m.b.sent.slice(length)).toEqual(["src/f01.rs"]);
  });
});

describe("what one press is about", () => {
  const asks = (m: Awaited<ReturnType<typeof made>>) => m.calls.filter((x) => x.kind === "ask").map((x) => [x.path, x.rows.map((r) => r.name)]);
  const edit = async (m: Awaited<ReturnType<typeof made>>, files: Record<string, string>) => {
    for (const [p, t] of Object.entries(files)) m.b.change(p, t);
    await m.c.rescan();
    await still(m.c);
  };
  const files = (n: number, f: (i: number) => string) => Object.fromEntries(Array.from({ length: n }, (_, i) => [`src/g${100 + i}.rs`, f(i)]));
  it("asks where another file brought something to pick from, answered before or not", async () => {
    const m = await made(1, { old: { "src/g.rs": "fn g() {}\n" }, now: { "src/g.rs": "fn g() {}\n" } });
    await edit(m, { "src/g.rs": "fn g() { 1 }\n" }); // not committed, no comment, no test
    m.at("fn g");
    await m.a.press();
    await m.a.press();
    expect([m.b.sent, m.said]).toEqual([["src/f00.rs"], ["더 물을 변경이 없습니다"]]);
    await edit(m, { "tests/g.rs": "#[test]\nfn is_one() {\n    g(); a0();\n}\n" });
    await m.a.press();
    expect(m.b.sent.slice(1)).toEqual(["src/g.rs", "src/f00.rs"]);
    // and all is known again, in this list and in the next
    await m.a.press();
    await edit(m, { "a.md": "x\n" });
    await m.a.press();
    expect([m.b.sent.length, m.said.length]).toEqual([3, 3]);
  });
  it("looks nothing up before it asks, however many files have nothing to pick from, and takes ten of them", async () => {
    const m = await made(0, { old: files(140, (i) => `fn g${i}() {}\n`), now: files(140, (i) => `fn g${i}() {}\n`) });
    await edit(m, files(140, (i) => `fn g${i}() { 1 }\n`));
    m.at("fn g0");
    await m.a.press();
    expect([m.calls.map((x) => x.kind), m.b.sent, m.said]).toEqual([Array(10).fill("ask"), [], ["여기부터 파일 10개에는 더 물을 것이 없습니다"]]);
  }, 30_000);
  it("gets past files that are always refused from further down, and does not say that nothing is left", async () => {
    const m = await made(0, { old: files(14, (i) => `fn g${i}() {}\n`), now: files(14, (i) => `fn g${i}() {}\n`) });
    await edit(m, files(14, (i) => `fn g${i}() {\n    // why\n    1\n}\n`));
    m.b.onAsk = (p) => (+p.slice(5, 8) < 112 ? { state: "failed", reason: "UTF-8 글이 아닌 파일은 보내지 않습니다" } : null);
    m.at("fn g0");
    await m.a.press();
    await m.a.press();
    expect([m.asked().length, m.b.sent, m.said]).toEqual([20, [], []]);
    m.at("fn g5");
    await m.a.press();
    expect(m.b.sent).toEqual(["src/g112.rs", "src/g113.rs"]);
  });
  it("asks nothing about functions that only changed places, and reads no more than ten files for it", async () => {
    const two = (i: number) => [`fn g${i}() { 1 }\n`, `fn h${i}() { 2 }\n`], was = files(40, (i) => two(i).join("\n"));
    const m = await made(0, { old: was, now: was });
    await edit(m, files(40, (i) => two(i).reverse().join("\n")));
    const { changeText } = m.b;
    let read = 0;
    m.b.changeText = (...a) => (read++, changeText(...a));
    m.c.select(m.c.items.find((i) => i.t === "row")!.id);
    await m.a.press();
    expect([m.asked(), m.said]).toEqual([[], ["여기부터 파일 10개에는 더 물을 것이 없습니다"]]);
    expect(read).toBeLessThanOrEqual(11); // and the one it stands on
  }, 30_000);
  const many = (name: string, n: number, v: number, why = "") => `fn ${name}() {\n${why}${Array.from({ length: n }, (_, i) => `    let same${i} = 0;\n    let x${i} = ${v};\n`).join("")}}\n`;
  it("says of a row alone that it has too many changes, and asks about the others of its file", async () => {
    const old = many("big", 2001, 1) + "\nfn small() {\n    1\n}\n";
    const m = await made(1, { old: { "src/z.rs": old }, now: { "src/z.rs": old } });
    await edit(m, { "src/z.rs": many("big", 2001, 2) + "\nfn small() {\n    // why\n    2\n}\n" });
    for (const at of ["fn big", "fn small"]) {
      m.at(at);
      await m.a.press();
    }
    expect(asks(m)).toEqual([0, 1].flatMap(() => [["src/z.rs", ["small"]], ["src/f00.rs", ["a0", "b0"]]]));
    const fails = [...(m.a as unknown as { failures: Map<string, (string | null)[]> }).failures].map(([k, v]) => [/"name":"(\w+)"/.exec(k)![1], v[0]]);
    expect([fails, m.said]).toEqual([[["big", "바뀐 곳이 2,000개를 넘습니다"]], []]); // the second press asked nothing, and one row could not be
  }, 30_000);
  it("puts the row it stands on first, and leaves out what is over 2,000 changes with it, not saying that nothing is left", async () => {
    const old = many("one", 1500, 1) + "\n" + many("two", 1500, 1);
    const m = await made(1, { old: { "src/z.rs": old }, now: { "src/z.rs": old } });
    await edit(m, { "src/z.rs": many("one", 1500, 2, "    // why one\n") + "\n" + many("two", 1500, 2, "    // why two\n") });
    const ids = (l: string) => { const i = m.c.items.find((x) => x.t === "row" && x.shown.row.label === l)!; return i.t === "row" ? i.shown.id : ""; };
    const g = gate();
    m.b.onAsk = () => g.p;
    m.at("fn two");
    const done = m.a.press();
    await until(() => m.asked().length);
    expect([m.a.phase("src/z.rs", ids("fn two")), m.a.phase("src/z.rs", ids("fn one"))]).toEqual(["asking", ""]); // it does not say of the other that it is asked
    m.b.onAsk = null;
    g.go(null);
    await done;
    await m.a.press();
    expect([asks(m).filter(([p]) => p === "src/z.rs").map(([, r]) => r), m.said]).toEqual([[["two"], ["two"]], []]);
    m.at("fn one");
    await m.a.press();
    expect(asks(m).filter(([p]) => p === "src/z.rs").at(-1)![1]).toEqual(["one"]);
  }, 30_000);
  it("counts what was asked before the list turned out to be old", async () => {
    const m = await made(1);
    let n = 0;
    m.b.onAsk = () => (n++ ? {} : { state: "old", asked: 2 });
    m.at("fn a0");
    await m.a.press();
    expect([n, m.said]).toEqual([2, []]);
    await m.a.press(); // control
    expect(m.said).toEqual(["더 물을 변경이 없습니다"]);
  });
});

describe("while it asks", () => {
  it("tells which row is asked and which wait, and shows an answer when it is there", async () => {
    const m = await made(3), g = gate();
    m.b.onAsk = (p) => (p === "src/f00.rs" ? g.p : null);
    m.at("fn a0");
    const done = m.a.press();
    await until(() => m.asked().length === 1);
    const id = (l: string) => { const i = m.c.items.find((x) => x.t === "row" && x.shown.row.label === l)!; return i.t === "row" ? i.shown.id : ""; };
    expect([m.a.phase("src/f00.rs", id("fn a0")), m.a.phase("src/f02.rs", id("fn b2")), m.a.phase("src/f02.rs", "other")]).toEqual(["asking", "waiting", ""]);
    expect([m.a.run!.at, m.a.run!.items.length]).toEqual([0, 3]);
    await m.a.look(...m.want("src/f00.rs", "a0"));
    expect(m.gloss()).toEqual(["unasked"]);
    m.b.onAsk = null;
    const [w, r] = m.want("src/f00.rs", "a0");
    const { askReasons } = m.b;
    await askReasons(w.set.id, w.path, w.token, [r]);
    g.go({ rows: [] });
    await done;
    expect(m.gloss()).toEqual(["지어낸 풀이: The pot was empty."]);
  });
  it("tells of a row that is read meanwhile that it is asked still, and asks no more about one that waited", async () => {
    const m = await made(2), g = gate();
    m.b.onAsk = (p) => (p === "src/f00.rs" ? g.p : null);
    m.at("fn a0");
    const id = (l: string) => { const i = m.c.items.find((x) => x.t === "row" && x.shown.row.label === l)!; return i.t === "row" ? i.shown.id : ""; };
    const done = m.a.press();
    await until(() => m.asked().length === 1);
    await m.c.markCurrent();
    m.at("fn a1");
    await m.c.markCurrent();
    expect([m.a.phase("src/f00.rs", id("fn a0")), m.a.phase("src/f01.rs", id("fn a1")), m.a.phase("src/f01.rs", id("fn b1"))]).toEqual(["asking", "", "waiting"]);
    g.go(null);
    await done;
    expect(m.calls.filter((x) => x.kind === "ask").map((x) => x.rows.map((r) => r.name))).toEqual([["a0", "b0"], ["b1"]]);
  });
  it("another press asks nothing more", async () => {
    const m = await made(2), g = gate();
    m.b.onAsk = () => g.p;
    m.at("fn a0");
    const done = m.a.press();
    await until(() => m.asked().length === 1);
    await m.a.press();
    expect(m.asked().length).toBe(1);
    g.go({});
    await done;
  });
  it.each<[string, (m: Awaited<ReturnType<typeof made>>) => unknown]>([
    ["stopped", (m) => m.a.stop()],
    ["the inbox closed", (m) => (m.c.hide(), m.a.moved())],
    ["the inbox closed, before the screen told of it", (m) => m.c.hide()],
    ["commits are read", (m) => m.c.readCommits([m.b.commits[1].row]).then(() => m.a.moved())],
    ["another base", (m) => m.c.setBase(m.b.commits[1].row.hash).then(() => m.a.moved())],
    ["trust taken back, or another folder", (m) => (m.c.drop(), m.a.reset())],
  ])("ends when: %s", async (_, leave) => {
    const m = await made(4), g = gate();
    m.b.onAsk = () => g.p;
    m.at("fn a0");
    const done = m.a.press();
    await until(() => m.asked().length === 1);
    await leave(m);
    g.go({});
    await done;
    await wait(5);
    expect([m.asked().length, m.calls.filter((x) => x.kind === "stop").length, m.a.run]).toEqual([1, 1, null]);
  });
  it("control: left alone it goes on", async () => {
    const m = await made(4);
    m.b.onAsk = () => ({});
    m.at("fn a0");
    await m.a.press();
    expect(m.asked().length).toBe(4);
  });
  it("a new press waits until the stop is through", async () => {
    const m = await made(2), g = gate(), order: string[] = [];
    m.b.onAsk = () => (order.push("ask"), g.p);
    m.b.stopReasons = async () => { await wait(20); order.push("stopped"); };
    m.at("fn a0");
    m.a.press();
    await until(() => order.length === 1);
    m.a.stop();
    const next = m.a.press();
    m.b.onAsk = () => (order.push("ask"), {});
    await next;
    expect(order).toEqual(["ask", "stopped", "ask", "ask"]);
  });
});

describe("what goes wrong", () => {
  const row = (state: "failed" | "none") => [[{ state, from: "" as const, at: "", quote: "", gloss: "", cut: 0, shown: { commits: 0, comments: 0, tests: 0 }, model: "" }]];
  it("goes on after a file that failed, says why under its rows, and asks it again", async () => {
    const m = await made(2);
    m.b.onAsk = (p) => (p === "src/f00.rs" ? { state: "failed", reason: "60초가 지났습니다" } : null);
    m.at("fn a0");
    await m.a.press();
    expect(m.asked()).toEqual(["src/f00.rs", "src/f01.rs"]);
    const [w, r] = m.want("src/f00.rs", "a0");
    expect([m.a.failure(w.path, w.token, r, 0), m.a.failure("src/f01.rs", w.token, r, 0)]).toEqual(["60초가 지났습니다", null]);
    m.b.onAsk = null;
    await m.a.press();
    expect([m.b.sent, m.said, m.a.failure(w.path, w.token, r, 0)]).toEqual([["src/f01.rs", "src/f00.rs"], [], null]);
  });
  it("a group alone can fail", async () => {
    const m = await made(1);
    m.b.onAsk = () => ({ reason: "너무 깁니다", rows: [...row("none"), ...row("failed")] });
    m.at("fn a0");
    await m.a.press();
    const [w, a] = m.want("src/f00.rs", "a0"), [, b] = m.want("src/f00.rs", "b0");
    expect([m.a.failure(w.path, w.token, a, 0), m.a.failure(w.path, w.token, b, 0)]).toEqual([null, "너무 깁니다"]);
  });
  it("a file that failed says why under the groups that did, and leaves the others as they are", async () => {
    const shown = { commits: 1, comments: 0, tests: 0 };
    const none = { state: "none" as const, from: "" as const, at: "", quote: "", gloss: "", cut: 0, shown, model: "" };
    const picked = { ...none, state: "picked" as const, from: "commit" as const, at: "f44a34e", quote: "The pot was empty.", gloss: "It was empty." };
    for (const other of [{ ...none, state: "unasked" as const }, none, picked]) {
      const m = await made(1);
      m.b.onAsk = () => ({ state: "failed", reason: "60초가 지났습니다", rows: [[other], [{ ...none, state: "failed" }]] });
      m.at("fn a0");
      await m.a.press();
      const [w, a] = m.want("src/f00.rs", "a0"), [, b] = m.want("src/f00.rs", "b0");
      expect([other.state, m.a.failure(w.path, w.token, a, 0), m.a.failure(w.path, w.token, b, 0)]).toEqual([other.state, null, "60초가 지났습니다"]);
    }
  });
  it("a refusal, with no rows, is said under every group", async () => {
    const m = await made(1);
    m.b.onAsk = () => Promise.reject(new Error("거절했습니다"));
    m.at("fn a0");
    await m.a.press();
    const [w, a] = m.want("src/f00.rs", "a0"), [, b] = m.want("src/f00.rs", "b0");
    expect([m.a.failure(w.path, w.token, a, 0), m.a.failure(w.path, w.token, b, 0)]).toEqual(["거절했습니다", "거절했습니다"]);
  });
  it("asks no other file when the core says stop", async () => {
    const m = await made(3);
    m.b.onAsk = () => ({ state: "failed", reason: "한도에 닿았습니다", stop: true });
    m.at("fn a0");
    await m.a.press();
    expect([m.asked().length, m.a.run, m.said.at(-1)]).toEqual([1, null, "까닭 찾기를 멈췄습니다: 한도에 닿았습니다"]);
  });
  it("says nothing of a stop without a reason, and asks no other file", async () => {
    const m = await made(3);
    m.b.onAsk = () => ({ state: "ok", reason: "", stop: true }); // as when trust is taken back meanwhile
    m.at("fn a0");
    await m.a.press();
    expect([m.asked().length, m.a.run, m.said]).toEqual([1, null, []]);
  });
  it("looks again when the list is old, and gives up in words", async () => {
    const m = await made(1);
    m.b.onAsk = () => ({ state: "old" });
    m.at("fn a0");
    await m.a.press();
    const [w, r] = m.want("src/f00.rs", "a0");
    expect([m.asked().length, m.a.failure(w.path, w.token, r, 0)]).toEqual([3, "파일이나 목록이 자꾸 바뀌었습니다"]);
  });
  it("the core's own refusal is a reason", async () => {
    const m = await made(1);
    await m.b.setChatPanel({ open: false, width: 400, noticed: true, reasonsNoticed: false });
    m.at("fn a0");
    await m.a.press();
    const [w, r] = m.want("src/f00.rs", "a0");
    expect([m.b.sent, m.a.failure(w.path, w.token, r, 0)]).toEqual([[], "not told where it goes"]);
  });
});

describe("the row on screen", () => {
  it("does not draw a late answer, nor one of another text", async () => {
    const m = await made(2);
    m.at("fn a0");
    await m.a.press();
    const one = m.want("src/f00.rs", "a0"), two = m.want("src/f01.rs", "b1");
    await m.a.look(...one);
    expect(m.gloss()).toEqual(["지어낸 풀이: The pot was empty."]);
    const late = m.a.look(...two);
    expect(m.gloss()).toBe(null); // gone at once
    await m.a.look(null, null);
    await late;
    expect(m.gloss()).toBe(null);
    // the same declaration when it is another one
    m.b.change("src/f00.rs", now(0).replace("{ 1 }", "{ 9 }"));
    await m.c.rescan();
    await still(m.c);
    const [w, r] = m.want("src/f00.rs", "a0");
    await m.a.look(w, r);
    expect(m.gloss()).toEqual(["unasked"]);
    // and back
    m.b.change("src/f00.rs", now(0));
    await m.c.rescan();
    await still(m.c);
    await m.a.look(...m.want("src/f00.rs", "a0"));
    expect(m.gloss()).toEqual(["지어낸 풀이: The pot was empty."]);
  });
  it("asks for what is known only, however often it is looked at", async () => {
    const m = await made(1);
    m.at("fn a0");
    await m.a.press();
    const { length } = m.b.sent, w = m.want("src/f00.rs", "a0");
    for (let i = 0; i < 5; i++) await m.a.look(...w), await m.a.look(null, null);
    expect([m.b.sent.length, m.asked().length]).toEqual([length, 1]);
  });
  it("forgets all with the folder", async () => {
    const m = await made(1);
    m.at("fn a0");
    await m.a.press();
    await m.a.look(...m.want("src/f00.rs", "a0"));
    m.a.reset();
    expect([m.a.on, m.a.answer]).toEqual([false, null]);
  });
});

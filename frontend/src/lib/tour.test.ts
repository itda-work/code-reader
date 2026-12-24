import { beforeAll, beforeEach, describe, expect, it } from "vitest";
import { fakeBackend } from "./bridge/fake";
import type { ChatEvent, CheckedPlace, Question, ToolCall } from "./bridge/types";
import { El, fakeDocument } from "./fakedom";
import type { Landed, Landing } from "./tour.svelte";

let Conversation: typeof import("./chat.svelte").Conversation;
beforeAll(async () => {
  fakeDocument();
  ({ Conversation } = await import("./chat.svelte"));
});

const settle = async () => { for (let i = 0; i < 3; i++) await new Promise((r) => setTimeout(r, 0)); };
const q = (text: string): Question => ({ text, path: "", hash: "", visible: null, selection: null });
const FILES = { "a.rs": "1\n2\n3\n4\n5", "b.rs": "1\n2\n3", "c.rs": "1\n2" };

/** opens: how many files the reader has asked for */
let landed: Landing[], said: string[], opens = 0, answer: (l: Landing) => Promise<Landed> | Landed;
beforeEach(() => {
  landed = [];
  said = [];
  answer = (l) => (l.now === l.hash ? "here" : "changed");
});

async function made(over = {}) {
  const fake = fakeBackend(FILES);
  let n = 0;
  const none = { path: "", secret: false, visible: null, selected: null, bytes: 0, cut: false };
  const c = new Conversation({ ...fake, chatAsk: async () => ({ turn: ++n, attached: none }), ...over }, {
    asked: () => ({ main: true, path: "a.rs", top: 1, selection: "null", told: false }),
    land: async (l) => { landed.push(l); return answer(l); },
    say: (w) => void said.push(w),
    watch: () => { const at = opens; return () => at === opens; },
  });
  const ev = (kind: ChatEvent["kind"], item: number, more: Partial<ChatEvent> = {}) => c.take({ turn: n, kind, item, ...more });
  return {
    c, fake, ev,
    ask: async (...items: (string | ToolCall)[]) => {
      await c.ask(q("?"));
      items.forEach((x, i) => (typeof x === "string" ? ev("text", i, { text: x }) : ev("tool", i, { tool: x })));
      await settle();
    },
    hash: async (p: string) => (await fake.readFile(p)).hash,
    at: () => [c.tour.index, c.tour.count],
    went: () => landed.map((l) => `${l.how} ${l.path}:${l.from}`),
  };
}
/** Holds back what the core says of places, from hold() to go(). */
function gate() {
  const fake = fakeBackend(FILES);
  let wait: Promise<void> | null = null, go = () => {};
  return {
    over: { checkPlaces: async (ps: any): Promise<CheckedPlace[]> => { const w = wait; const got = await fake.checkPlaces(ps); await w; return got; } },
    hold: () => void (wait = new Promise((r) => (go = () => { wait = null; r(); }))),
    go: () => go(),
  };
}
const cites = (t: Awaited<ReturnType<typeof made>>, i = 0) => ((t.c.turns[0].items[i] as any).view.dom as El).all();
const now = (t: Awaited<ReturnType<typeof made>>, i = 0) => cites(t, i).filter((e) => "aria-current" in e.attrs).map((e) => e.textContent);
const show = (path: string, from: number, hash: string, to = from): ToolCall => ({ name: "show", target: "", state: "done", note: "", place: { path, from, to, hash } });

describe("going through the places of an answer", () => {
  it("follows the order of the words, takes neighbours that are the same as one, and leaves out what is not there", async () => {
    const t = await made();
    await t.ask("a.rs:1 a.rs:1, none.rs:1, b.rs:9, b.rs:2", "a.rs:1");
    expect(t.at()).toEqual([0, 3]);
    for (let i = 0; i < 4; i++) t.c.tour.step(1), await settle();
    expect(t.went()).toEqual(["step a.rs:1", "step b.rs:2", "step a.rs:1"]);
    expect(t.at()).toEqual([3, 3]);
    expect(said.length).toBe(1);
    t.c.tour.step(-1);
    await settle();
    expect(t.at()).toEqual([2, 3]);
  });
  it("counts each press, also when they come faster than the files", async () => {
    const t = await made();
    await t.ask("a.rs:1 b.rs:2 c.rs:1");
    t.c.tour.step(1), t.c.tour.step(1), t.c.tour.step(1);
    await settle();
    expect(t.at()).toEqual([3, 3]);
    expect(t.went()).toEqual(["step c.rs:1"]); // only the last one is waited for
  });
  it("says so where there is nothing to go to", async () => {
    const t = await made();
    t.c.tour.step(1);
    await t.ask("a.rs:1 b.rs:1");
    t.c.tour.step(-1);
    expect([said.length, landed.length, t.at()]).toEqual([2, 0, [0, 2]]);
  });
  it("goes on past a place that is gone, which says so and moves nothing", async () => {
    const t = await made();
    await t.ask("a.rs:1 b.rs:2 c.rs:1");
    t.fake.change("b.rs", null);
    t.c.tour.step(1), await settle();
    t.c.tour.step(1), await settle();
    expect([t.went(), t.at()]).toEqual([["step a.rs:1"], [0, 2]]);
    const cite = (t.c.turns[0].items[0] as any).view.dom as El;
    expect(cite.all().filter((e) => e.className === "cite unknown").map((e) => e.textContent)).toEqual(["b.rs:2"]);
    t.c.tour.step(1), await settle();
    expect([t.went(), t.at()]).toEqual([["step a.rs:1", "step c.rs:1"], [2, 2]]);
    t.c.tour.step(-1), await settle();
    expect(t.at()).toEqual([1, 2]);
  });
  it("goes to a file that changed, with both hashes, and leaves the word at the place", async () => {
    const t = await made();
    await t.ask("a.rs:1 b.rs:2");
    const was = await t.hash("b.rs");
    t.fake.change("b.rs", "0\n1\n2\n3");
    t.c.tour.step(1), t.c.tour.step(1);
    await settle();
    expect(landed).toMatchObject([{ path: "b.rs", hash: was, now: await t.hash("b.rs") }]);
    expect(((t.c.turns[0].items[0] as any).view.dom as El).all().map((e) => e.className)).toContain("cite ok changed");
  });
  it("is of the newest answer with a place, or of the one whose place is pressed", async () => {
    const t = await made();
    await t.ask("a.rs:1 b.rs:1 c.rs:1");
    t.ev("end", 0);
    t.c.tour.step(1), await settle();
    await t.ask("자리가 없는 답");
    expect(t.at()).toEqual([1, 3]);
    t.ev("end", 0);
    await t.ask("b.rs:2 c.rs:2");
    expect(t.at()).toEqual([0, 2]);
    const old = (t.c.turns[0].items[0] as any).view.dom as El;
    old.all().find((e) => e.textContent === "b.rs:1")!.onclick!();
    await settle();
    expect([t.at(), t.went().at(-1)]).toEqual([[2, 3], "press b.rs:1"]);
    t.ev("text", 1, { text: "더 a.rs:2" }); // more of the new answer does not take it back
    await settle();
    expect(t.at()).toEqual([2, 3]);
    await t.c.renew();
    expect(t.at()).toEqual([0, 0]);
  });
});

describe("what comes meanwhile", () => {
  it("a file that the reader asked for while the place was looked up is not put away", async () => {
    const g = gate(), t = await made(g.over);
    await t.ask("a.rs:1 c.rs:1");
    for (const by of ["file", "none"]) {
      g.hold();
      t.c.tour.step(1);
      if (by === "file") opens++;
      g.go();
      await settle();
      expect(t.went()).toEqual(by === "file" ? [] : ["step c.rs:1"]); // the second is the control
    }
  });
  it("a text drawn anew keeps the reader's place and what is known of it", async () => {
    const t = await made();
    const body = "[파서]가 시작이고 b.rs:2 다음에 b.rs:2 와 c.rs:1 이다.\n\n끝으로 정리한다.\n\n";
    await t.c.ask(q("?"));
    t.ev("add", 0, { text: body });
    await new Promise((r) => setTimeout(r, 60));
    await settle();
    t.c.tour.step(1), await settle();
    expect([t.at(), now(t)]).toEqual([[1, 2], ["b.rs:2"]]);
    t.ev("text", 0, { text: body + "[파서]: a.rs:1\n" }); // one more place, before the others
    await settle();
    expect([cites(t).filter((e) => e.className === "cite ok").map((e) => e.textContent), t.at(), now(t)])
      .toEqual([["a.rs:1", "b.rs:2", "b.rs:2", "c.rs:1"], [2, 3], ["b.rs:2"]]);
    t.c.tour.step(1), await settle();
    expect(t.went()).toEqual(["step b.rs:2", "step c.rs:1"]);
  });
  it("the word that a place is gone stands where it belongs, though the text is drawn anew meanwhile", async () => {
    const g = gate(), t = await made({ checkPlaces: async (ps: any) => { const got = await g.over.checkPlaces(ps); return lost ? got.map((c) => ({ ...c, ok: false, reason: "file" as const })) : got; } });
    let lost = false;
    const body = "[파서]는 b.rs:2 에서 쓴다.\n\n끝.\n\n";
    await t.c.ask(q("?"));
    t.ev("add", 0, { text: body });
    await new Promise((r) => setTimeout(r, 60));
    await settle();
    g.hold();
    lost = true;
    t.c.tour.step(1);
    lost = false;
    t.ev("text", 0, { text: body + "[파서]: a.rs:1\n" });
    lost = true;
    g.go();
    await settle();
    expect(cites(t).filter((e) => e.className === "cite unknown").map((e) => e.textContent)).toContain("b.rs:2");
  });
  it("a place that is gone says so at each mention in the answer, and is gone to once", async () => {
    const t = await made();
    answer = (l) => (l.how === "auto" ? "no" : "here");
    await t.ask(show("b.rs", 2, await t.hash("b.rs")), "b.rs:2 에서 시작해 c.rs:1 로 간다");
    t.fake.change("b.rs", null);
    t.c.tour.step(1), await settle();
    expect([(t.c.turns[0].items[0] as any).fate, cites(t, 1).find((e) => e.textContent === "b.rs:2")!.className]).toEqual(["gone", "cite unknown"]);
    t.c.tour.step(1), await settle();
    expect(t.went().slice(1)).toEqual(["step c.rs:1"]);
  });
  it("what a step came to is said, and not that there are more places", async () => {
    const t = await made();
    await t.ask("a.rs:1-2 b.rs:2");
    expect(t.c.tour.told).toBe("");
    t.c.tour.step(1), await settle();
    expect(t.c.tour.told).toBe("자리 1/2, a.rs:1-2");
    t.ev("text", 1, { text: "c.rs:1" }), await settle();
    expect([t.at(), t.c.tour.told]).toEqual([[1, 3], "자리 1/2, a.rs:1-2"]);
  });
});

describe("a place that is shown", () => {
  it("opens by itself once, and is then where the reader is", async () => {
    const t = await made();
    const h = await t.hash("b.rs");
    await t.ask({ ...show("b.rs", 2, h), state: "running", place: undefined });
    expect(landed).toEqual([]);
    t.ev("tool", 0, { tool: show("b.rs", 2, h) });
    t.ev("tool", 0, { tool: show("b.rs", 2, h) });
    await settle();
    expect(t.went()).toEqual(["auto b.rs:2"]);
    expect(landed[0].asked).toMatchObject({ main: true, path: "a.rs" });
    t.ev("text", 1, { text: "b.rs:2 그리고 a.rs:3" }); // named again right after it
    await settle();
    expect(t.at()).toEqual([1, 2]);
    expect(t.c.tour.isNow(t.c.turns[0], 0)).toBe(true);
  });
  it("stays a place to go to when the reader was not to be moved", async () => {
    const t = await made();
    answer = (l) => (l.how === "auto" ? "no" : "here");
    await t.ask(show("b.rs", 2, await t.hash("b.rs")), "a.rs:3");
    expect(t.at()).toEqual([0, 2]);
    t.c.tour.step(1), await settle();
    expect([t.went(), t.at()]).toEqual([["auto b.rs:2", "step b.rs:2"], [1, 2]]);
  });
  it("gives way to a key pressed while it is looked up", async () => {
    let go: () => void = () => {};
    const gate = new Promise<void>((r) => (go = r));
    const fake = fakeBackend(FILES);
    let held = false;
    const t = await made({ checkPlaces: async (ps: any): Promise<CheckedPlace[]> => {
      if (held) held = false, await gate;
      return fake.checkPlaces(ps);
    } });
    await t.ask("a.rs:1 c.rs:1");
    held = true;
    t.ev("tool", 1, { tool: show("b.rs", 2, await t.hash("b.rs")) });
    t.c.tour.step(1);
    go();
    await settle();
    expect([t.went(), t.at()]).toEqual([["step a.rs:1"], [1, 3]]);
  });
  it("does not take the turn of a key that came first", async () => {
    const g = gate(), t = await made(g.over);
    await t.ask("a.rs:1 c.rs:1");
    const h = await t.hash("b.rs");
    g.hold();
    t.c.tour.step(1);
    t.ev("tool", 1, { tool: show("b.rs", 2, h) });
    g.go();
    await settle();
    expect([t.went(), t.at()]).toEqual([["step a.rs:1"], [1, 3]]);
    t.ev("tool", 2, { tool: show("b.rs", 1, h) }); // the way is over: this one goes (control)
    await settle();
    expect(t.went()).toEqual(["step a.rs:1", "auto b.rs:1"]);
  });
  it("is dropped with its conversation", async () => {
    const t = await made();
    await t.c.ask(q("?"));
    t.ev("tool", 0, { tool: show("b.rs", 2, await t.hash("b.rs")) });
    await t.c.renew();
    await settle();
    expect(landed).toEqual([]);
  });
});

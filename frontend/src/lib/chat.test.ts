import { beforeAll, describe, expect, it, vi } from "vitest";
import type { Backend, ChatEvent, Question } from "./bridge/types";
import { fakeBackend } from "./bridge/fake";

// lib/answer.ts makes one element per text; nothing here looks at it
beforeAll(() => {
  const el = () => ({ append() {}, replaceChildren() {}, childNodes: [], className: "" });
  vi.stubGlobal("document", { documentElement: { style: {} }, createElement: el, createTextNode: el, createDocumentFragment: el });
});

const q = (text: string): Question => ({ text, path: "", hash: "", visible: null, selection: null });
const none = { path: "", secret: false, visible: null, selected: null, bytes: 0, cut: false };

async function made(over: Partial<Backend>) {
  const { Conversation } = await import("./chat.svelte");
  return new Conversation({ ...fakeBackend({}), ...over }, {
    asked: () => ({ main: true, path: "", top: 1, selection: "null", told: false }), land: async () => "no", say: () => {}, watch: () => () => true,
  });
}
const ev = (turn: number, kind: ChatEvent["kind"], more: Partial<ChatEvent> = {}): ChatEvent => ({ turn, kind, item: 0, ...more });

describe("the conversation on the screen", () => {
  it("takes events that come before the call returns", async () => {
    let back: (v: any) => void = () => {};
    const c = await made({ chatAsk: () => new Promise((r) => (back = r)) });
    const asked = c.ask(q("하나"));
    c.take(ev(7, "starting"));
    c.take(ev(7, "asked"));
    c.take(ev(7, "tool", { item: 0, tool: { name: "Read", target: "a", state: "running", note: "" } }));
    back({ turn: 7, attached: none });
    await asked;
    c.take(ev(7, "tool", { item: 0, tool: { name: "Read", target: "a", state: "done", note: "" } }));
    expect(c.busy).toBe(true);
    c.take(ev(7, "end"));
    expect(c.busy).toBe(false);
    expect(c.turns.map((t) => [t.id, t.items.length, (t.items[0] as any).call.state])).toEqual([[7, 1, "done"]]);
  });
  it("drops events of a conversation that is over", async () => {
    let n = 0;
    const c = await made({ chatAsk: async () => ({ turn: ++n, attached: none }) });
    await c.ask(q("하나"));
    await c.renew();
    expect(c.turns.length).toBe(0);
    let back: (v: any) => void = () => {};
    (c as any).backend.chatAsk = () => new Promise((r) => (back = r));
    const asked = c.ask(q("둘"));
    c.take(ev(1, "end")); // late, of the first
    expect([c.turns[0].id, c.turns[0].phase]).toEqual([0, "starting"]);
    back({ turn: 2, attached: none });
    await asked;
    c.take(ev(2, "end"));
    expect(c.turns[0].phase).toBe("done");
  });
  it("gives the question back when it fails", async () => {
    const c = await made({ chatAsk: async () => { throw new Error("안 됨"); } });
    c.draft = "하나";
    await c.ask(q("하나"));
    expect([c.turns.length, c.draft, c.error]).toEqual([0, "하나", "안 됨"]);
    (c as any).backend.chatAsk = async () => ({ turn: 3, attached: none });
    await c.ask(q("하나"));
    expect(c.draft).toBe("");
    c.take(ev(3, "end", { problem: { code: "limit", message: "m", todo: "t", sent: true } }));
    expect([c.draft, c.turns[0].problem?.code]).toEqual(["하나", "limit"]);
  });
  it("asks nothing while busy or while a choice is open", async () => {
    let n = 0;
    const c = await made({ chatAsk: async () => ({ turn: ++n, attached: none }) });
    await c.ask(q("하나"));
    await c.ask(q("둘"));
    expect(n).toBe(1);
    c.take(ev(1, "end"));
    c.state = { ...c.state, earlier: "2026-01-01T00:00:00Z" };
    await c.ask(q("셋"));
    expect(n).toBe(1);
  });
  it("puts tool calls that follow each other together", async () => {
    const { parts, toolsLine } = await import("./chat.svelte");
    const it = (at: number, name: string, state = "done") => ({ kind: "tool" as const, at, call: { name, target: "", state, note: "" } as any, fate: "" as const });
    const got = parts([
      { kind: "text", at: 0, view: {} as any }, it(1, "Read"), it(2, "Grep"), it(3, "Read", "denied"), { kind: "text", at: 4, view: {} as any }, it(5, "Glob"),
    ]);
    expect(got.map((p) => (p.kind === "tools" ? toolsLine(p.calls) : p.kind))).toEqual(["text", "읽음 1 · 찾음 1 · 거부 1", "text", "찾음 1"]);
  });
  it("names each tool of the reader, and keeps a place that was asked for apart", async () => {
    const { parts, toolName, toolsLine } = await import("./chat.svelte");
    const call = (name: string, state = "done", more = {}) => ({ name, target: "", state, note: "", ...more }) as any;
    const it = (at: number, c: any) => ({ kind: "tool" as const, at, call: c, fate: "" as const });
    const place = { path: "a.rs", from: 1, to: 2, hash: "h" };
    const got = parts([
      it(0, call("callers")), it(1, call("Read")), it(2, call("references")), it(3, call("Read")), it(4, call("show", "done", { place })),
      it(5, call("show", "failed")), it(6, call("show", "denied")), it(7, call("constructor")),
    ]);
    expect(got.map((p) => (p.kind === "tools" ? toolsLine(p.calls) : p.kind))).toEqual(["읽음 2 · 사용처 1 · 부르는 쪽 1", "place", "찾음 1 · 보이기 1 · 거부 1"]);
    expect([call("callees"), call("definition"), call("constructor")].map(toolName)).toEqual(["부르는 것", "정의", "constructor"]);
  });
  it("tells a question that got no answer from one whose answer is empty", async () => {
    const { parts, toolsLine, unansweredWords } = await import("./chat.svelte");
    const c = await made({ chatAsk: async () => ({ turn: 1, attached: none }) });
    await c.ask(q("누가 부르나?"));
    const calls = [
      { name: "Read" }, { name: "Read" }, { name: "references" }, { name: "callers", unanswered: "notTrusted" }, { name: "Bash", state: "denied" },
    ] as const;
    calls.forEach((x, item) => c.take(ev(1, "tool", { item, tool: { target: "", state: "done", note: "", ...x } })));
    const [p] = parts(c.turns[0].items);
    expect(p.kind === "tools" && [toolsLine(p.calls), ...p.calls.map(unansweredWords)]).toEqual(["읽음 2 · 사용처 1 · 답 못 함 1 · 거부 1", "", "", "", "답하지 못함: 신뢰하지 않은 폴더", ""]);
    expect((["notRunning", "noServer", "failed"] as const).map((unanswered) => unansweredWords({ name: "callers", target: "", state: "done", note: "", unanswered })))
      .toEqual(["답하지 못함: 언어 서버가 꺼져 있음", "답하지 못함: 언어 서버가 없음", "답하지 못함: 언어 서버가 답하지 않음"]);
  });
});

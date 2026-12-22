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
  return new Conversation({ ...fakeBackend({}), ...over }, () => {});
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
    const call = (name: string, state = "done") => ({ name, target: "", state, note: "" }) as any;
    const got = parts([
      { kind: "text", at: 0, view: {} as any }, { kind: "tool", at: 1, call: call("Read") }, { kind: "tool", at: 2, call: call("Grep") },
      { kind: "tool", at: 3, call: call("Read", "denied") }, { kind: "text", at: 4, view: {} as any }, { kind: "tool", at: 5, call: call("Glob") },
    ]);
    expect(got.map((p) => (p.kind === "tools" ? toolsLine(p.calls) : p.kind))).toEqual(["text", "읽음 1 · 찾음 1 · 거부 1", "text", "찾음 1"]);
  });
});

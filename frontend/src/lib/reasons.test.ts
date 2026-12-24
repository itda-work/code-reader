import { describe, expect, it } from "vitest";
import type { ChangeReasons, ChangeSet } from "./bridge/types";
import { fakeBackend, sampleNew, sampleOld } from "./bridge/fake";
import { groupsOf } from "./hunks";
import { hunks as fileLines, linesOf } from "./changeview";
import { diffLines } from "./linediff";
import { Reasons, type Want } from "./reasons.svelte";

const ok = (title: string): ChangeReasons => ({ state: "ok", reason: "", hunks: [], commits: [{ hash: title, title, body: [], more: 0, titleOnly: false }], tests: [], moreTests: 0 });
const list = (id: number) => ({ id }) as ChangeSet;
const later = () => new Promise((r) => setTimeout(r, 0));

/** Answers come when the test lets them. */
function made() {
  const out: { args: unknown[]; give: (a: ChangeReasons) => void; fail: (e: Error) => void }[] = [];
  const live = { set: list(1) as ChangeSet | null, scans: 0, next: null as ChangeSet | null };
  const r = new Reasons(
    { changeReasons: (...args) => new Promise((give, fail) => out.push({ args, give, fail })) },
    { set: () => live.set, rescan: async () => { live.scans++; if (live.next) live.set = live.next; } },
  );
  const want = (over: Partial<Want> = {}): Want => ({ set: live.set!, row: "r1", path: "a.rs", token: "t", name: "f", hunks: [{ oldFrom: 0, oldTo: 0, newFrom: 1, newTo: 2 }], ...over });
  return { r, out, live, want, title: () => r.answer?.got.commits[0]?.title ?? r.answer?.got.reason ?? null };
}

describe("asking", () => {
  it("asks once for the same row, and draws the answer", async () => {
    const { r, out, want, title } = made();
    r.ask(want());
    r.ask(want());
    expect([out.length, out[0].args, title()]).toEqual([1, [1, "a.rs", "t", "f", want().hunks], null]);
    out[0].give(ok("one"));
    await later();
    expect(title()).toBe("one");
  });
  it.each<[string, (m: ReturnType<typeof made>) => void]>([
    ["another row", (m) => void m.r.ask(m.want({ row: "r2" }))],
    ["another text", (m) => void m.r.ask(m.want({ token: "u" }))],
    ["turned off, trust taken back, another folder", (m) => void m.r.ask(null)],
    ["commits instead, before the screen asked again", (m) => (m.live.set = list(9))],
    ["no list any more", (m) => (m.live.set = null)],
  ])("does not draw a late answer: %s", async (_, moved) => {
    const m = made();
    m.r.ask(m.want());
    moved(m);
    m.out[0].give(ok("late"));
    await later();
    expect(m.title()).toBe(null);
  });
  it("keeps what is there while a new list of the same text is asked", async () => {
    const m = made();
    m.r.ask(m.want());
    m.out[0].give(ok("one"));
    await later();
    m.live.set = list(2);
    m.r.ask(m.want());
    expect([m.out.length, m.title()]).toEqual([2, "one"]);
    m.out[1].give(ok("two"));
    await later();
    expect(m.title()).toBe("two");
  });
  it("looks again when the core says old, and gives up in words", async () => {
    const m = made();
    for (let i = 0; i < 3; i++) {
      m.live.next = list(10 + i);
      m.r.ask(m.want());
      m.out[i].give({ ...ok(""), state: "old" });
      await later();
      expect(m.title() !== null).toBe(i === 2);
    }
    expect([m.live.scans, m.title()]).toEqual([2, "파일이나 목록이 자꾸 바뀌었습니다"]);
  });
  it("says why it failed, and does not send more than the core takes", async () => {
    const m = made();
    m.r.ask(m.want());
    m.out[0].fail(new Error("no such path"));
    await later();
    expect(m.title()).toBe("no such path");
    m.r.ask(m.want({ hunks: Array.from({ length: 2001 }, (_, i) => ({ oldFrom: 0, oldTo: 0, newFrom: 2 * i + 1, newTo: 2 * i + 1 })) }));
    expect([m.out.length, m.title()]).toEqual([1, "바뀐 곳이 2,000개를 넘어 찾지 않았습니다"]);
  });
});

describe("the made-up core", () => {
  it("tells who wrote each run: before the base, a commit after it, nobody yet", async () => {
    const b = fakeBackend(sampleNew, true, sampleOld);
    b.commit("Never below zero", ["The pot went to minus one."]);
    const now = b.files.get("src/pot.rs")!.replace("self.level == 0", "self.level < 1");
    b.change("src/pot.rs", now);
    const set = await b.changes(b.commits[0].row.hash), s = await b.changeText(set.id, "src/pot.rs");
    const { hunks } = groupsOf(fileLines(diffLines(linesOf(s.old!.content), linesOf(now), 1, 1)));
    const a = await b.changeReasons(set.id, "src/pot.rs", s.token, "pour", hunks);
    expect(a.commits.map((c) => [c.title, c.body])).toEqual([["Never below zero", ["The pot went to minus one."]]]);
    expect(a.hunks.reduce((n, h) => n + h.uncommitted, 0)).toBe(1);
    expect(a.hunks.reduce((n, h) => n + h.before, 0)).toBe(0);
    expect((await b.changeReasons(set.id - 1, "src/pot.rs", s.token, "", hunks)).state).toBe("old");
    await expect(b.changeReasons(set.id, "src/none.rs", "gone", "", hunks)).rejects.toThrow();
  });
});

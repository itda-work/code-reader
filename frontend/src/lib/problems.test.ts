import { afterEach, describe, expect, it, vi } from "vitest";
import type { Problem, ProblemAnswer } from "./bridge/types";
import { counts, FolderProblems, ProblemController, sortProblems, step, stepProblem, verdict } from "./problems";

const at = (line: number, col = 0, more: Partial<Problem> = {}): Problem =>
  ({ path: "src/a.rs", start: { line, col }, end: { line, col: col + 1 }, severity: "error", message: `m${line}:${col}`, ...more });
/** cargo check that ran to its end and found nothing */
const passed: ProblemAnswer = {
  state: "done", tool: "cargo check", whole: true, checkedAt: 1000, tookMs: 5, stale: false, manual: false,
  file: "checked", hash: "h1", errors: 0, warnings: 0, items: [], truncated: false,
};
const of = (more: Partial<ProblemAnswer>): ProblemAnswer => {
  const a = { ...passed, ...more };
  const n = (s: string) => a.items.filter((p) => p.severity === s && !p.missingModule).length;
  return { ...a, errors: more.errors ?? n("error"), warnings: more.warnings ?? n("warning") };
};
const warn = at(3, 0, { severity: "warning" }), module = at(1, 0, { missingModule: true });

describe("what may be said of the errors", () => {
  // name, answer, words, tone, dim
  const table: [string, ProblemAnswer, string, string, boolean][] = [
    ["passed", passed, "cargo check 통과", "plain", false],
    ["ty to its end", of({ tool: "ty", whole: false }), "ty가 알린 오류 0", "plain", false],
    ["errors", of({ items: [at(1), at(2), warn] }), "오류 2 · 경고 1", "bad", false],
    ["warnings", of({ items: [warn] }), "경고 1", "warn", false],
    ["off", of({ state: "off", tool: "" }), "오류 검사 끔", "unknown", false],
    ["not trusted", of({ state: "untrusted", tool: "", reason: "r" }), "검사 안 함 (신뢰 안 함)", "unknown", false],
    ["no cargo", of({ state: "missing" }), "검사 안 함 (cargo 없음)", "unknown", false],
    ["a server that does not know the question", of({ state: "missing", tool: "", reason: "이 언어 서버의 오류는 아직 보이지 않습니다." }), "이 언어 서버의 오류는 아직 보이지 않습니다", "unknown", false],
    ["not yet", of({ state: "waiting", checkedAt: 0 }), "아직 검사 안 함", "unknown", false],
    ["the first run", of({ state: "running", checkedAt: 0 }), "검사 중…", "unknown", false],
    ["running again after a pass", of({ state: "running" }), "cargo check 통과 · 다시 검사 중", "unknown", true],
    ["running again after errors", of({ state: "running", items: [at(1)] }), "오류 1 · 다시 검사 중", "unknown", true],
    ["no lock file", of({ state: "failed", reason: "잠금 파일이 없습니다." }), "⚠ 검사 실패", "warn", false],
    ["the compiler died", of({ state: "failed", items: [at(1)] }), "⚠ 검사 실패 · 그때까지 오류 1", "warn", false],
    ["a build script failed: this file was not reached", of({ whole: false, file: "partial" }), "찾은 오류 0 · 다 보지 못함", "unknown", false],
    ["a file of no crate", of({ file: "none" }), "이 파일은 검사에 들지 않음", "unknown", false],
    ["changed during the run", of({ stale: true }), "cargo check 통과 (바뀌기 전 결과)", "unknown", true],
    ["errors of the text before", of({ stale: true, items: [at(1)] }), "오류 1 (바뀌기 전 결과)", "bad", true],
    ["a module that was not found", of({ tool: "ty", file: "partial", items: [module] }), "찾지 못한 모듈 1 · 다 보지 못함", "unknown", false],
    ["a module and an error", of({ tool: "ty", file: "partial", items: [module, at(4)] }), "오류 1 · 찾지 못한 모듈 1", "bad", false],
    ["a list that was cut", of({ items: [at(1)], errors: 900, warnings: 40, truncated: true }), "오류 900 · 경고 40", "bad", false],
    ["done, by nobody", of({ tool: "" }), "찾은 오류 0 · 다 보지 못함", "unknown", false],
    ["a state of a later core", of({ state: "resting" as never }), "아직 모름", "unknown", false],
  ];
  it.each(table)("%s", (_, a, text, tone, dim) => {
    const v = verdict(a);
    expect([v.text, v.tone, v.dim]).toEqual([text, tone, dim]);
  });

  it("only a run that reached the file to its end is plain, and nothing else is", () => {
    const states = ["off", "untrusted", "missing", "waiting", "running", "failed", "done"] as const;
    for (const state of states) for (const file of ["checked", "partial", "none"] as const) for (const stale of [false, true])
      for (const tool of ["cargo check", "ty", ""]) for (const whole of [false, true]) {
        const v = verdict(of({ state, file, stale, tool, whole }));
        const may = state === "done" && file === "checked" && !stale && !!tool;
        expect([state, file, stale, tool, v.text, v.tone === "plain"]).toEqual([state, file, stale, tool, v.text, may]);
        // "passed" and "0" without a word of doubt: only there
        if (!may && /통과|알린 오류 0/.test(v.text)) expect(v.dim, v.text).toBe(true);
      }
  });

  it("the whole folder passed only when cargo says so of all of it", () => {
    expect(verdict(of({ whole: true, file: "none" }), "folder").text).toBe("cargo check 통과");
    expect(verdict(of({ whole: false, file: "checked" }), "folder").text).toBe("찾은 오류 0 · 다 보지 못함");
    expect(verdict(of({ tool: "ty", whole: false }), "folder").text).toBe("ty가 알린 오류 0");
  });

  it("tells the limit of a pass, the reason of a failure, and that it waits for the user", () => {
    expect(verdict(passed).title).toContain("설정으로 빠진 코드의 오류는 알 수 없습니다");
    expect(verdict(of({ state: "failed", reason: "잠금 파일이 없습니다." })).title).toBe("잠금 파일이 없습니다.");
    expect(verdict(of({ state: "failed" })).title).toBe("까닭을 알 수 없습니다.");
    expect(verdict(of({ state: "waiting", manual: true })).title).toContain("지금 검사");
  });

  it("a module that was not found: what to look at, in every state that names one", () => {
    for (const more of [{}, { stale: true }, { state: "running" }, { state: "failed", reason: "까닭" }] as Partial<ProblemAnswer>[]) {
      expect(verdict(of({ tool: "ty", items: [module], ...more })).title, JSON.stringify(more)).toContain("찾지 못한 모듈은 설치했는지, 이름이 맞는지 보세요.");
    }
    expect(verdict(of({ items: [at(1)] })).title).not.toContain("모듈");
  });

  it("says nothing where nothing is looked for", () => {
    expect(verdict(null)).toEqual({ text: "", tone: "unknown", dim: false, title: "" });
    expect(counts(passed)).toBe("");
  });
});

describe("going from one error to the next", () => {
  const list = [at(9), at(2, 4), at(2, 4, { severity: "warning", message: "same place" }), at(5)];
  const go = (line: number, col: number, dir: 1 | -1) => step(list, { line, col }, dir)?.message;

  it("goes in the order of the text, whatever the order of the list, and round at the ends", () => {
    expect(sortProblems(list).map((p) => p.start.line)).toEqual([2, 2, 5, 9]);
    expect([go(1, 0, 1), go(2, 4, 1), go(5, 0, 1), go(9, 0, 1)]).toEqual(["m2:4", "m5:0", "m9:0", "m2:4"]);
    expect([go(9, 0, -1), go(5, 0, -1), go(2, 4, -1), go(1, 0, -1)]).toEqual(["m5:0", "m2:4", "m9:0", "m9:0"]);
    expect(list[0].start.line).toBe(9); // the list given is left as it is
    expect(step([], { line: 1, col: 0 }, 1)).toBeNull();
  });

  it("says why there is nowhere to go, and when the place may be off", () => {
    const from = { line: 1, col: 0 };
    expect(stepProblem(of({ items: list }), "h1", from, 1)).toMatchObject({ to: { start: { line: 2 } }, say: "" });
    expect(stepProblem(of({ items: list }), "other", from, 1).say).toContain("바뀌기 전의 결과");
    expect(stepProblem(of({ items: list, stale: true }), "h1", from, 1).say).toContain("바뀌기 전의 결과");
    expect(stepProblem(of({ state: "failed", reason: "잠금 파일이 없습니다." }), "h1", from, 1)).toEqual({ to: null, say: "⚠ 검사 실패. 잠금 파일이 없습니다." });
    expect(stepProblem(null, "h1", from, 1).say).toBe("오류를 찾는 도구가 없는 파일입니다.");
  });
});

describe("asking for the errors", () => {
  afterEach(() => vi.unstubAllGlobals());
  /** Answers are given by hand, in any order. */
  function setup() {
    const asked: string[] = [], waiting: ((a: ProblemAnswer) => void)[] = [], shown: (ProblemAnswer | null)[] = [];
    const c = new ProblemController({ problems: (p) => (asked.push(p), new Promise((r) => waiting.push(r))) }, (a) => shown.push(a));
    const give = async (i: number, a: ProblemAnswer) => (waiting[i](a), await new Promise((r) => setTimeout(r)));
    return { c, asked, shown, give };
  }

  it("an answer for the file before is not shown for this one", async () => {
    const { c, asked, shown, give } = setup();
    c.setText("a.rs", "h1");
    c.setText("b.rs", "h2");
    await give(0, of({ items: [at(1)] }));
    expect([asked, shown, c.answer]).toEqual([["a.rs", "b.rs"], [], null]);
    await give(1, passed);
    expect(shown).toEqual([passed]);
  });

  it("the same file changed: what was found stays, as of a text before", async () => {
    const { c, asked, give } = setup();
    c.setText("a.rs", "h1");
    await give(0, passed);
    c.setText("a.rs", "h1");
    expect(asked.length).toBe(1);
    c.setText("a.rs", "h2");
    expect([c.answer?.stale, verdict(c.answer).tone]).toEqual([true, "unknown"]);
    expect(asked.length).toBe(2);
  });

  it("asked again while asking: once more after the answer, not at once", async () => {
    const { c, asked, give } = setup();
    c.setText("a.rs", "h1");
    c.ask();
    c.ask();
    expect(asked.length).toBe(1);
    await give(0, passed);
    expect(asked.length).toBe(2);
    await give(1, passed);
    expect(asked.length).toBe(2);
  });

  it("asks nothing for a file that no tool looks at, or outside the folder", async () => {
    const { c, asked, shown, give } = setup();
    c.setText("a.rs", "h1");
    await give(0, passed);
    c.setText("README.md", "h2");
    expect(c.answer).toBeNull();
    c.setText("/opt/rust/core/src/str.rs", "h3");
    c.setText("", "");
    await c.ask();
    expect(asked).toEqual(["a.rs"]);
    expect(shown).toEqual([passed, null]);
  });

  it("asks nothing while the window is hidden, since asking has a tool run", async () => {
    vi.stubGlobal("document", { visibilityState: "hidden" });
    const { c, asked } = setup();
    c.setText("a.rs", "h1");
    expect(asked).toEqual([]);
    vi.stubGlobal("document", { visibilityState: "visible" });
    c.ask();
    expect(asked).toEqual(["a.rs"]);
  });

  it("goes on after a question that failed", async () => {
    let n = 0;
    const c = new ProblemController({ problems: async () => { if (!n++) throw new Error("closed"); return passed; } }, () => {});
    c.setText("a.rs", "h1");
    await new Promise((r) => setTimeout(r));
    await c.ask();
    expect(c.answer).toBe(passed);
  });
});

describe("asking for the errors of a folder", () => {
  /** Answers are given by hand, in any order. */
  function setup() {
    const asked: string[] = [], said: string[] = [], shown: ProblemAnswer[] = [], waiting: { yes: (a: ProblemAnswer) => void; no: (e: unknown) => void }[] = [];
    const f = new FolderProblems((l) => (asked.push(l), new Promise((yes, no) => waiting.push({ yes, no }))), (a) => shown.push(a), (why) => said.push(why));
    const then = () => new Promise((r) => setTimeout(r));
    return { f, asked, said, shown, give: (i: number, a: ProblemAnswer) => (waiting[i].yes(a), then()), fail: (i: number, e: unknown) => (waiting[i].no(e), then()) };
  }

  it("files that change while it is asked: one question at a time, and one more after the answer", async () => {
    const { f, asked, shown, give } = setup();
    for (let i = 0; i < 9; i++) f.ask("rust");
    expect(asked).toEqual(["rust"]);
    const second = of({ items: [at(1)] });
    await give(0, passed);
    expect([asked.length, shown]).toEqual([2, [passed]]); // what came is shown meanwhile
    await give(1, second);
    expect([asked.length, shown]).toEqual([2, [passed, second]]);
  });

  it("a language after another does not wait, and gets no answer of the one before", async () => {
    const { f, asked, shown, give } = setup();
    f.ask("rust");
    f.ask("rust");
    f.ask("python");
    expect(asked).toEqual(["rust", "python"]);
    await give(0, passed);
    expect([asked.length, shown]).toEqual([2, []]);
    const ty = of({ tool: "ty" });
    await give(1, ty);
    expect(shown).toEqual([ty]);
    f.ask("");
    expect(asked.length).toBe(2);
  });

  it("a question that failed is said, and does not stop the next", async () => {
    const { f, asked, said, shown, give, fail } = setup();
    f.ask("rust");
    f.ask("rust");
    await fail(0, new Error("닫혔습니다"));
    expect([said, asked.length]).toEqual([["폴더 전체의 오류를 묻지 못했습니다: 닫혔습니다"], 2]);
    await give(1, passed);
    expect(shown).toEqual([passed]);
    f.ask("rust");
    expect(asked.length).toBe(3);
  });
});

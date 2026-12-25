import { describe, expect, it } from "vitest";
import type { AskedReason, ChangeReasons, HunkReasons } from "./bridge/types";
import { paneLines, type PaneLine } from "./changeview";
import { hunks as fileLines } from "./changeview";
import { eagerLanguage, languageFor } from "./cm/langs";
import { groupComments, known, newComments } from "./comments";
import { anchored, askedDetails, askedWords, carry, detailsOf, groupsOf, Layout, nameFor, plainWords, reasonRow, wordsOf, writtenOf, type Spot, type Written } from "./hunks";
import { diffLines } from "./linediff";
import { COLOURED, Painted } from "./paint";
import { splitFile } from "./units";

/** "s" same, "o" old, "n" new, "." a gap */
function made(kinds: string): PaneLine[] {
  let a = 0, b = 0;
  return [...kinds].map((k, i) =>
    k === "." ? { kind: "gap", oldNo: 0, newNo: 0, text: "…" }
      : k === "o" ? { kind: "old", oldNo: ++a, newNo: 0, text: `l${i}` }
        : k === "n" ? { kind: "new", oldNo: 0, newNo: ++b, text: `l${i}` }
          : { kind: "same", oldNo: ++a, newNo: ++b, text: `l${i}` });
}
const spans = (k: string) => groupsOf(made(k)).groups.map((g) => [g.first, g.last, g.to - g.from]);

describe("groups", () => {
  it("joins changes with seven same lines between them, not with eight", () => {
    expect(spans("sonsssssssns")).toEqual([[1, 10, 2]]);
    expect(spans("sonssssssssns")).toEqual([[1, 2, 1], [11, 11, 1]]);
  });
  it("sends each run apart, without the same lines between", () => {
    expect(groupsOf(made("sonnssosn")).hunks).toEqual([
      { oldFrom: 2, oldTo: 2, newFrom: 2, newTo: 3 }, { oldFrom: 5, oldTo: 5, newFrom: 0, newTo: 0 }, { oldFrom: 0, oldTo: 0, newFrom: 7, newTo: 7 },
    ]);
  });
  it("never joins over lines that were left out", () => {
    expect(spans("n.n")).toEqual([[0, 0, 1], [2, 2, 1]]);
  });
  it("has nothing for lines that are the same", () => {
    expect(groupsOf(made("ss.s"))).toEqual({ hunks: [], groups: [] });
  });
  it("gives ranges the core takes: up the file, apart, and of the lines that differ", () => {
    let seed = 7;
    const rnd = (n: number) => (seed = (seed * 48271) % 2147483647) % n;
    for (let round = 0; round < 200; round++) {
      const a = Array.from({ length: rnd(60) }, () => `x${rnd(9)}`), b = a.flatMap((l) => (rnd(6) ? [l] : rnd(2) ? [] : [`y${rnd(9)}`, l]));
      const ls = fileLines(diffLines(a, b, 1, 1)), { hunks, groups } = groupsOf(ls);
      for (const [from, to, kind, no] of [["oldFrom", "oldTo", "old", "oldNo"], ["newFrom", "newTo", "new", "newNo"]] as const) {
        const got = hunks.flatMap((h) => (h[from] ? Array.from({ length: h[to] - h[from] + 1 }, (_, i) => h[from] + i) : []));
        expect(got).toEqual(ls.filter((l) => l.kind === kind).map((l) => l[no]));
      }
      expect(groups.map((g) => g.from)).toEqual([0, ...groups.map((g) => g.to)].slice(0, groups.length));
    }
  });
  it("know again what was open after the text moved", () => {
    const g = (...t: string[]) => t.map((text, i) => ({ first: i, last: i, from: i, to: i + 1, text }));
    expect(carry([1], g("a", "b"), g("x", "a", "b"))).toEqual([2]); // one more above
    expect(carry([1], g("a", "b", "c"), g("a", "B", "c"))).toEqual([1]); // it changed itself
    expect(carry([0], g("a", "b"), g("b"))).toEqual([]); // gone; b was not open
    expect(carry([2], g("a", "a", "a"), g("a", "a", "a", "a"))).toEqual([2]);
  });
});

it("cuts a name to what the core takes, and not through a character", () => {
  expect([nameFor("fill"), nameFor("x".repeat(300)).length, nameFor("x".repeat(199) + "😀").length]).toEqual(["fill", 200, 199]);
});

describe("the layout", () => {
  it("has a place for each line and row, and finds each again", () => {
    const { groups } = groupsOf(made("snsssssssssnnss"));
    const l = new Layout(15, groups, [0, 3]);
    const all = Array.from({ length: l.length }, (_, k) => l.at(k));
    expect(all.map((s) => (s.t === "line" ? s.line : s.t === "detail" ? `d${s.g}.${s.j}` : `r${s.g}`)))
      .toEqual([0, 1, "r0", 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, "r1", "d1.0", "d1.1", "d1.2", 13, 14]);
    all.forEach((s, k) => s.t !== "detail" && expect(l.find(s)).toBe(k));
  });
  it("with what the AI is asked has that under each row, and above the texts", () => {
    const { groups } = groupsOf(made("snsssssssssnnss"));
    const l = new Layout(15, groups, [0, 3], true);
    const all = Array.from({ length: l.length }, (_, k) => l.at(k));
    expect(all.map((s) => (s.t === "line" ? s.line : s.t === "detail" ? `d${s.g}.${s.j}` : `${s.t[0]}${s.g}`)))
      .toEqual([0, 1, "r0", "a0", 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, "r1", "a1", "d1.0", "d1.1", "d1.2", 13, 14]);
    all.forEach((s, k) => s.t !== "detail" && expect(l.find(s)).toBe(k));
    expect([l.size(0), l.size(1), l.detail(1)]).toEqual([0, 3, 17]);
    // without it, it is where the row is
    expect(new Layout(15, groups).find(l.at(3))).toBe(2);
  });
  it("without groups is the lines, and a row that went is at its line", () => {
    const off = new Layout(5, []), on = new Layout(5, groupsOf(made("snsss")).groups, [2]);
    expect([off.length, off.at(4), off.line(3)]).toEqual([5, { t: "line", line: 4 }, 3]);
    expect([off.find(on.at(2)), off.find(on.at(3)), off.find(on.at(5))]).toEqual([1, 1, 2]);
  });
});

describe("the anchor", () => {
  // four groups with 20 lines between them; places in px of 10 a line, 100 px in sight
  const { groups } = groupsOf(made("sn" + "s".repeat(20) + "n" + "s".repeat(20) + "n" + "s".repeat(20) + "n"));
  const off = new Layout(65, []), with_ = (...sizes: number[]) => new Layout(65, groups, sizes);
  const go = (was: Layout, now: Layout, top: number) => anchored(was, now, top, 100, 10);
  const all: [string, Layout][] = [["off", off], ["0", with_()], ["40", with_(40)], ["3", with_(3)], ["60 5", with_(60, 5)], ["0 0 40", with_(0, 0, 40)], ["9 9 9 9", with_(9, 9, 9, 9)],
    ["asked", new Layout(65, groups, [], true)], ["asked 40", new Layout(65, groups, [40], true)], ["asked 9 9 9 9", new Layout(65, groups, [9, 9, 9, 9], true)],
    ["picked", new Layout(65, groups, [40, 9], true, [3])], ["picked 4", new Layout(65, groups, [40, 9], true, [4, 2])]];
  const stays = (s: Spot, now: Layout) => s.t === "line" || (s.t !== "detail" && now !== off);
  const textStays = (was: Layout, now: Layout, top: number) => { const s = was.at(Math.floor(top / 10)); return s.t === "detail" && now !== off && was.size(s.g) === now.size(s.g); };
  it("keeps the first in sight that is still there, wherever one is and whatever comes or goes", () => {
    let kept = 0;
    for (const [a, was] of all) for (const [b, now] of all) for (let top = 0; top < was.length * 10; top += 7) {
      const to = go(was, now, top);
      let k = Math.floor(top / 10);
      while (k < was.length && !stays(was.at(k), now)) k++;
      if (k < was.length && k * 10 < top + 100) {
        expect(now.find(was.at(k)) * 10 - to, `${a} to ${b} at ${top}`).toBe(k * 10 - top);
        kept++;
      } else if (textStays(was, now, top)) {
        // nothing but one text in sight, as long as it was: the same line of it is there
        const x = was.at(Math.floor(top / 10)), y = now.at(Math.floor(to / 10));
        if (x.t !== "detail") throw new Error("no text");
        if (x.j >= -now.picked(x.g)) expect([y, to % 10], `${a} to ${b} at ${top}`).toEqual([x, top % 10]);
        else expect(now.detail(x.g) * 10 - to, `${a} to ${b} at ${top}`).toBe(was.detail(x.g) * 10 - top); // it is gone, and what was under it stays
      } else if (was !== now) {
        // what is at the top is one that stays; with none below it is the last above
        const s = now.at(to / 10);
        expect(stays(s, now), `${a} to ${b} at ${top}`).toBe(true);
      }
    }
    expect(kept).toBeGreaterThan(1000);
  });
  it("takes the first below when only texts are in sight, else the nearest above", () => {
    expect(go(with_(40), with_(3), 50)).toBe(with_(3).line(2) * 10);
    expect(go(with_(40), off, 50)).toBe(20);
    expect(go(with_(0, 0, 0, 40), with_(0, 0, 0, 1), 900)).toBe(with_().group(3) * 10);
    expect(go(with_(0, 0, 0, 40), off, 900)).toBe(640);
  });
  it("leaves a text that did not change length where it is", () => {
    expect(go(with_(40), with_(40), 50)).toBe(50);
    expect(go(with_(0, 40), with_(5, 40), 300)).toBe(350);
    expect(go(with_(40), new Layout(65, groups, [40], true), 50)).toBe(60); // one row more above it
  });
  it("leaves it there, too, when what was picked comes before it, or goes", () => {
    const none = new Layout(65, groups, [40], true), three = new Layout(65, groups, [40], true, [3]);
    expect([go(none, three, 150), go(three, none, 180)]).toEqual([180, 150]);
    expect(three.at(18)).toEqual(none.at(15));
  });
  it("numbers what is open from the first line of the app's own, and what was picked back from there", () => {
    const l = new Layout(65, groups, [2, 0], true, [3]), from = l.group(0) + 2;
    expect(Array.from({ length: 5 }, (_, i) => l.at(from + i)).map((s) => s.t === "detail" && s.j)).toEqual([-3, -2, -1, 0, 1]);
    expect([l.detail(0), l.size(0), l.picked(0), l.picked(1), l.at(from + 5).t, l.length]).toEqual([from + 3, 2, 3, 0, "line", 65 + 8 + 5]);
  });
});

const W: Written = { commits: [], uncommitted: 0, before: 0, unknown: 0, removes: false, removedBy: "", comments: [], unseen: false, tests: [], moreTests: 0 };
const commit = (over = {}) => ({ hash: "f44a34e0123", title: "제목", body: [] as string[], more: 0, titleOnly: false, ...over });
const c = (n: number) => Array.from({ length: n }, (_, i) => ({ no: i + 1, text: `// c${i}` }));
const t = (n: number) => Array.from({ length: n }, (_, i) => ({ name: `t${i}`, path: "a_test.go", line: i + 1 }));
const say = (over: Partial<Written>) => plainWords(wordsOf({ ...W, ...over }));

describe("the words", () => {
  it.each<[string, Partial<Written>]>([
    ["쓴 커밋 f44a34e “제목”, 본문 12줄 · 새 주석 2 · 새 시험 1", { commits: [commit({ body: Array(10).fill("x"), more: 2 })], comments: c(2), tests: t(1) }],
    ["커밋 2개가 씀 · 새 주석 0 · 새 시험 1", { commits: [commit(), commit()], tests: t(1) }],
    ["커밋 안 됨 · 새 주석 2 · 새 시험 1", { uncommitted: 3, comments: c(2), tests: t(1) }],
    ["커밋 2개가 씀 · 커밋 안 된 줄 4 · 새 주석 0 · 새 시험 0", { commits: [commit(), commit()], uncommitted: 4 }],
    ["커밋 안 됨 · 기준 앞의 커밋이 쓴 줄 4 · 새 주석 1 · 새 시험 0", { uncommitted: 1, before: 4, comments: c(1) }],
    ["쓴 커밋 f44a34e “제목” · 그 밖에 적힌 것 없음", { commits: [commit()] }],
    ["쓴 커밋 f44a34e “제목”, 본문이 커서 읽지 않음 · 새 주석 0 · 새 시험 0", { commits: [commit({ titleOnly: true })] }],
    ["적힌 근거 없음 · 커밋 안 됨, 새 주석 0, 새 시험 0", { uncommitted: 2 }],
    ["기준 앞의 커밋이 쓴 줄 2 · 새 주석 0 · 새 시험 0", { before: 2 }],
    ["쓴 커밋 f44a34e “제목” · 쓴 커밋을 알 수 없는 줄 1 · 새 주석 0 · 새 시험 0", { commits: [commit()], unknown: 1 }],
    ["쓴 커밋 f44a34e “제목” · 일부 줄은 지운 커밋을 알 수 없음 · 새 주석 0 · 새 시험 0", { commits: [commit()], removedBy: "unknown" }],
    ["커밋 안 됨 · 일부 줄은 지운 커밋을 알 수 없음 · 새 주석 0 · 새 시험 0", { uncommitted: 1, removedBy: "unknown" }],
    ["지운 커밋 f44a34e “제목” · 일부 줄은 지운 커밋을 알 수 없음 · 새 주석 0 · 새 시험 0", { commits: [commit()], removes: true, removedBy: "unknown" }],
    ["이 줄을 쓴 커밋을 알 수 없음 · 새 주석 1 · 새 시험 0", { unknown: 3, comments: c(1) }],
    ["이 줄을 쓴 커밋을 알 수 없음 · 새 주석 0 · 새 시험 0", { unknown: 3 }],
    ["커밋 안 된 줄 1 · 쓴 커밋을 알 수 없는 줄 3 · 새 주석 0 · 새 시험 0", { unknown: 3, uncommitted: 1 }],
    ["지운 커밋 f44a34e “제목” · 그 밖에 적힌 것 없음", { commits: [commit()], removes: true }],
    ["지운 커밋을 알 수 없음 · 새 주석 0 · 새 시험 0", { removes: true, removedBy: "unknown" }],
    ["쓴 커밋 f44a34e (제목 없음) · 그 밖에 적힌 것 없음", { commits: [commit({ title: "" })] }],
    ["적힌 근거 없음 · 커밋 안 됨, 새 주석 0, 새 시험 0", { uncommitted: 2, removes: true }],
    ["커밋 안 됨 · 새 주석 0 · 새 시험 12", { uncommitted: 1, tests: t(10), moreTests: 2 }],
    ["커밋 안 됨 · 주석은 확인 못 함 · 새 시험 0", { uncommitted: 2, unseen: true }],
    ["쓴 커밋 f44a34e “제목” · 주석은 확인 못 함 · 새 시험 0", { commits: [commit()], unseen: true }],
    ["이 줄을 쓴 커밋을 알 수 없음 · 주석은 확인 못 함 · 새 시험 1", { unknown: 3, tests: t(1), unseen: true }],
  ])("%s", (words, over) => expect(say(over)).toBe(words));
  it("never says that nothing is written where something is not known, and says what is not", () => {
    const wrong: string[] = [];
    let none = 0;
    const of = [[], [commit()], [commit({ body: ["x"] })], [commit({ titleOnly: true })], [commit(), commit()]];
    for (const commits of of) for (const uncommitted of [0, 2]) for (const before of [0, 3]) for (const unknown of [0, 4]) for (const removes of [false, true])
      for (const removedBy of ["", "unknown"] as const) for (const [comments, unseen] of [[c(0), false], [c(1), false], [c(0), true]] as const) for (const tests of [t(0), t(1)]) {
        const s = say({ commits, uncommitted, before, unknown, removes, removedBy, comments, unseen, tests });
        const nothing = /적힌 근거 없음|그 밖에 적힌 것 없음/.test(s);
        if (nothing) none++;
        const known = !before && !unknown && !removedBy && !commits.some((x) => x.titleOnly || x.body.length) && !comments.length && !unseen && !tests.length;
        if ((nothing && !known) || unseen !== s.includes("주석은 확인 못 함") || (unseen && s.includes("새 주석")) || (removedBy && !s.includes("지운 커밋을 알 수 없음")) || (unknown && !s.includes("쓴 커밋을 알 수 없")) || (before && !s.includes("기준 앞의 커밋이 쓴 줄 3")) || (uncommitted && !s.includes("커밋 안 "))) wrong.push(s);
      }
    expect(wrong).toEqual([]);
    expect(none).toBeGreaterThan(0); // control: it is said where all is known
  });
  it("lists the texts: commits, comments, tests", () => {
    const d = detailsOf({ ...W, commits: [commit({ body: ["one", ""], more: 3 })], comments: c(1), tests: t(1), moreTests: 4 });
    expect(d.map((x) => x.text)).toEqual(["쓴 커밋 f44a34e  제목", "one", "", "… 본문 3줄이 더 있습니다", "새 주석 1줄  // c0", "새 시험 t0  a_test.go:1", "… 새 시험 4개가 더 있습니다"]);
    expect(detailsOf({ ...W, comments: [{ no: 1, text: "// " + "가".repeat(5000) }] })[0].text.length).toBeLessThan(230);
  });
});

it("puts the answers for the runs of a group together", () => {
  const h = (over: Partial<HunkReasons>): HunkReasons => ({ commits: [], uncommitted: 0, before: 0, unknown: 0, removedBy: "", ...over });
  const { hunks, groups } = groupsOf(made("nsosnsssssssso")); // three runs in one, then one that takes a line away
  const a: ChangeReasons = {
    state: "ok", reason: "", tests: [], moreTests: 0, commits: [commit({ hash: "a" }), commit({ hash: "b" })],
    hunks: [h({ commits: [1], before: 1 }), h({ removedBy: "unknown" }), h({ commits: [0, 1], uncommitted: 2, before: 1 }), h({ removedBy: "unknown" })],
  };
  const after = { scope: "work", base: "a", head: "b" } as const;
  const [one, two] = groups.map((g) => writtenOf(g, hunks, a, [], after, false));
  expect([one.commits.map((x) => x.hash), one.uncommitted, one.before, one.removes, one.removedBy]).toEqual([["b", "a"], 2, 2, false, "unknown"]);
  // nothing was committed after the base, so no commit took the lines away
  expect(writtenOf(groups[0], hunks, a, [], { ...after, head: "a" }, false).removedBy).toBe("");
  expect(writtenOf(groups[0], hunks, a, [], { scope: "commits", base: "a", head: "a" }, false).removedBy).toBe("unknown");
  // the same of a group that only takes lines away: that is not committed, and it is known
  const words = (set: Parameters<typeof writtenOf>[4], tests = a.tests) => plainWords(wordsOf(writtenOf(groups[1], hunks, { ...a, tests }, [], set, false)));
  expect(words({ ...after, head: "a" })).toBe("적힌 근거 없음 · 커밋 안 됨, 새 주석 0, 새 시험 0");
  expect(words({ ...after, head: "a" }, t(1))).toBe("커밋 안 됨 · 새 주석 0 · 새 시험 1");
  expect(words(after)).toBe("지운 커밋을 알 수 없음 · 새 주석 0 · 새 시험 0");
  expect(words({ scope: "commits", base: "a", head: "a" })).toBe("지운 커밋을 알 수 없음 · 새 주석 0 · 새 시험 0");
  expect([two.commits, two.removes, two.removedBy]).toEqual([[], true, "unknown"]);
});

describe("new comments", () => {
  const found = (path: string, a: string, b: string, coloured = true) => {
    const lang = coloured ? eagerLanguage(path)?.support?.language ?? null : null;
    const old = new Painted(a, lang), now = new Painted(b, lang);
    return newComments(fileLines(diffLines(a.split("\n"), b.split("\n"), 1, 1)), now.comments(path), known(a, old.comments(path))).map((x) => `${x.no} ${x.text}`);
  };
  it("finds line, block, doc and trailing ones, and not what only looks like one", () => {
    expect(found("a.rs", "", "// why\n/// doc\n/* one\n * two\n */\nlet s = \"// no\";\nf(); // tail\n//\n")).toEqual(["1 // why", "2 /// doc", "3 /* one", "4 * two", "7 // tail"]);
    expect(found("a.py", "", 'def f():\n    """Waits.\n\n    Pours.\n    """\n    x = "no"  # yes\n')).toEqual(['2 """Waits.', "4 Pours.", "6 # yes"]);
  });
  it("leaves out what the old text has, wherever and however far in", () => {
    const a = "// moved\nfn a() {}\nf(1); // same\n";
    expect(found("a.rs", a, "fn a() {}\n    // moved\nf(2); // same\n// new\n")).toEqual(["4 // new"]);
    expect(found("a.rs", "", "// moved\n")).toEqual(["1 // moved"]); // control
  });
  it("goes by how a line begins where nothing was parsed", () => {
    expect(found("a.svelte", "", "<!-- one -->\n// two\n/*\n  * three\n */\nx = 1 // four\n* { margin: 0 }\n", false)).toEqual(["1 <!-- one -->", "2 // two", "4 * three"]);
    for (const p of ["CHANGELOG", "README", "a.mdx"]) expect(found(p, "", "Files of src/**/*.ts\n* The lid closes\n", false)).toEqual([]);
    expect(found("a.sh", "", "#!/bin/sh\n# why\n", false)).toEqual(["2 # why"]);
    expect(found("a.md", "", "# Title\n* item\n", false)).toEqual([]);
  });
});

describe("new comments, from the review", () => {
  const found = async (path: string, a: string, b: string) => {
    const lang = (await languageFor(path)).support?.language ?? null, old = new Painted(a, lang), now = new Painted(b, lang);
    const lines = b.split(/\r\n?|\n/).map((text, i) => ({ kind: "new" as const, oldNo: 0, newNo: i + 1, text }));
    return newComments(lines, now.comments(path), known(a, old.comments(path))).map((x) => `${x.no} ${x.text}`);
  };
  it("compares each comment of a line by itself", async () => {
    const one = "f(/* width */ a, /* height */ b);\n", two = "f(\n  /* width */ a,\n  /* height */ b,\n);\n";
    expect([await found("a.rs", one, two), await found("a.rs", two, one), await found("a.rs", one, "f(/* width */ a);\n")]).toEqual([[], [], []]);
    expect(await found("a.rs", one, "f(/* width */ a, /* depth */ b, /* lid */ c);\n")).toEqual(["1 /* depth */ /* lid */"]);
  });
  it.each(["requirements.txt", "requirements-dev.txt", "constraints.txt", ".gitignore", ".dockerignore", ".gitattributes", ".editorconfig", ".npmrc", ".env", ".env.example", "main.tf", "a.tfvars", "a.hcl", "rules.mk", "Makefile.inc",
    "Dockerfile.dev", "Containerfile", "a.graphql", "a.gql", "a.nix", "a.fish", "CODEOWNERS", ".github/CODEOWNERS", "robots.txt", "Justfile", "a.service"])("%s has comments with #", async (path) => {
    expect(await found(path, "x\n", "# why\nx\n")).toEqual(["1 # why"]);
  });
  it.each<[string, string, string[]]>([
    ["main.tf", "# a\n// b\n/* c\n * d\n */\nx = 1\n", ["1 # a", "2 // b", "3 /* c", "4 * d"]],
    ["a.tfvars", "// b\n", ["1 // b"]],
    ["a.hcl", "/* c */\n", ["1 /* c */"]],
    ["a.nix", "# a\n/* c */\na\n// { b = 1; }\n", ["1 # a", "2 /* c */"]], // there // puts two sets together
    ["a.ini", "; a\n# b\n", ["1 ; a", "2 # b"]],
    ["a.cfg", "; a\n", ["1 ; a"]],
    [".npmrc", "; a\n", ["1 ; a"]],
    ["a.service", "; a\n# b\n", ["1 ; a", "2 # b"]],
    ["a.yaml", "# a\n", ["1 # a"]],
    ["a.unknown", "; a\n# b\n// c\n", ["3 // c"]],
  ])("knows each way a comment begins in %s", async (path, text, want) => expect(await found(path, "", text)).toEqual(want));
  it("knows them without a tree, too", () => {
    const bare = (path: string, b: string) => [...new Painted(b, null).comments(path)].map(([no, t]) => `${no} ${t}`);
    expect(bare("a.sql", "-- a\n/* b\n * c\n */\nselect 1\n")).toEqual(["1 -- a", "2 /* b", "3 * c"]);
    expect(bare("a.lua", "--[[ a\nb\n]]\nx = 1\n-- c\n")).toEqual(["1 --[[ a", "2 b", "5 -- c"]);
    expect(bare("a.hs", "{- a\nb -}\nx = 1\n-- c\n")).toEqual(["1 {- a", "2 b -}", "4 -- c"]);
    expect(bare("a.php", "# a\n#[Pure]\n// b\n")).toEqual(["1 # a", "3 // b"]);
  });
  it("finds those of a JSON file, and not a text that looks like one", async () => {
    expect(await found("tsconfig.json", "{}\n", '{\n  // why\n  /* and\n   * so */\n  "a": "// no"\n}\n')).toEqual(["2 // why", "3 /* and", "4 * so */"]);
    expect(await found("notes.txt", "x\n", "# a title\n")).toEqual([]);
  });
  it("finds those of HTML where the grammar has them in another one", async () => {
    expect(await found("u.php", "<b>\n", "<!-- the lid is hot -->\n<b>\n<?php // two\n")).toEqual(["1 <!-- the lid is hot -->", "3 // two"]);
    expect(await found("x.md", "x\n", "<div>\n<!-- hot -->\n</div>\n")).toEqual(["2 <!-- hot -->"]);
  });
  it("knows a # inside a word of a shell from a comment", async () => {
    expect(await found("b.sh", "x\n", "git clone https://x.y/z.git#main\nnix build .#pkg\n")).toEqual([]);
    expect(await found("b.sh", "x\n", "#zero\na;# one\n(b)# two\nc # three\n")).toEqual(["1 #zero", "2 # one", "3 # two", "4 # three"]);
  });
  it("ends a comment at a lone CR, as the lines do", async () => {
    expect(await found("cr.rs", "", "// a\rfn b() { x(); }\r")).toEqual(["1 // a"]);
    expect(await found("crlf.rs", "", "// a\r\nfn b() { x(); }\r\n")).toEqual(["1 // a"]);
  });
});

describe("comments that could not be looked for", () => {
  /** The words of each group of a file that is not committed, as the pane has them. */
  const rows = async (path: string, a: string, b: string) => {
    const lang = (await languageFor(path)).support?.language ?? null, old = new Painted(a, lang), now = new Painted(b, lang);
    const lines = fileLines(diffLines(a.split("\n"), b.split("\n"), 1, 1)), { hunks, groups } = groupsOf(lines);
    const said = groupComments(groups, lines, now.comments(path), known(a, old.comments(path)));
    const h = (n: number): HunkReasons => ({ commits: [], uncommitted: n, before: 0, unknown: 0, removedBy: "" });
    const got: ChangeReasons = { state: "ok", reason: "", commits: [], tests: [], moreTests: 0, hunks: hunks.map((x) => h(x.newFrom ? 1 : 0)) };
    return groups.map((g, i) => plainWords(wordsOf(writtenOf(g, hunks, got, said[i], { scope: "work", base: "a", head: "a" }, now.guesses(path)))));
  };
  const none = "적힌 근거 없음 · 커밋 안 됨, 새 주석 0, 새 시험 0", unseen = "커밋 안 됨 · 주석은 확인 못 함 · 새 시험 0";
  it("says so where there is no grammar", async () => {
    expect(await rows("a.svelte", "let a = 1;\n", "let a = 2; // why\n")).toEqual([unseen]);
    expect(await rows("a.svelte", "let a = 1;\n", "// why\nlet a = 2;\n")).toEqual(["커밋 안 됨 · 새 주석 1 · 새 시험 0"]); // one that was found
  });
  it("says so where the grammar has no comments, or is of something else", async () => {
    expect(await rows("package.json", '{ "a": 1 }\n', '{ "a": 2 }\n')).toEqual([unseen]);
    expect(await rows("a.cfg", "a = 1\n", "a = 2\n")).toEqual([unseen]);
    expect(await rows("src/View.m", "int a = 1;\n", "int a = 2; // why\n")).toEqual([unseen]); // it gets the one of Mathematica
    expect(await rows("src/View.m", "int a = 1;\n", "// why\n/* and\n * so */\nint a = 2;\n")).toEqual(["커밋 안 됨 · 새 주석 3 · 새 시험 0"]);
  });
  it("says so where the text was too long to be parsed", async () => {
    const long = "\n" + "var x = 1\n".repeat(COLOURED / 10);
    expect(await rows("a.go", "var a = 1" + long, "var a = 2 // why" + long)).toEqual([unseen]);
  });
  it("control: not where it was parsed, nor of lines that were only taken away", async () => {
    expect(await rows("a.go", "var a = 1\n", "var a = 2\n")).toEqual([none]);
    expect(await rows("a.go", "var a = 1\n", "var a = 2 // why\n")).toEqual(["커밋 안 됨 · 새 주석 1 · 새 시험 0"]);
    expect(await rows("a.svelte", "let a = 1;\nlet b = 1;\n", "let b = 1;\n")).toEqual([none]);
  });
});

it("a declaration of a class has a group on each side of what it holds", () => {
  const a = "class A:\n    x = 1\n\n    def f(self):\n        return 1\n\n    y = 1\n", u = splitFile("a.py", a, a.replace("x = 1", "x = 2").replace("y = 1", "y = 2"));
  const file = (content: string) => ({ path: "a.py", kind: "text" as const, size: 1, content, invalidUtf8: false, invalidBytes: 0, lineEnding: "lf" as const, hash: "", modTime: 0 });
  const ls = paneLines(u.changes.find((x) => x.new!.name === "A")!, u, { state: "ok", reason: "", old: file(a), new: file(a.replace("x = 1", "x = 2").replace("y = 1", "y = 2")), oldLink: "", newLink: "", token: "" });
  expect(groupsOf(ls).groups.length).toBe(2);
});

describe("what the AI picked", () => {
  const a = (over: Partial<AskedReason>): AskedReason => ({ state: "none", from: "", at: "", quote: "", gloss: "", cut: 0, shown: { commits: 3, comments: 1, tests: 0 }, model: "claude-made-up-1", ...over });
  const picked = a({ state: "picked", from: "commit", at: "f44a34e0123", quote: "Polling every 50 ms\nheld the bus.", gloss: "폴링이 버스를 붙잡았다" });
  const say = (x: AskedReason, w: Written | null = W, reason = "", unread = "") => { const { text, source } = askedWords(x, reason, w, unread); return text + source; };
  it.each<[string, string]>([
    [say(picked), "AI 풀이: 폴링이 버스를 붙잡았다 · 커밋 f44a34e “Polling every 50 ms held the bus.”"],
    [say({ ...picked, from: "comment", at: "12", cut: 1200 }), "앞 1,200줄만 보고 · AI 풀이: 폴링이 버스를 붙잡았다 · 새 주석 12줄 “Polling every 50 ms held the bus.”"],
    [say({ ...picked, from: "test", at: "never", quote: "never" }), "AI 풀이: 폴링이 버스를 붙잡았다 · 새 시험 “never”"],
    [say(a({})), "적힌 까닭을 찾지 못함 · AI에게 보인 것: 커밋의 글 3, 새 주석 1, 새 시험 0"],
    [say(a({ cut: 120 })), "앞 120줄만 보고 · 적힌 까닭을 찾지 못함 · AI에게 보인 것: 커밋의 글 3, 새 주석 1, 새 시험 0"],
    [say(a({ state: "closed" })), "비밀 이름의 파일이라 묻지 않습니다"],
    [say(a({ state: "failed" }), W, "한도"), "묻지 못함: 한도"],
    [say(a({ state: "unasked" })), ""],
  ])("%s", (got, want) => expect(got).toBe(want));
  it("says what is not known beside that nothing was found, and waits for it", () => {
    expect(say(a({}), { ...W, unknown: 3, before: 2, removedBy: "unknown" })).toContain("찾지 못함 · 쓴 커밋을 알 수 없는 줄 3 · 기준 앞의 커밋이 쓴 줄 2 · 일부 줄은 지운 커밋을 알 수 없음 · AI에게");
    expect(say(a({}), { ...W, removes: true, removedBy: "unknown" })).toContain("찾지 못함 · 지운 커밋을 알 수 없음 ·");
    expect(say(a({}), { ...W, unseen: true })).toBe("적힌 까닭을 찾지 못함 · 주석은 확인 못 함 · AI에게 보인 것: 커밋의 글 3, 새 주석 1, 새 시험 0");
    expect(say(a({}), { ...W, unknown: 3, unseen: true })).toContain("찾지 못함 · 쓴 커밋을 알 수 없는 줄 3 · 주석은 확인 못 함 · AI에게");
    expect(say(picked, { ...W, unseen: true })).not.toContain("확인 못 함");
    expect(say(a({}), null)).toBe("");
    expect(say(a({}), null, "", "근거를 읽지 못함: git이 없음")).toBe("적힌 까닭을 찾지 못함 · 근거를 읽지 못함: git이 없음 · AI에게 보인 것: 커밋의 글 3, 새 주석 1, 새 시험 0");
  });
  it("never shows a gloss without its quote, nor a quote without its gloss", () => {
    for (const half of [{ ...picked, quote: " " }, { ...picked, gloss: "" }]) {
      expect(say(half)).toBe("묻지 못함: 답을 읽지 못했습니다");
      expect(askedDetails(half)).toEqual([]);
    }
    expect(askedDetails(picked).map((d) => d.text)).toEqual(["AI가 고른 근거: 커밋 f44a34e · 풀이한 모델 claude-made-up-1", "Polling every 50 ms", "held the bus."]);
    expect(askedDetails(a({}))).toEqual([]);
  });
  it("is asked with the runs of each group, and comments on lines that follow each other as one", () => {
    const parts = groupsOf(made("nsosnsssssssso")), no = (n: number) => ({ no: n, text: "// x" });
    expect(reasonRow("f", parts, [[no(1), no(2), no(4)], []])).toEqual({ name: "f", hunks: parts.hunks, groups: [
      { hunks: [0, 1, 2], comments: [{ from: 1, to: 2 }, { from: 4, to: 4 }] }, { hunks: [3], comments: [] }] });
  });
});

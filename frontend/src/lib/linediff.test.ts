import { describe, expect, it } from "vitest";
import { diffLines, matchLines } from "./linediff";

const L = (s: string) => (s ? s.replace(/\n$/, "").split("\n") : []);

/** The textbook length of the longest common subsequence. */
function lcs(a: string[], b: string[]): number {
  const row = new Array<number>(b.length + 1).fill(0);
  for (const x of a) {
    let diag = 0;
    b.forEach((y, j) => {
      const up = row[j + 1];
      row[j + 1] = x === y ? diag + 1 : Math.max(up, row[j]);
      diag = up;
    });
  }
  return row[b.length];
}

/** Paired lines read the same and pairs do not cross; returns the number of pairs. */
function check(old: string[], now: string[], m: number[]): number {
  let last = -1, pairs = 0;
  expect(m.length).toBe(now.length);
  m.forEach((i, j) => {
    if (i < 0) return;
    if (i <= last || old[i].replace(/\r$/, "") !== now[j].replace(/\r$/, "")) throw new Error(`bad pair ${i} ${j}: ${m}`);
    last = i;
    pairs++;
  });
  return pairs;
}

const random = (seed: number) => () => (seed = (seed * 48271) % 2147483647) / 2147483647;

describe("matchLines", () => {
  // the cases of internal/author/match_test.go
  it.each<[string, string, string, number[]]>([
    ["same", "a\nb\n", "a\nb\n", [0, 1]],
    ["added", "a\nb\n", "a\nx\nb\n", [0, -1, 1]],
    ["deleted", "a\nx\nb\n", "a\nb\n", [0, 2]],
    ["changed", "a\nx\nb\n", "a\ny\nb\n", [0, -1, 2]],
    ["crlf", "a\nb\n", "a\r\nb\r\n", [0, 1]],
    ["was empty", "", "a\n", [-1]],
    ["now empty", "a\n", "", []],
    ["function put between", "fn a {\n1\n}\n\nfn b {\n2\n}\n", "fn a {\n1\n}\n\nfn c {\n3\n}\n\nfn b {\n2\n}\n", [0, 1, 2, 3, -1, -1, -1, -1, 4, 5, 6]],
    ["function put between, first one edited", "fn a {\n1\n}\n\nfn b {\n2\n}\nend\n", "fn a {\n9\n}\n\nfn c {\n3\n}\n\nfn b {\n2\n}\nEND\n",
      [0, -1, 2, 3, -1, -1, -1, -1, 4, 5, 6, -1]],
  ])("%s", (_, old, now, want) => {
    expect(matchLines(L(old), L(now))).toEqual(want);
  });

  it("pairs as many lines as can be, in made-up texts of few different lines", () => {
    const r = random(1), pick = (n: number) => Math.floor(r() * n);
    for (let i = 0; i < 3000; i++) {
      const words = 1 + pick(8), text = () => Array.from({ length: pick(25) }, () => "w" + pick(words));
      const old = text();
      const now = i % 2 ? text() : old.flatMap((l) => [[], [l, "w" + pick(words)]][pick(8)] ?? [l]);
      expect(check(old, now, matchLines(old, now))).toBe(lcs(old, now));
    }
  });

  it("past a limit pairs only the ends", () => {
    const old = L("top\n" + "a\nb\nc\n".repeat(50) + "bottom\n"), now = L("top\n" + "c\na\na\nb\n".repeat(50) + "bottom\n");
    for (const [edits, steps] of [[5, 1e6], [2000, 5]]) {
      const m = matchLines(old, now, edits, steps);
      expect(check(old, now, m)).toBe(2);
      expect([m[0], m.at(-1)]).toEqual([0, old.length - 1]);
    }
    // control: within the limits the middle is paired too
    expect(check(old, now, matchLines(old, now))).toBeGreaterThan(50);
  });
});

describe("diffLines", () => {
  const show = (old: string, now: string, a = 1, b = 1) =>
    diffLines(L(old), L(now), a, b).map((d) => `${d.oldNo}/${d.newNo} ${{ same: " ", old: "-", new: "+" }[d.kind]}${d.text}`);

  it("puts removed lines where they were, before what replaced them, and numbers both sides", () => {
    expect(show("doc\nif n > MAX {\nerr\n}\n", "doc\nif n >= MAX {\nerr\n}\nend\n", 41, 51)).toEqual([
      "41/51  doc", "42/0 -if n > MAX {", "0/52 +if n >= MAX {", "43/53  err", "44/54  }", "0/55 +end",
    ]);
  });

  it("shows one side alone", () => {
    expect(show("", "a\nb\n")).toEqual(["0/1 +a", "0/2 +b"]);
    expect(show("a\nb\n", "")).toEqual(["1/0 -a", "2/0 -b"]);
    expect(show("", "")).toEqual([]);
  });

  it("past the limits shows the old lines, then the new ones, and loses none", () => {
    const old = Array.from({ length: 5000 }, (_, i) => "l" + i), now = [...old].reverse();
    const d = diffLines(["top", ...old], ["top", ...now], 1, 1);
    expect(d.map((x) => x.kind).join(" ")).toBe(["same", ...old.map(() => "old"), ...now.map(() => "new")].join(" "));
    expect(d.filter((x) => x.kind !== "new").map((x) => x.text)).toEqual(["top", ...old]);
    expect(d.filter((x) => x.kind !== "old").map((x) => x.text)).toEqual(["top", ...now]);
  });

  it("finds one edit in a long file", () => {
    const old = Array.from({ length: 50_000 }, (_, i) => "l" + (i % 100)), now = [...old];
    now[30_000] = "x";
    expect(diffLines(old, now, 1, 1).filter((x) => x.kind !== "same").map((x) => x.oldNo + x.newNo)).toEqual([30_001, 30_001]);
  });
});

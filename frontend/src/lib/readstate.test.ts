import { describe, expect, it } from "vitest";
import type { FileMarks } from "./bridge/types";
import { commitMarksFor, commitRows, marksFor, rowsOf, undoFor, type Row } from "./readstate";
import { splitFile } from "./units";

const V0 = "fn pour(n: u8) -> u8 {\n    n - 1\n}\n\nfn fill() {}\n";
const V1 = V0.replace("n - 1", "n - 2"), V2 = V0.replace("n - 1", "n - 3");

/** One file under one base, read the way the screen does it. */
class Desk {
  marks: FileMarks = {};
  constructor(public old: string | null, public now: string | null, public base = "b1", readonly path = "a.rs") {}
  get units() {
    return splitFile(this.path, this.old, this.now);
  }
  rows(): Row[] {
    return rowsOf(this.units, this.marks, this.base, "t");
  }
  /** "state label", with "?" for a guess and "-" for a folded row */
  see(now?: string | null): string[] {
    if (now !== undefined) this.now = now;
    return this.rows().map((r) => `${r.state}${r.unsure ? "?" : ""}${r.folded ? "-" : ""} ${[...r.container, r.label].join(" / ")}`);
  }
  put(key: string, hashes: string[]) {
    const { [key]: _, ...rest } = this.marks;
    this.marks = hashes.length ? { ...rest, [key]: { hashes, base: this.base } } : rest;
  }
  read(nth = 0) {
    const r = this.rows()[nth];
    this.put(r.key, marksFor([r], this.units, this.marks)[r.key]);
  }
}

describe("rows of a split file", () => {
  it("unread, then read; an unchanged declaration has no row", () => {
    const d = new Desk(V0, V1);
    expect(d.see()).toEqual(["unread fn pour"]);
    d.read();
    expect(d.see()).toEqual(["read fn pour"]);
    expect(d.see("// above\n\n" + V1.replace("n - 2", "n  -  2"))).toEqual(["unread top level", "read fn pour"]);
  });

  it("v1 read, then v2, then v1 again: back is unread only when v2 was read", () => {
    const d = new Desk(V0, V1);
    d.read();
    expect(d.see(V2)).toEqual(["again fn pour"]);
    expect(d.see(V1)).toEqual(["read fn pour"]); // v2 came and went unseen
    d.see(V2);
    d.read();
    expect(d.see()).toEqual(["read fn pour"]);
    expect(d.see(V1)).toEqual(["again fn pour"]);
  });

  it("read, then reverted: a row until that is read too", () => {
    const d = new Desk(V0, V1);
    d.read();
    expect(d.see(V0)).toEqual(["reverted fn pour"]);
    d.read();
    expect(d.see()).toEqual([]);
    expect(d.see(V1)).toEqual(["again fn pour"]);
    // under another base the mark says nothing about this one
    d.marks = {};
    d.read();
    d.base = "b2";
    expect(d.see(V0)).toEqual([]);
  });

  it("an added declaration, read, then gone", () => {
    const more = V0 + "\nimpl Pot {\n    fn brew() {}\n}\n";
    const d = new Desk(V0, more);
    expect(d.see()).toEqual(["unread impl Pot", "unread impl Pot / fn brew"]);
    d.read(0);
    d.read(1);
    expect(d.see(V0)).toEqual(["gone impl Pot", "gone impl Pot / fn brew"]);
    d.read(1);
    expect(d.see()).toEqual(["gone impl Pot"]);
    expect(d.see(null)).toEqual(["unread fn pour", "unread fn fill", "gone impl Pot"]);
    d.base = "b2";
    expect(d.see(V0)).toEqual([]);
  });

  it("a removed declaration is marked by its old hash, and is unread when it comes back changed", () => {
    const without = "fn fill() {}\n";
    const d = new Desk(V0, without);
    expect(d.see()).toEqual(["unread fn pour"]);
    d.read();
    expect(d.marks["fn pour"].hashes.every((h) => h.startsWith("-"))).toBe(true);
    expect(d.see()).toEqual(["read fn pour"]);
    expect(d.see(V1)).toEqual(["again fn pour"]);
    expect(d.see(V0)).toEqual(["reverted fn pour"]);
    // read while it was there, then removed: that is news
    const e = new Desk(V0, V1);
    e.read();
    expect(e.see(without)).toEqual(["again fn pour"]);
  });

  it("a half-typed file does not lose marks, and says it guesses", () => {
    const d = new Desk(V0, V1 + "fn last() { 1; }\n");
    d.read(0);
    d.read(1);
    const half = d.see("fn half(\n" + d.now);
    expect(half).toContain("read? fn pour");
    expect(half.every((l) => /^\w+\?/.test(l))).toBe(true);
    expect(d.see(V1 + "fn last() { 1; }\n")).toEqual(["read fn pour", "read fn last"]);
  });

  it("broken syntax elsewhere leaves what was read read, by its exact text", () => {
    const old = "def f():\n    return 1\n", now = "def f():\n    '''Doc.'''\n    return 2\n";
    const d = new Desk(old, now, "b1", "a.py");
    d.read();
    const bad = now + "\nx = '''\n";
    const before = d.marks["def f"].hashes, u = splitFile("a.py", old, bad).changes.find((c) => c.key === "def f")!.new!;
    expect(before).toContain(u.rawHash);
    expect(d.see(bad)).toContain("read? def f");
    // either hash will do, as a misled parser may change the first; with neither it is unread
    d.marks = { "def f": { hashes: ["other", u.rawHash], base: "b1" } };
    expect(d.see(bad)).toContain("read? def f");
    d.marks = { "def f": { hashes: ["other"], base: "b1" } };
    expect(d.see(bad)).toContain("again? def f");
  });

  it("folds what differs in blanks only, but never a guess", () => {
    const wide = V0.replace("n - 1", "n  -  1");
    expect(new Desk(V0, wide).see()).toEqual(["unread- fn pour"]);
    const guess = new Desk(V0, wide + "fn half(\n").see();
    expect(guess).toContain("unread? fn pour");
    expect(guess.some((l) => l.includes("-"))).toBe(false);
  });

  it("only comments changed: a row, not folded", () => {
    const d = new Desk(V0, "// SAFETY: none\n" + V0);
    expect(d.see()).toEqual(["unread fn pour"]);
    expect(d.rows()[0].change!.cls).toBe("comment");
  });

  it("units of one key: a mark of one says nothing about the other", () => {
    const twins = (a: number, b: number) => `#[cfg(x)]\nfn os() -> u8 { ${a} }\n#[cfg(y)]\nfn os() -> u8 { ${b} }\n`;
    const d = new Desk(twins(1, 1), twins(2, 3));
    d.read(0);
    expect(d.see()).toEqual(["read fn os", "unread fn os"]);
    d.read(1);
    expect(d.see()).toEqual(["read fn os", "read fn os"]);
    expect(d.see(twins(2, 4))).toEqual(["read fn os", "again fn os"]);
    // the unchanged twin is not called reverted
    const e = new Desk(twins(1, 1), twins(2, 1));
    e.read();
    expect(e.see()).toEqual(["read fn os"]);
    expect(e.see(twins(3, 1))).toEqual(["again fn os"]);
    expect(e.see(twins(1, 1))).toEqual(["reverted fn os"]);
  });

  it("declarations moved after they were read stay read: position is not looked at", () => {
    const d = new Desk("A = 1\nB = 2\n", "A = 5\nB = A + 2\n", "b1", "a.py");
    d.read(0);
    d.read(1);
    expect(d.see("B = A + 2\nA = 5\n")).toEqual(["read variable B", "read variable A"]);
  });

  it("but of two Python defs of one name the later one counts, so their order is in the mark", () => {
    const two = (a: number, b: number) => `def f():\n    return ${a}\n\ndef f():\n    return ${b}\n`;
    const d = new Desk(null, two(1, 2), "b1", "a.py");
    d.read(0);
    d.read(1);
    expect(d.see()).toEqual(["read def f", "read def f"]);
    expect(d.see(two(1, 2) + "\nx = 1\n")).toEqual(["read def f", "read def f", "unread variable x"]);
    expect(d.see(two(2, 1))).toEqual(["again def f", "again def f"]);
  });

  it("the base moves to a commit in the middle: read stays read, and unread stays", () => {
    const d = new Desk(V0, V1.replace("fill() {}", "fill() { 1; }"));
    expect(d.see()).toEqual(["unread fn pour", "unread fn fill"]);
    d.read(0);
    // the agent commits: the base is held, so nothing changes. Control: with
    // the new HEAD as the base the unread row would be lost.
    expect(d.see()).toEqual(["read fn pour", "unread fn fill"]);
    expect(rowsOf(splitFile("a.rs", d.now, d.now), d.marks, "head2", "t")).toEqual([]);
  });

  it("undo takes its own away and gives back what was there before", () => {
    const d = new Desk(V0, V1);
    d.read();
    d.see(V2);
    const before = d.marks;
    d.read();
    const [row] = d.rows();
    const after = d.marks;
    d.put(row.key, undoFor(row, after, before[row.key].hashes));
    expect(d.see()).toEqual(["again fn pour"]);
    d.marks = after;
    d.put(row.key, undoFor(row, after, []));
    expect(d.see()).toEqual(["unread fn pour"]);
  });
});

describe("what no declaration shows", () => {
  const B = "\ufeff";
  it("a byte order mark next to other changes is a row of the file, and stays read through later edits", () => {
    const d = new Desk(V0, V1);
    d.read();
    expect(d.see(B + V1)).toEqual(["unread 파일 전체", "read fn pour"]);
    d.read();
    expect(d.see(B + V2)).toEqual(["read 파일 전체", "again fn pour"]);
    expect(d.see(B + V2.replace(/\n/g, "\r\n"))).toEqual(["again 파일 전체", "again fn pour"]);
    expect(d.see(V1)).toEqual(["reverted 파일 전체", "read fn pour"]);
    d.read();
    expect(d.see()).toEqual(["read fn pour"]);
  });
});

describe("a new file that is deleted after it was read", () => {
  const read: FileMarks = { "fn a": { hashes: ["h"], base: "b1" }, "impl X › fn b": { hashes: ["h"], base: "b1" }, "fn old": { hashes: ["h"], base: "b0" } };
  const see = (marks: FileMarks, token: string, same = true) => rowsOf(null, marks, "b1", token, same).map((r) => `${r.state} ${[...r.container, r.label].join(" / ")}`);
  it("has a row for each declaration that was marked", () => {
    expect(see(read, "gone")).toEqual(["gone fn a", "gone impl X / fn b"]);
    const [row] = rowsOf(null, read, "b1", "gone", true);
    expect(marksFor([row], null, read)).toEqual({ "fn a": [] }); // read again, its mark goes
    expect(see({}, "gone")).toEqual([]);
  });
  it("and one row when it equals a base that is not split", () => {
    expect(see(read, "t")).toEqual(["reverted 파일 전체"]);
    expect(see({ ...read, "": { hashes: ["t"], base: "b1" } }, "t")).toEqual([]);
  });
});

describe("marking many rows", () => {
  it("takes the rows of one key together, and time that grows with their number only", () => {
    const text = Array.from({ length: 9000 }, (_, i) => `fn a${i}() {}\n`).join(""), units = splitFile("a.rs", null, text);
    const rows = rowsOf(units, {}, "b1", "t"), t = performance.now();
    const m = marksFor(rows, units, {});
    expect([Object.keys(m).length, m["fn a7"].length]).toEqual([9000, 2]);
    expect(performance.now() - t).toBeLessThan(500);
    const twins = splitFile("a.rs", null, "#[cfg(a)]\nfn f() { 1 }\n#[cfg(b)]\nfn f() { 2 }\n");
    expect(marksFor(rowsOf(twins, {}, "b1", "t"), twins, {})["fn f"].length).toBe(4);
  });
});

describe("the row of the file itself", () => {
  const see = (hashes: string[] | null, token: string, same = false, base = "b1") =>
    rowsOf(null, hashes ? { "": { hashes, base: "b1" } } : {}, base, token, same).map((r) => `${r.state} ${r.key}|${r.label}`);

  it("goes by the token", () => {
    expect(see(null, "100755:aa")).toEqual(["unread |파일 전체"]);
    expect(see(["100755:aa"], "100755:aa")).toEqual(["read |파일 전체"]);
    expect(see(["100755:aa"], "100644:aa")).toEqual(["again |파일 전체"]);
    const [row] = rowsOf(null, {}, "b1", "gone");
    expect(marksFor([row], null, {})).toEqual({ "": ["gone"] });
  });

  it("a file that equals the base again", () => {
    expect(see(["100755:aa"], "100644:aa", true)).toEqual(["reverted |파일 전체"]);
    expect(see(["100644:bb"], "gone", true)).toEqual(["gone |파일 전체"]);
    expect(see(["100644:aa"], "100644:aa", true)).toEqual([]);
    expect(see(["100755:aa"], "100644:aa", true, "b2")).toEqual([]);
    // the same when the file was split, because only its text is looked at
    const marks: FileMarks = { "": { hashes: ["100755:aa"], base: "b1" } };
    expect(rowsOf(splitFile("a.rs", V0, V0), marks, "b1", "t").map((r) => r.state)).toEqual(["reverted"]);
    expect(rowsOf(splitFile("a.rs", V0, V1), marks, "b1", "t").map((r) => r.label)).toEqual(["fn pour"]);
  });
});

describe("commits", () => {
  const A = V0, B = V1, C = V2;
  /** Read all of a -> b, and see c -> d with the same marks. */
  const token = (a: string | null, b: string | null) => `${a}:${b}`;
  const see = (marks: FileMarks, a: string | null, b: string | null) => commitRows(splitFile("a.rs", a, b), marks, token(a, b)).map((r) => `${r.state}${r.folded ? "-" : ""} ${r.label}`);
  const read = (marks: FileMarks, a: string | null, b: string | null): FileMarks => {
    const m = commitMarksFor(commitRows(splitFile("a.rs", a, b), marks, token(a, b)), marks);
    return { ...marks, ...Object.fromEntries(Object.entries(m).map(([k, hashes]) => [k, { hashes, base: "" }])) };
  };

  it("a mark is of what a declaration was and what it became", () => {
    const m = read({}, A, B);
    expect(see(m, A, B)).toEqual(["read fn pour"]);
    expect(see(m, B, A)).toEqual(["unread fn pour"]); // the way back
    expect(see(m, C, B)).toEqual(["unread fn pour"]); // the same text from another one
    expect(see(m, null, B)).toEqual(["unread fn pour", "unread fn fill"]);
    // control: by the new text alone, as in the work tree, that would be read
    const [work] = rowsOf(splitFile("a.rs", A, B), {}, "b", "t");
    expect(rowsOf(splitFile("a.rs", C, B), { "fn pour": { hashes: work.own, base: "b" } }, "b", "t").map((r) => r.state)).toEqual(["read"]);
  });
  it("the same change is read again where it is seen again, also among others", () => {
    const m = read({}, A, B);
    expect(see(m, A, B.replace("fill() {}", "fill() { 1; }"))).toEqual(["read fn pour", "unread fn fill"]);
    // A to B, back, and A to B once more: pairs cannot tell the third from the first
    expect(see(read(m, B, A), A, B)).toEqual(["read fn pour"]);
  });
  it("what was read in one commit stays read when another is read", () => {
    let m = read({}, A, B);
    m = read(m, B, C);
    expect([see(m, A, B), see(m, B, C)]).toEqual([["read fn pour"], ["read fn pour"]]);
  });
  it("a removed one, a moved one, and one that only moved", () => {
    const m = read({}, A, "fn fill() {}\n");
    expect([see(m, A, "fn fill() {}\n"), see(m, "fn fill() {}\n", A)]).toEqual([["read fn pour"], ["unread fn pour"]]);
    const two = "fn one() { 1; }\n\nfn two() { 2; }\n", swapped = "fn two() { 2; }\n\nfn one() { 1; }\n";
    const rows = commitRows(splitFile("a.rs", two, swapped), {}, "t");
    expect(rows.map((r) => r.change!.moved)).toEqual([true]);
    const u = rows[0].change!;
    expect(rows[0].own).not.toEqual(commitRows({ ...splitFile("a.rs", two, swapped), changes: [{ ...u, moved: false, cls: "changed" }] }, {}, "t")[0].own);
  });
  it("one that moved back is not read because it was read when it moved", () => {
    const call = "main()\n", def = "def main():\n    return 1\n", a = `${def}\n${call}`, b = `${call}\n${def}`;
    const rows = (marks: FileMarks, x: string, y: string) => commitRows(splitFile("a.py", x, y), marks, token(x, y));
    const m = Object.fromEntries(Object.entries(commitMarksFor(rows({}, a, b), {})).map(([k, hashes]) => [k, { hashes, base: "" }]));
    expect(rows({}, a, b).map((r) => r.change!.moved)).toEqual([true]);
    expect([rows(m, a, b), rows(m, b, a)].map((rs) => rs.map((r) => r.state))).toEqual([["read"], ["unread"]]);
  });
  it("sends hashes the core takes, the newest thousand of a key", () => {
    const own = commitRows(splitFile("a.rs", A, B), {}, "t")[0].own;
    const full: FileMarks = { "fn pour": { hashes: Array.from({ length: 1000 }, (_, i) => `h${i}`), base: "" } };
    const sent = read(full, A, B)["fn pour"].hashes;
    expect([sent.length, sent[0], sent.slice(-2)]).toEqual([1000, "h2", own]);
    expect(sent.every((h) => /^[!-~]{1,128}$/.test(h))).toBe(true);
  });
  it("a file that is not split goes by the core's token; there is no third state", () => {
    const at = (token: string) => commitRows(null, { "": { hashes: ["x:y"], base: "" } }, token).map((r) => r.state);
    expect([at("x:y"), at("x:z")]).toEqual([["read"], ["unread"]]);
  });
  it("folds a file of which only the line ends changed, and not one with more", () => {
    const crlf = (s: string) => s.replace(/\n/g, "\r\n");
    expect(see({}, A, crlf(A))).toEqual(["unread- 파일 전체"]);
    expect(see({}, A, crlf(B))).toEqual(["unread 파일 전체", "unread fn pour"]);
    expect(see({}, A, "\ufeff" + A)).toEqual(["unread 파일 전체"]);
  });
});

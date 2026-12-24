import { describe, expect, it } from "vitest";
import type { ChangeSides, FileData } from "./bridge/types";
import { hunks, paneLines, placeNow, placeOf, sinceView, type PaneLine } from "./changeview";
import { diffLines } from "./linediff";
import { rowsOf } from "./readstate";
import { sha256 } from "./sha256";
import { dotted, Painted, plain } from "./paint";
import { eagerLanguage } from "./cm/langs";
import { splitFile } from "./units";

const file = (content: string): FileData => ({ path: "a.rs", kind: "text", size: content.length, content, invalidUtf8: false, invalidBytes: 0, lineEnding: "lf", hash: "", modTime: 0 });
const sides = (a: string | null, b: string | null): ChangeSides => ({ state: "ok", reason: "", old: a === null ? null : file(a), new: b === null ? null : file(b), oldLink: "", newLink: "", token: "t" });
const show = (ls: PaneLine[]) => ls.map((l) => (l.kind === "gap" ? l.text : `${{ same: " ", old: "-", new: "+" }[l.kind]}${l.oldNo}/${l.newNo} ${l.text}`));

const A = "use x;\n\nimpl Pot {\n    fn fill(&self) {\n        a();\n    }\n\n    fn pour(&self) {}\n}\n";
const of = (a: string | null, b: string | null, name: string) => {
  const u = splitFile("a.rs", a, b);
  const c = u.changes.find((x) => (x.new ?? x.old)!.name === name)!;
  return { u, c, lines: paneLines(c, u, sides(a, b)) };
};

describe("the lines of a change", () => {
  it("shows the whole declaration with the removed line in its place", () => {
    const { lines, c, u } = of(A, "// top\n" + A.replace("a();", "b();"), "fill");
    expect(show(lines)).toEqual([" 4/5     fn fill(&self) {", "-5/0         a();", "+0/6         b();", " 6/7     }"]);
    expect(placeOf(lines, c, u)).toBe(6);
  });
  it("shows a container without what it holds", () => {
    const { lines } = of(A, A.replace("impl Pot {", "impl Pot where u8: Copy {"), "Pot");
    expect(show(lines).filter((l) => l.startsWith("…"))).toEqual(["… 선언 2개"]);
    expect(show(lines).some((l) => l.includes("fn fill"))).toBe(false);
  });
  it("counts what stands in each gap of a container", () => {
    const text = (x: string) => `impl${x} P {\n${Array.from({ length: 60 }, (_, i) => `// ${i}\n\nfn a${i}() {}\n`).join("")}}\n`;
    const u = splitFile("a.rs", text(""), text("<T>")), c = u.changes.find((x) => x.new!.kind === "impl")!;
    const lines = paneLines(c, u, sides(text(""), text("<T>")));
    expect(lines.filter((l) => l.text === "… 선언 1개").length).toBe(60);
  });
  it("puts a removed declaration's code at its old neighbour", () => {
    const { lines, c, u } = of(A, A.replace("\n    fn pour(&self) {}\n", ""), "pour");
    expect(show(lines)).toEqual(["-8/0     fn pour(&self) {}"]);
    expect(placeOf(lines, c, u)).toBe(6);
  });
  it("leaves out long same runs of a file without declarations", () => {
    const a = Array.from({ length: 30 }, (_, i) => `l${i + 1}`);
    const b = a.map((l) => (l === "l15" ? "X" : l));
    expect(show(hunks(diffLines(a, b, 1, 1)))).toEqual([
      "… 같은 줄 11개", " 12/12 l12", " 13/13 l13", " 14/14 l14", "-15/0 l15", "+0/15 X", " 16/16 l16", " 17/17 l17", " 18/18 l18", "… 같은 줄 12개",
    ]);
  });
  it("shows nothing of what a link points at", () => {
    const s = { ...sides("a\n", "secret\n"), oldLink: "x", newLink: "/etc" };
    expect(paneLines(null, null, s)).toEqual([]);
    expect(paneLines(null, null, { ...s, oldLink: "", newLink: "" }).length).toBeGreaterThan(0); // control
  });
});

describe("colours", () => {
  it("gives every line its text back, coloured from the whole", () => {
    const text = "/* a\nfn no() {} */\nfn yes() { \"s\" }\n/// doc\r\nfn d() {}";
    const p = new Painted(text, eagerLanguage("a.rs")!.support!.language);
    const lines = text.split(/\r\n?|\n/);
    lines.forEach((l, i) => expect(p.line(i + 1, l).map((x) => x.text).join("")).toBe(l));
    expect(p.line(2, lines[1]).length).toBe(1); // all of it is comment
    expect(p.line(3, lines[2]).length).toBeGreaterThan(3);
    expect(p.line(4, lines[3])[0].cls).toBe("cm-doc-comment");
  });
  it("draws a very long line in few pieces, and says what it leaves out", () => {
    const js = "f(1);".repeat(150_000), text = `fn a() {}\n${js}\n`, lang = eagerLanguage("a.rs")!.support!.language;
    const p = new Painted(text.slice(0, 400_000), lang).line(2, js);
    expect(p.length).toBeLessThan(1002);
    expect(p.map((x) => x.text).join("")).toBe(js.slice(0, 10_000) + " … 이 줄의 뒤 740,000자는 그리지 않았습니다");
    // what cannot be seen is still told, without an element for each
    expect(new Painted("", null).line(1, "a".repeat(1000) + "\u202e".repeat(2000)).map((x) => x.text).join("")).toBe("a".repeat(1000) + "•202e".repeat(40) + "•".repeat(1960));
  });
  it("leaves code nested too deep for the stack without colours", () => {
    const deep = "(".repeat(100_000), p = new Painted(`fn a() { ${deep}`, eagerLanguage("a.rs")!.support!.language);
    expect(p.line(1, "fn a() { " + deep).map((x) => x.text).join("").startsWith("fn a() { ((")).toBe(true);
  });
  it("shows signs that hide or turn text", () => {
    expect(plain("a\u202eb<b>", "")).toEqual([{ text: "a", cls: "" }, { text: "•202e", cls: "hidden-char" }, { text: "b<b>", cls: "" }]);
  });
  it("but not what makes one picture of two emoji", () => {
    const shown = (s: string) => plain(s, "").filter((x) => x.cls === "hidden-char").map((x) => x.text);
    for (const s of ["👩\u200d💻", "👨\u200d👩\u200d👧", "👩🏽\u200d💻", "🏳\ufe0f\u200d🌈", "❤\ufe0f\u200d🔥", "🧑\u200d⚕\ufe0f"]) expect([shown(s), dotted(s)], s).toEqual([[], s]);
    for (const [s, n] of [["a\u200db", 1], ["👩\u200da", 1], ["a\u200d💻", 1], ["👩\u200d\u200d💻", 2], ["👩\u200d", 1], ["\u200d💻", 1], ["👩\u200c💻", 1], ["👩\u200d💻\u200d", 1]] as const) expect(shown(s).length, s).toBe(n);
  });
});

describe("from a commit to the file of now", () => {
  const { c } = of(A, A.replace("a();", "b();"), "fill"), then = A.replace("a();", "b();");
  const go = (now: string) => placeNow("a.rs", c, 5, then, now);
  it("the same line, the declaration, or the top of the file, and says which", () => {
    expect(go(then)).toEqual({ line: 5, found: true, differs: false });
    expect(go(then.replace(/\n/g, "\r\n")).differs).toBe(false); // git may have changed the line ends
    expect(go("// new\n" + then)).toEqual({ line: 6, found: true, differs: true });
    expect(go("// new\n" + A.replace("a();", "z();"))).toEqual({ line: 5, found: true, differs: true }); // where fn fill begins
    expect(go("fn other() {}\n")).toEqual({ line: 1, found: false, differs: true });
    expect(placeNow("a.rs", c, 1, null, then)).toEqual({ line: 4, found: true, differs: true }); // taken out by the commit, there again
  });
  it("a text without declarations goes by its line", () => {
    const u = splitFile("a.md", "a\nb\n", "a\nc\n").changes[0];
    expect(placeNow("a.md", u, 2, "a\nc\n", "x\na\nc\n")).toEqual({ line: 3, found: true, differs: true });
    expect(placeNow("a.md", u, 2, "a\nc\n", "x\n")).toEqual({ line: 1, found: false, differs: true });
  });
});

describe("a kept text that is not the one that was read", () => {
  const marks = (text: string) => ({ "fn b": { hashes: [splitFile("a.rs", null, text).changes.find((c) => c.key === "fn b")!.new!.hash], base: "b" } });
  it("is not used for a declaration that is gone", () => {
    const read = "fn a() {}\nfn b() { 1 }\n", now = "fn a() {}\n", u = splitFile("a.rs", now, now), m = marks(read);
    const [row] = rowsOf(u, m, "b", "t");
    const go = (kept: string) => sinceView("a.rs", row, m["fn b"].hashes, kept, u, sides(now, now));
    expect([row.state, typeof go(read), typeof go(read.replace("1", "2")), typeof go(now)]).toEqual(["gone", "object", "string", "string"]);
  });
  it("nor for a file that is one row", () => {
    const [row] = rowsOf(null, { "": { hashes: [sha256("a\n")], base: "b" } }, "b", sha256("c\n"));
    const go = (kept: string | null, s = sides("x\n", "c\n")) => sinceView("a.txt", row, [sha256("a\n")], kept, null, s);
    expect([row.state, typeof go("a\n"), typeof go("b\n"), typeof go(null)]).toEqual(["again", "object", "string", "string"]);
    expect(go("a\n", { ...sides("x\n", "c\n"), newLink: "/etc/x" })).toContain("글이 아니라"); // what a link points at is not compared
  });
});

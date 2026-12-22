import { describe, expect, it } from "vitest";
import type { ChangeSides, FileData } from "./bridge/types";
import { hunks, paneLines, placeOf, type PaneLine } from "./changeview";
import { diffLines } from "./linediff";
import { Painted, plain } from "./paint";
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
    expect(new Painted("", null).line(1, "a".repeat(1000) + "\u202e".repeat(2000)).map((x) => x.text).join("")).toBe("a".repeat(1000) + "•202e".repeat(2000));
  });
  it("leaves code nested too deep for the stack without colours", () => {
    const deep = "(".repeat(100_000), p = new Painted(`fn a() { ${deep}`, eagerLanguage("a.rs")!.support!.language);
    expect(p.line(1, "fn a() { " + deep).map((x) => x.text).join("").startsWith("fn a() { ((")).toBe(true);
  });
  it("shows signs that hide or turn text", () => {
    expect(plain("a\u202eb<b>", "")).toEqual([{ text: "a", cls: "" }, { text: "•202e", cls: "hidden-char" }, { text: "b<b>", cls: "" }]);
  });
});

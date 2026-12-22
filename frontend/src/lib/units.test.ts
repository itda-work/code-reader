import { describe, expect, it } from "vitest";
import { MAX_TEXT, splitFile, TooLarge, unitLabel, type FileUnits, type Unit } from "./units";

/** The changes in one line each; "?" is a guess. */
const list = (f: FileUnits) => f.changes.filter((c) => c.cls !== "same" || c.moved).map((c) =>
  `${c.cls}${c.moved ? "+moved" : ""}${c.renamedFrom ? `(${c.renamedFrom})` : ""}${c.unsure ? "?" : ""} ${c.key}`);
const show = (path: string, old: string | null, now: string | null) => list(splitFile(path, old, now));
const unit = (path: string, text: string, key: string, nth = 1): Unit => {
  const u = splitFile(path, null, text).changes.map((c) => c.new!).find((x) => x.key === key && x.ordinal === nth);
  if (!u) throw new Error("no unit " + key);
  return u;
};
/** An edit that must take place. */
const edit = (s: string, a: string | RegExp, b: string | ((m: string) => string)) => {
  const out = s.replace(a, b as string);
  if (out === s) throw new Error("no edit: " + a);
  return out;
};

const RS = `use std::fmt;

pub struct Pot { size: u8 }

impl Pot {
    /// Pour some.
    #[inline]
    pub fn pour(&self, n: u8) -> u8 {
        self.size - n
    }

    pub fn fill(&mut self) {
        self.size = 9;
    }
}

fn brew(p: &Pot) -> u8 {
    fn inner(x: u8) -> u8 { x + 1 }
    inner(p.pour(1))
}
`;
const PY = `"""tea"""
import os

LIMIT = 3

@route("/a")
def pour(n):
    """Pour."""
    if n:
        n += 1
        log(n)
    return n


class Pot:
    size = 1

    @property
    def full(self):
        return self._f

    @full.setter
    def full(self, v):
        self._f = v

main()
`;

describe("units of one text", () => {
  const spans = (path: string, s: string) => splitFile(path, null, s).changes.map(({ new: u }) => `${u!.key} ${u!.from}-${u!.to} ${u!.own.map((r) => r.join("-"))}`);

  it("Rust: keys, lines with docs and attributes, own lines without the children", () => {
    expect(spans("a.rs", RS)).toEqual([
      "imports 1-1 1-1",
      "struct Pot 3-3 3-3",
      "impl Pot 5-15 5-5,15-15",
      "impl Pot › fn pour 6-10 6-10",
      "impl Pot › fn fill 12-14 12-14",
      "fn brew 17-20 17-20",
    ]);
  });

  it("Python", () => {
    expect(spans("a.py", PY)).toEqual([
      "top level 1-26 1-1,26-26",
      "imports 2-2 2-2",
      "variable LIMIT 4-4 4-4",
      "def pour 6-12 6-12",
      "class Pot 15-24 15-16",
      "class Pot › def full 18-20 18-20",
      "class Pot › def full 22-24 22-24",
    ]);
  });

  it("names, labels and containers", () => {
    const s = `const _: () = ();\nunsafe extern "C" { fn puts(); }\nextern { fn gets(); }\nimpl<T: X> Show for Box<T> where T: Y { type Out = u8; }\nmod a { mod b { static N: u8 = 1; } }\nmacro_rules! m { () => {} }\nm!(x);\n`;
    const all = splitFile("a.rs", null, s).changes.map((c) => c.new!);
    expect(all.map((u) => [...u.container, unitLabel(u)].join(" / "))).toEqual([
      "const _", 'extern "C"', 'extern "C" / fn puts', "extern", "extern / fn gets", "impl Show for Box<T>", "impl Show for Box<T> / type Out",
      "mod a", "mod a / mod b", "mod a / mod b / static N", "macro m", "macro call m!",
    ]);
  });

  it("comments go with the declaration they stand at", () => {
    const rs = "//! about the file\n\n// free\n\n// joined\nfn a() {} // tail\n// next\nfn b() {}\n";
    expect(spans("a.rs", rs)).toEqual(["top level 1-3 1-3", "fn a 5-6 5-6", "fn b 7-8 7-8"]);
    const py = "class A:\n    def f(self):\n        pass\n        # deep\n    # g's\n    def g(self): pass\n";
    expect(spans("a.py", py)).toEqual(["class A 1-6 1-1", "class A › def f 2-4 2-4", "class A › def g 5-6 5-6"]);
  });

  it("a text without a parser is one unit", () => {
    const f = splitFile("a.txt", null, "one\ntwo\n");
    expect([f.parsed, f.broken, f.changes.length, f.changes[0].key, unitLabel(f.changes[0].new!)]).toEqual([false, false, 1, "file", "파일 전체"]);
    expect(f.changes[0].new).toMatchObject({ from: 1, to: 2, own: [[1, 2]] });
  });

  it("an empty file that comes or goes is still something to read", () => {
    for (const p of ["__init__.py", "a.rs", "a.txt"]) {
      expect(show(p, null, "").length).toBe(1);
      expect(show(p, "", null).length).toBe(1);
      expect(show(p, "", "")).toEqual([]);
    }
  });

  it("parsers do not lose the neighbours of syntax they do not know", () => {
    for (const s of ["fn x() { match a { 7.. => {}, _ => {} } }", 'fn x() { let c = c"abc"; }', "fn x() { let c = async |a| a; }"]) {
      const keys = splitFile("a.rs", null, `fn before() {}\n${s}\nfn after() {}\n`).changes.map((c) => c.key);
      expect(keys).toEqual(["fn before", "fn x", "fn after"]);
    }
    for (const s of ['def x(): return t"{a}"', "def x(): return a[*b]", "class x[T = int]: pass", "@a.b[c](d)\ndef x(): pass"]) {
      const keys = splitFile("a.py", null, `def before(): pass\n${s}\ndef after(): pass\n`).changes.map((c) => c.key);
      expect(keys).toEqual(expect.arrayContaining(["def before", "def after"]));
    }
  });
});

describe("changes in Rust", () => {
  const one = "#[cfg(unix)]\nfn os() -> u8 { 1 }\n", two = "#[cfg(windows)]\nfn os() -> u8 { 2 }\n";
  const swap = (s: string) => edit(s, /(    \/\/\/ Pour[\s\S]*?\n    }\n)\n(    pub fn fill[\s\S]*?\n    }\n)/, "$2\n$1");
  it.each<[string, string, string, string[]]>([
    ["nothing", RS, RS, []],
    ["a body: only that method", RS, edit(RS, "size - n", "size + n"), ["changed impl Pot › fn pour"]],
    ["a method added: not the impl", RS, edit(RS, "    pub fn fill", "    pub fn drain(&mut self) { self.size = 0; }\n\n    pub fn fill"), ["added impl Pot › fn drain"]],
    ["a method added last", RS, edit(RS, "= 9;\n    }\n", "= 9;\n    }\n\n    fn last() {}\n"), ["added impl Pot › fn last"]],
    ["a method removed", RS, edit(RS, /\n    pub fn fill[\s\S]*?\n    }\n/, ""), ["removed impl Pot › fn fill"]],
    ["a doc comment", RS, edit(RS, "Pour some.", "Pour a little."), ["comment impl Pot › fn pour"]],
    ["an attribute", RS, edit(RS, "#[inline]", "#[inline(always)]"), ["changed impl Pot › fn pour"]],
    ["wrapped again", RS, edit(RS, "(&self, n: u8) -> u8 {\n        self.size - n", "(\n        &self,\n        n: u8\n    ) -> u8 {\n        self.size-n"), ["whitespace impl Pot › fn pour"]],
    ["line ends and byte order mark", RS, "\uFEFF" + RS.replace(/\n/g, "\r\n"), []],
    ["a nested fn belongs to the outer one", RS, edit(RS, "x + 1", "x + 2"), ["changed fn brew"]],
    ["methods swapped", RS, swap(RS), ["same+moved impl Pot › fn fill"]],
    ["renamed", RS, edit(RS, "fn brew", "fn steep"), ["changed(brew) fn steep"]],
    ["wrapped in a mod", RS, edit(RS, /fn brew[\s\S]*/, (m) => "mod tea {\n" + m.replace(/^(?=.)/gm, "    ") + "}\n"), ["added mod tea", "same+moved mod tea › fn brew"]],
    ["the impl gets a bound", RS, edit(RS, "impl Pot {", "impl Pot where u8: Copy {"), ["changed impl Pot"]],
    ["an import", RS, edit(RS, "fmt;", "fmt;\nuse std::io;"), ["changed imports"]],
    ["a comment that looks the same", RS, edit(RS, "Pour some", "Pour\u200b some"), ["comment impl Pot › fn pour"]],
    ["a no-break space instead of indentation in a comment", "/* a\n  b */\nfn f() {}\n", "/* a\n\u00a0 b */\nfn f() {}\n", ["comment fn f"]],
    ["the second cfg variant", one + two, one + edit(two, "2", "3"), ["changed fn os"]],
    ["a cfg variant put in front", one + two, "#[cfg(target_os = \"macos\")]\nfn os() -> u8 { 0 }\n" + one + two, ["added fn os"]],
    ["another impl put in front", "impl A {\n fn a(&self) {}\n}\n", "impl A {\n fn z(&self) {}\n}\nimpl A {\n fn a(&self) {}\n}\n", ["added impl A", "added impl A › fn z"]],
    ["a method goes to another impl of the type", "impl A {\n fn a() {}\n fn b() {}\n}\n#[cfg(x)]\nimpl A {\n fn c() {}\n}\n", "impl A {\n fn a() {}\n}\n#[cfg(x)]\nimpl A {\n fn b() {}\n fn c() {}\n}\n", ["same+moved impl A › fn b"]],
    ["macros", "macro_rules! m { () => { fn x() {} } }\nm!(one);\nm!(two);\n", "macro_rules! m { () => { fn x() { } } }\nm!(one);\nm!(three);\n", ["whitespace macro m", "changed macro call m!"]],
    ["in a raw string", 'const Q: &str = r#"// { a"#;\n', 'const Q: &str = r#"// { b"#;\n', ["changed const Q"]],
    ["blanks in a string", 'const Q: &str = "a b";\n', 'const Q: &str = "a  b";\n', ["changed const Q"]],
    ["a comment goes to another line", "fn f() {\n  // safe\n  a();\n  b();\n}\n", "fn f() {\n  a();\n  // safe\n  b();\n}\n", ["comment fn f"]],
    ["code commented out", "fn f() {\n  a();\n  b();\n}\n", "fn f() {\n  a();\n  // b();\n}\n", ["changed fn f"]],
    ["a use goes past a fn", "use a::b;\nfn f() {}\n", "fn f() {}\nuse a::b;\n", ["same+moved fn f"]],
    ["a blank line inside a fn", "fn f() {\n  a();\n  b();\n}\n", "fn f() {\n  a();\n\n  b();\n}\n", ["whitespace fn f"]],
  ])("%s", (_, old, now, want) => {
    expect(show("a.rs", old, now)).toEqual(want);
  });

  it("a carriage return on its own is not a line break to Rust: code hidden behind it is a change", () => {
    expect(show("a.rs", "fn f() {\n // x\r evil();\n}\n", "fn f() {\n // x\n evil();\n}\n")).toEqual(["changed fn f"]);
  });

  it("a removed unit follows its old neighbour", () => {
    const f = splitFile("a.rs", "fn a() {}\nfn b() {}\nfn c() {}\nfn d() {}\n", "fn a() {}\nfn n() { new(1, 2, 3); }\nfn d() {}\n");
    expect(f.changes.map((c) => c.cls + " " + c.key)).toEqual(["same fn a", "removed fn b", "removed fn c", "added fn n", "same fn d"]);
    expect(show("a.rs", "fn a() {}\nfn b() {}\n", "fn b() {}\n")).toEqual(["removed fn a"]);
    expect(show("a.rs", RS, null).length).toBe(6);
  });
});

describe("changes in Python", () => {
  it.each<[string, string, string, string[]]>([
    ["indentation that changes the meaning", PY, edit(PY, "        log(n)", "    log(n)"), ["changed def pour"]],
    ["all indented by 2", PY, edit(PY, /^( +)/gm, (m) => " ".repeat(m.length / 2)), ["def pour", "class Pot", "class Pot › def full", "class Pot › def full"].map((k) => "whitespace " + k)],
    ["a docstring", PY, edit(PY, "Pour.", "Pour it."), ["comment def pour"]],
    ["a decorator", PY, edit(PY, '"/a"', '"/b"'), ["changed def pour"]],
    ["the setter, not the getter", PY, edit(PY, "= v", "= bool(v)"), ["changed class Pot › def full"]],
    ["a class attribute", PY, edit(PY, "size = 1", "size = 2"), ["changed class Pot"]],
    ["a method added last: not the one before it", PY, edit(PY, "= v\n", "= v\n\n    def last(self): pass\n"), ["added class Pot › def last"]],
    ["a top level call", PY, edit(PY, "main()", "main(1)"), ["changed top level"]],
    ["a constant", PY, edit(PY, "LIMIT = 3", "LIMIT = 4"), ["changed variable LIMIT"]],
    ["a class renamed", PY, edit(PY, "class Pot", "class Jar"), ["changed(Pot) class Jar", "same+moved class Jar › def full", "same+moved class Jar › def full"]],
    ["a line that ends in a backslash", PY, edit(PY, "n += 1", "n += \\\n            1"), ["whitespace def pour"]],
    ["type: ignore taken off", "def f():\n    a()  # type: ignore\n", "def f():\n    a()\n", ["comment def f"]],
    ["type: ignore goes to its own line", "def f():\n    a()  # type: ignore\n    b()\n", "def f():\n    a()\n    # type: ignore\n    b()\n", ["comment def f"]],
    ["bodies of two branches swapped", "if A:\n    def g(): return 1\nelse:\n    def g(): return 2\n", "if A:\n    def g(): return 2\nelse:\n    def g(): return 1\n", ["changed def g", "changed def g"]],
    ["the same def in another branch", "if A:\n    def g(): return 1\nelse:\n    x = 1\n", "if A:\n    x = 1\nelse:\n    def g(): return 1\n", ["changed top level", "changed def g"]],
    ["blanks in an f-string", 'def f(): return f"{a } b"\n', 'def f(): return f"{a}  b"\n', ["changed def f"]],
    ["a line break that parts a statement in two", "def f():\n    x = 1 \\\n    - y\n", "def f():\n    x = 1\n    - y\n", ["changed def f"]],
    ["a call goes before the def", "def f():\n    pass\nf()\n", "f()\ndef f():\n    pass\n", ["same+moved top level"]],
    ["two defs of one name change places: the later one counts", "def f(): return 1\ndef f(): return 2\n", "def f(): return 2\ndef f(): return 1\n", ["same+moved def f"]],
  ])("%s", (_, old, now, want) => {
    expect(show("a.py", old, now)).toEqual(want);
  });
});

describe("texts that do not parse are guesses", () => {
  it.each<[string, string, string, string]>([
    ["half-typed let", "a.rs", RS, edit(RS, "self.size = 9;", "self.size = 9;\n        let x =")],
    ["missing brace", "a.rs", RS, edit(RS, "self.size = 9;\n    }", "self.size = 9;")],
    ["no-break space in code", "a.rs", RS, edit(RS, "size - n", "size\u00a0- n")],
    ["open string", "a.rs", RS, edit(RS, "x + 1", '"x\\"')],
    ["open nested comment", "a.rs", RS, edit(RS, "fn brew", "/* a /* b */ fn brew")],
    ["missing colon", "a.py", PY, edit(PY, "def pour(n):", "def pour(n)")],
    ["open bracket", "a.py", PY, edit(PY, "log(n)", "log(n")],
    ["open triple quote", "a.py", PY, edit(PY, '"""Pour."""', '"""Pour.')],
  ])("%s", (_, path, good, bad) => {
    for (const f of [splitFile(path, good, bad), splitFile(path, bad, good)]) {
      expect([f.parsed, f.broken]).toEqual([true, true]);
      const said = f.changes.filter((c) => c.cls !== "same" || c.moved);
      expect(said.length).toBeGreaterThan(0);
      expect(said.every((c) => c.unsure)).toBe(true);
    }
    expect(splitFile(path, good, good).broken).toBe(false); // control
  });

  it("deep nesting ends, as a guess", () => {
    for (const deep of ["mod a {\n".repeat(20_000) + "}\n".repeat(20_000), `fn f() { ${"(\n".repeat(20_000)}1${")\n".repeat(20_000)} }`]) {
      const f = splitFile("a.rs", "fn f() {}\n", deep);
      expect(f.broken && list(f).length > 0 && f.changes.length < 100).toBe(true);
    }
    const f = splitFile("a.rs", null, "mod a {".repeat(100) + "}".repeat(100));
    expect([f.parsed, f.broken, f.changes.length]).toEqual([true, false, 51]); // control
  });

  it("without the stack to split a file it is one unit, and says so", () => {
    const body = `fn f() { ${"(".repeat(500)}1${")".repeat(500)} }`;
    // call it with the stack all but used up, a little more of it each time
    const deep = (): FileUnits => {
      try {
        return deep();
      } catch {
        return splitFile("a.rs", "fn f() {}\n", body);
      }
    };
    splitFile("a.rs", "", body);
    const f = deep();
    expect([f.parsed, f.broken, list(f)]).toEqual([false, true, ["changed file"]]);
  });

  it("more than 200 units of one key: the rest are guesses; many more, and it is not split", () => {
    const calls = (x: string, n: number) => Array.from({ length: n }, (_, i) => `m!(${x}${i});\n`).join("");
    const f = splitFile("a.rs", calls("a", 300), calls("b", 300));
    expect([f.changes.length, f.changes.filter((c) => !c.unsure).length]).toEqual([300, 200]);
    expect(() => splitFile("a.rs", calls("a", 301), calls("b", 301))).toThrow(TooLarge);
  });
});

describe("a text made to hold the screen does not", () => {
  // each of these took seconds or minutes when it was made: the time grew with the square
  const n = 400_000, many = (k: number, f: (i: number) => string) => Array.from({ length: k }, (_, i) => f(i)).join("");
  it.each<[string, string, string]>([
    ["blanks inside a line", "a.txt", `a${" ".repeat(n)}b\n`],
    ["blanks in a comment", "a.rs", `/* a\n${many(25, () => " ".repeat(16_000) + "b\n")}*/\nfn a() {}\n`],
    ["backslashes in a string", "a.rs", `const A: &str = "\n${many(25, () => "\\\\".repeat(8000) + "n\n")}";\n`],
    ["a long name with many children", "a.rs", `mod ${"m".repeat(19_000)} {\n${many(9000, (i) => `fn a${i}() {}\n`)}}\n`],
    ["long names in long names", "a.rs", many(20, (i) => `mod ${"m".repeat(15_000)}${i} {\n`) + many(5000, (i) => `fn a${i}() {}\n`) + "}\n".repeat(20)],
    ["many branches", "a.py", "if a:\n  def f(): pass\n" + many(8000, (i) => `elif ${"b".repeat(20)}${i}:\n  def g${i}(): pass\n`)],
    ["a comment before each of many strings", "a.py", "# c\n".repeat(20_000) + '"a"\n'.repeat(20_000)],
  ])("%s", (_, path, text) => {
    const t = performance.now();
    splitFile(path, null, text);
    expect(performance.now() - t).toBeLessThan(1500);
  });

  it("a key stays short and its own, also of names that begin alike", () => {
    const long = "m".repeat(4000), text = (n: number) => many(15, (i) => `mod ${long}${i} {\n`) + `fn ${long}x() { ${n} }\nfn ${long}y() {}\n` + "}\n".repeat(15);
    const f = splitFile("a.rs", text(1), text(2));
    const keys = f.changes.map((c) => c.key);
    expect([keys.length, new Set(keys).size, list(f).length]).toEqual([17, 17, 1]);
    for (const k of keys) expect(new TextEncoder().encode(k).length).toBeLessThan(4096); // the core refuses more
    expect(splitFile("a.rs", null, text(1)).changes.map((c) => c.key)).toEqual(keys);
    // cut between the halves of a sign, it would come back from the core as another key
    const wide = [0, 1].map((k) => splitFile("a.rs", null, `impl A<"${"a".repeat(k)}${"\u{1f375}".repeat(400)}"> {}\n`).changes[0].key);
    expect(wide.map((k) => JSON.parse(JSON.stringify(new TextDecoder().decode(new TextEncoder().encode(k)))))).toEqual(wide);
  });

  it("too large a text, line or number of declarations is not split", () => {
    const why = (text: string, path = "a.rs") => {
      try {
        return splitFile(path, null, text).parsed;
      } catch (e) {
        if (e instanceof TooLarge) return e.message;
        throw e;
      }
    };
    const fits = "// a\n".repeat(MAX_TEXT / 5);
    expect([why(fits), why(fits + "\n")]).toEqual([true, "글이 500,000자를 넘어"]);
    expect([why("//" + "a".repeat(19_998)), why("//" + "a".repeat(19_999))]).toEqual([true, "한 줄이 20,000자를 넘어"]);
    expect([why(many(10_000, (i) => `fn a${i}() {}\n`)), why(many(10_001, (i) => `fn a${i}() {}\n`))]).toEqual([true, "선언이 10,000개를 넘어"]);
    expect(why(fits + "\n", "a.txt")).toBe(false); // no parser, no split, no limit
  });
});

describe("what differs in the file and in no declaration", () => {
  const e = (a: string | null, b: string | null) => splitFile("a.rs", a, b).edges;
  it("is told, also next to other changes", () => {
    const more = edit(RS, "size - n", "size + n"), crlf = (s: string) => s.replace(/\n/g, "\r\n");
    expect([e(RS, more), e(RS, "\uFEFF" + more), e("\uFEFF" + RS, more), e(RS, crlf(more)), e(crlf(RS), more), e(RS, crlf(RS) + "\n"), e(RS, "\uFEFF" + crlf(RS))])
      .toEqual(["", "bom+", "bom-", "crlf", "lf", "mixed", "bom+,crlf"]);
    expect([e(null, "\uFEFF" + RS), e(RS, null), e("", RS)]).toEqual(["", "", ""]);
  });
});

describe("hashes", () => {
  const K = "impl Pot › fn pour";
  const h = (s: string) => unit("a.rs", s, K).hash, raw = (s: string) => unit("a.rs", s, K).rawHash;

  it("stay when only the surroundings or blanks change", () => {
    for (const s of [
      "// hi\n\n\n" + RS, "\uFEFF" + RS, RS.replace(/\n/g, "\r\n"), edit(RS, "size - n", "size  -  n"), edit(RS, "= 9", "= 8"),
      edit(RS, "impl Pot {", "impl Pot {\n    fn z() {}\n"), edit(RS, "impl Pot", "fn half(\n\nimpl Pot"),
    ]) expect(h(s)).toBe(h(RS));
    expect(raw(edit(RS, "size - n", "size  -  n"))).not.toBe(raw(RS));
    expect(raw("// hi\n" + RS)).toBe(raw(RS));
  });

  it("of a container stay when its children come and go", () => {
    for (const [path, s, key, more] of [
      ["a.rs", RS, "impl Pot", edit(RS, "= 9;\n    }\n", "= 9;\n    }\n\n    fn last() {}\n")],
      ["a.py", PY, "class Pot", edit(PY, "= v\n", "= v\n\n    def last(self): pass\n")],
    ]) {
      expect(unit(path, more, key).hash).toBe(unit(path, s, key).hash);
      expect(unit(path, more, key).to).toBeGreaterThan(unit(path, s, key).to); // control: it is there
    }
  });

  it("change with code, strings, comments and attributes", () => {
    const all = [RS, edit(RS, "size - n", "size + n"), edit(RS, "some", "none"), edit(RS, "    #[inline]\n", ""), edit(RS, "size - n", 'size - "n"'), edit(RS, "size - n", 'size - " n"')].map(h);
    expect(new Set(all).size).toBe(all.length);
    expect(all.every((x) => /^[0-9a-f]{64}$/.test(x))).toBe(true);
  });

  it("no text passes for another by holding the marks of the hash input", () => {
    const f = (s: string) => unit("a.py", s, "def f").hash;
    expect(f("def f():\n    if a:\n        b\n    c\n")).not.toBe(f("def f():\n    if a:\n        b\n        c\n"));
    expect(f('def f(): "a"; "1:b"\n')).not.toBe(f('def f(): "a""1:b"\n'));
  });

  it("broken syntax elsewhere may change hash, but not rawHash", () => {
    const good = "def f():\n    '''Doc.'''\n    return 1\n\ndef g():\n    return 2\n", bad = good + "x = '''\n";
    expect(splitFile("a.py", good, bad).broken).toBe(true);
    expect(unit("a.py", bad, "def f").rawHash).toBe(unit("a.py", good, "def f").rawHash);
  });
});

// The promise behind the inbox: whatever an edit does to more than blanks, some
// unit says so. Lines of made-up files are dropped, doubled, moved and joined.
describe("no edit goes unsaid", () => {
  const more = {
    "a.rs": RS + "\nmod m {\n    // free\n\n    use super::*;\n    #[cfg(a)]\n    fn x() {}\n    m!(1);\n    #[cfg(b)]\n    fn x() {}\n}\nm!(2); // two\nuse a::b;\nstatic N: u8 = 1;\n",
    "a.py": PY + "\nif X:\n    import a\n    def f(): pass\nelse:\n    def f(): return 1\n    f()\n# end\nfrom b import f\ndef f():\n    pass\n    # deep\nx = 1; y = 2\n",
  };
  it.each(Object.entries(more))("%s", (path, text) => {
    expect(splitFile(path, text, text).broken).toBe(false);
    let seed = 7;
    const pick = (n: number) => (seed = (seed * 48271) % 2147483647) % n;
    const ink = (s: string) => s.replace(/[ \t\n]+/g, "");
    let seen = 0, clean = 0;
    for (let i = 0; i < 1500; i++) {
      const l = text.split("\n");
      for (let n = 1 + pick(2); n; n--) {
        const a = pick(l.length), b = pick(l.length);
        [
          () => l.splice(a, 1),
          () => l.splice(b, 0, l[a]),
          () => l.splice(b, 0, ...l.splice(a, 1 + pick(5))),
          () => (l[a] = l[a].replace(/\w/, "q")),
        ][pick(4)]();
      }
      const now = l.join("\n");
      if (ink(now) === ink(text)) continue;
      seen++;
      const f = splitFile(path, text, now);
      if (!f.broken) clean++;
      if (!list(f).length) throw new Error("nothing said about:\n" + now);
    }
    expect(seen).toBeGreaterThan(1000);
    expect(clean).toBeGreaterThan(200); // control: not all of them were broken texts
  });
});

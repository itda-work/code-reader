// The hover box's content, on a made-up document (../fakedom.ts); how it opens
// and closes needs the real one.
import { beforeAll, describe, expect, it } from "vitest";
import type { Location, Problem } from "../bridge/types";
import { El, fakeDocument, Node_, show } from "../fakedom";

let draw: typeof import("./hoverRender"), doc: typeof import("./docRender");
beforeAll(async () => {
  fakeDocument();
  draw = await import("./hoverRender");
  doc = await import("./docRender");
});

const inside: Location = { path: "src/pot.rs", start: { line: 7, col: 0 }, end: { line: 7, col: 3 } };
const library: Location = { outside: "~/lib/str.rs", source: { path: "/opt/rust/str.rs", label: "core", rel: "src/str.rs", lang: "rust" }, start: { line: 3, col: 0 }, end: { line: 3, col: 3 } };
const closed: Location = { outside: "/srv/x.rs", start: { line: 1, col: 0 }, end: { line: 1, col: 1 } };

const opened: [Location, boolean][] = [];
function box(text: string, more: { places?: Location[]; truncated?: boolean } = {}): El {
  const a = { text, lang: "rust", places: [], truncated: false, ...more };
  return draw.hoverDom(a, (to, side) => opened.push([to, side])) as unknown as El;
}
const tags = (e: El) => new Set(e.all().map((x) => x.tag));
const press = (e: El, more = {}) => (e as unknown as { onmousedown: (e: unknown) => void }).onmousedown?.({ button: 0, metaKey: false, altKey: false, preventDefault() {}, stopPropagation() {}, ...more });

describe("what the server says, as nodes", () => {
  it("signature, prose, table and list", () => {
    expect(show(box("```rust\nfn f()\n```\n\n---\n\n*a* `b`\n\n- c") as unknown as Node_)).toBe('<div .cm-doc-prose>[<pre .cm-doc-pre>["fn f()"] <hr>[] <p>[<em>["a"] " " <code .cm-doc-code>["b"]] <ul>[<li>[<p>["c"]]]]');
  });

  it("nothing in it loads, runs or is followed: letters only", () => {
    const text = [
      "<img src=x onerror=alert(1)> <b>b</b>", "<script>alert(1)</script>", "![그림](https://example.invalid/a.png)",
      "[웹](https://example.invalid/) <https://example.invalid/b>", "[글](javascript:alert(1)) [파일](file:///etc/hosts) [밖](/etc/hosts)",
    ].join("\n\n");
    const e = box(text);
    for (const t of tags(e)) expect(["p", "span", "code", "pre"], t).toContain(t);
    expect(e.textContent).toContain("<img src=x onerror=alert(1)>");
    expect(e.textContent).toContain("[그림: 그림] (https://example.invalid/a.png)");
    // a web address is read in the title, and none of these can be pressed
    const links = e.all().filter((x) => x.className.startsWith("cm-doc-other"));
    expect(links.map((l) => l.title)).toEqual(["https://example.invalid/", "javascript:alert(1)", "file:///etc/hosts", "/etc/hosts"]);
    expect(e.all().filter((x) => (x as any).onmousedown)).toEqual([]);
  });

  it("only a place the core named and lets open can be pressed", () => {
    const e = box("[A](place:0) [B](place:1) [C](place:2) [D](place:9) [E](place:0x1)", { places: [inside, library, closed] });
    const live = e.all().filter((x) => x.className === "cm-hover-link");
    expect(live.map((l) => [l.textContent, l.title, l.attrs.role])).toEqual([
      ["A", "src/pot.rs:7 (누르면 열기)", "button"], ["B", "저장소 밖 · core · src/str.rs:3 (누르면 열기)", "button"],
    ]);
    expect(e.all().filter((x) => x.className === "cm-doc-other").map((x) => [x.textContent, x.title])).toEqual([
      ["C", "저장소 밖 · /srv/x.rs:1 (열지 않음)"], ["D", ""], ["E", "place:0x1"],
    ]);
    opened.length = 0;
    press(live[0]);
    press(live[1], { metaKey: true, altKey: true });
    press(live[0], { button: 2 });
    expect(opened).toEqual([[inside, false], [library, true]]);
  });

  it("says when it is cut, and draws nothing for nothing", () => {
    expect(box("  \n ")).toBeNull();
    expect(box("a").textContent).toBe("a");
    expect(box("a", { truncated: true }).textContent).toContain("길어서 뒤를 줄였습니다");
    const long = box("가".repeat(draw.HOVER_MAX + 5));
    expect(long.textContent.length).toBe(draw.HOVER_MAX + "길어서 뒤를 줄였습니다".length);
  });
});

describe("letters that cannot be seen, or that turn the text around them", () => {
  const RLO = "\u202e", PDF = "\u202c", ZW = "\u200b", ZWJ = "\u200d", ZWNJ = "\u200c";
  const dots = (e: El) => e.all().filter((x) => x.className === "cm-doc-unseen").map((x) => x.dataset.dot);
  const all = [..."\u0000\u0007\u001f\u007f\u0085\u00ad\u061c\u200b\u200e\u200f\u2028\u2029\u202a\u202e\u2060\u2066\u2069\ufeff\ufffb"];
  it("are shown wherever text is drawn, and stay under what shows them", () => {
    for (const [name, text] of Object.entries({
      prose: `Reads ${RLO}gpj.exe${PDF} x`, mark: `**a${RLO}b${PDF}**`, list: `- a\n- ${RLO}b${PDF}`, cell: `| a${RLO} |\n|---|\n| ${PDF}b |`,
      "inline code": `\`a${RLO}b${PDF}\``, fence: "```rust\nconst A: &str = \"" + RLO + "x" + PDF + "\";\n```", "no language": "```\n" + RLO + "x" + PDF + "\n```",
      link: `[a${RLO}b${PDF}](https://example.invalid/)`, address: `<https://example.invalid/a${RLO}b${PDF}>`, picture: `![a${RLO}b${PDF}](x.png)`, tag: `<b ${RLO}>a${PDF}</b>`,
      escaped: `\\*${RLO}\\*${PDF}`, "too deep": ">".repeat(60) + ` ${RLO}x${PDF}`,
    })) {
      const e = box(text);
      expect(dots(e), name).toEqual(["•202e", "•202c"]);
      expect(e.textContent, name).toMatch(new RegExp(`${RLO}[^]*${PDF}`));
    }
    expect(dots(box(all.join("a")))).toEqual(all.map((c) => "•" + c.charCodeAt(0).toString(16)));
    expect(dots(box(all.join("a"))).length).toBe(19);
  });
  it("in a title they are written out, since nothing can be laid under them", () => {
    const [link] = box(`[a](https://example.invalid/${RLO}b)`).all().filter((x) => x.className.startsWith("cm-doc-other"));
    expect(link.title).toBe("https://example.invalid/•202eb");
  });
  it("what holds an emoji or a word together stays whole in running text, and is shown in code", () => {
    const words = `👨${ZWJ}👩${ZWJ}👧 می${ZWNJ}خواهم ♥\ufe0f`;
    expect(show(box(words) as unknown as Node_)).toBe(`<div .cm-doc-prose>[<p>[${JSON.stringify(words)}]]`);
    expect(dots(box("`a" + ZWJ + "b` " + "\n\n```rust\nlet a" + ZWNJ + "b = 1;\n```"))).toEqual(["•200d", "•200c"]);
  });
  it("control: text without them is one text node, as it was", () => {
    const e = doc.el("p", "", "가 a\tb\nc\r");
    expect(e.childNodes.length).toBe(1);
    expect(e.textContent).toBe("가 a\tb\nc\r");
    expect(dots(doc.el("p", "", `a${ZW}`) as unknown as El)).toEqual(["•200b"]);
  });
});

describe("text made to break the drawing", () => {
  const deep = (e: El): number => 1 + Math.max(0, ...e.childNodes.map((c) => (c instanceof El ? deep(c) : 0)));
  it("quotes in quotes stop at DEPTH, and the letters stay", () => {
    const e = box(">".repeat(15_000) + " 끝");
    expect(deep(e)).toBeLessThanOrEqual(doc.DEPTH + 3);
    expect(e.textContent).toContain("끝");
    // up to there each is a quote
    expect(box("> > > a").all().filter((x) => x.tag === "blockquote").length).toBe(3);
  });
  it("control: without the limit one call for each quote runs out of stack", () => {
    const walk = (n: import("@lezer/common").SyntaxNode): number => {
      let d = 0;
      for (let c = n.firstChild; c; c = c.nextSibling) d = Math.max(d, walk(c));
      return d + 1;
    };
    const tree = doc.parseMd(">".repeat(20_000) + " x")!;
    expect(() => walk(tree.topNode)).toThrow(RangeError);
  });
  it("what the parser itself cannot read is shown as it is", () => {
    const src = "*".repeat(19_000) + "a";
    const failing = { parse: () => { throw new RangeError("stack"); } } as never;
    expect(doc.parseMd(src, failing)).toBeNull();
    expect(() => doc.parseMd(src, { parse: () => { throw new TypeError("other"); } } as never)).toThrow(TypeError);
    // whichever way the real one goes, no letter is lost and nothing is thrown
    expect(box(src).textContent).toContain("a");
    expect(() => box("[".repeat(10_000) + "a" + "](b)".repeat(1000))).not.toThrow();
  });
});

describe("errors at the place", () => {
  const p = (message: string, more: Partial<Problem> = {}): Problem => ({ path: "a.rs", start: { line: 1, col: 0 }, end: { line: 1, col: 1 }, severity: "error", message, ...more });
  it("the worst first, each by its own word, the message as letters", () => {
    const e = draw.problemDom([p("없는 모듈", { missingModule: true }), p("w", { severity: "warning", code: "unused" }), p("<b>e</b>\n둘째 줄", { code: "E0308" })], "cargo check") as unknown as El;
    expect(e.childNodes.map((r) => (r as El).childNodes.map((c) => (c as El).textContent))).toEqual([
      ["오류", "<b>e</b>\n둘째 줄", "cargo check · E0308"], ["경고", "w", "cargo check · unused"], ["찾지 못한 모듈", "없는 모듈", "cargo check"],
    ].concat([["설치했는지, 이름이 맞는지 보세요."]]));
    expect([...tags(e)].sort()).toEqual(["b", "div", "span"]);
  });
  it("what a message or a code hides is shown", () => {
    const e = draw.problemDom([p("a\u202eb", { code: "E\u200b1" })], "cargo check") as unknown as El;
    expect(e.all().filter((x) => x.className === "cm-doc-unseen").map((x) => x.dataset.dot)).toEqual(["•202e", "•200b"]);
    expect(e.textContent).toContain("a\u202eb");
    // without a module that was not found nothing is said of one
    expect(e.textContent).not.toContain("설치");
  });
});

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
      ["오류", "<b>e</b>\n둘째 줄", "cargo check · E0308"], ["경고", "w", "cargo check · unused"], ["설치 안 된 모듈", "없는 모듈", "cargo check"],
    ]);
    expect([...tags(e)].sort()).toEqual(["b", "div", "span"]);
  });
});

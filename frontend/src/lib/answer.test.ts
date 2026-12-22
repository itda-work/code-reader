import { beforeAll, describe, expect, it, vi } from "vitest";
import type { CheckedPlace, Place } from "./bridge/types";
import { findCites } from "./cites";

// Just enough of a document for the drawing code: what it makes can be read
// back. The real one is in tools/e2e/chat.sh.
class Node_ {
  parentNode: El | null = null;
  constructor(readonly nodeType: number) {}
  remove() {
    if (this.parentNode) this.parentNode.childNodes.splice(this.parentNode.childNodes.indexOf(this), 1);
    this.parentNode = null;
  }
}
class Txt extends Node_ {
  constructor(public textContent: string) {
    super(3);
  }
}
class El extends Node_ {
  childNodes: Node_[] = [];
  className = "";
  title = "";
  dataset: Record<string, string> = {};
  attrs: Record<string, string> = {};
  onclick: (() => void) | null = null;
  constructor(readonly tag: string) {
    super(tag === "#fragment" ? 11 : 1);
  }
  get firstChild() {
    return this.childNodes[0] ?? null;
  }
  get textContent(): string {
    return this.childNodes.map((c) => (c as Txt | El).textContent).join("");
  }
  set textContent(s: string) {
    this.replaceChildren(new Txt(s));
  }
  append(...nodes: Node_[]) {
    for (const n of nodes) {
      if (n instanceof El && n.tag === "#fragment") {
        this.append(...n.childNodes.slice());
        continue;
      }
      n.remove();
      n.parentNode = this;
      this.childNodes.push(n);
    }
  }
  replaceChildren(...nodes: Node_[]) {
    for (const c of this.childNodes) c.parentNode = null;
    this.childNodes = [];
    this.append(...nodes);
  }
  setAttribute(k: string, v: string) {
    this.attrs[k] = v;
  }
  removeAttribute(k: string) {
    delete this.attrs[k];
  }
  all(): El[] {
    return this.childNodes.flatMap((c) => (c instanceof El ? [c, ...c.all()] : []));
  }
}

/** The tree as text; neighbouring text nodes are one. */
function show(n: Node_): string {
  if (n instanceof Txt) return JSON.stringify(n.textContent);
  const e = n as El;
  const kids: string[] = [];
  let run = "";
  for (const c of [...e.childNodes, null]) {
    if (c instanceof Txt) run += c.textContent;
    else {
      if (run) kids.push(JSON.stringify(run));
      run = "";
      if (c) kids.push(show(c));
    }
  }
  return `<${e.tag}${e.className ? " ." + e.className : ""}${"start" in e ? ` start=${(e as any).start}` : ""}>[${kids.join(" ")}]`;
}

let AnswerView: typeof import("./answer").AnswerView;
beforeAll(async () => {
  vi.stubGlobal("document", {
    documentElement: { style: {} }, // CodeMirror looks at it when loaded
    createElement: (t: string) => new El(t),
    createTextNode: (s: string) => new Txt(s),
    createDocumentFragment: () => new El("#fragment"),
  });
  ({ AnswerView } = await import("./answer"));
});

const hooks = { check: async () => [] as CheckedPlace[], open: () => {} };
function atOnce(text: string, h: { check: (p: Place[]) => Promise<CheckedPlace[]>; open: (p: CheckedPlace) => void } = hooks) {
  const v = new AnswerView(h);
  v.finish(text);
  return v;
}
const dom = (v: { dom: HTMLElement }) => v.dom as unknown as El;

const samples: Record<string, string> = {
  plain: "한 줄.\n\n두 번째 문단\n이어지는 줄 *강조* **굵게** `코드`.\n",
  headings: "# 하나\n글\n\n둘\n---\n\n셋\n===\n#### 넷 ####\n",
  "numbered list with gaps": "1. 하나\n\n2. 둘\n\n   둘에 딸린 글\n\n3. 셋\n\n끝\n",
  "bullets, nested, other marks": "- a\n  - b\n\n  - c\n\n- d\n* 다른 목록\n+ 또\n\n--\n",
  "a rule or a list": "- a\n\n---\n\n- b\n\n-\n\n--\n",
  "fences": "앞\n```rust\nfn a() {\n\n    let x = \"<b>\";\n}\n```\n뒤\n\n~~~\n```\n~~~\n\n    들여쓴 코드\n\n    둘\n\n끝",
  "a fence left open": "앞\n\n```python\ndef a():\n\n    return 1\n",
  "table": "| a | b |\n|---|---|\n| 1 | src/a.rs:3 |\n\n글\n| 아님\n",
  "quote": "> 하나\n이어짐\n\n> 둘\n>\n> - x\n",
  "links": "[나중][x]와 [여기](https://example.invalid/a) 그리고 [x], [그냥]\n\n글\n\n[x]: https://example.invalid/x\n",
  "html": "<div onclick=\"x()\">\n<b>글</b>\n</div>\n\n글 <img src=x onerror=alert(1)> <!-- 주석 --> &lt;b&gt; &#97;\n",
  "places with underscores": "pkg/__init__.py:12, __init__.py:3-5와 **a/__main__.py:7**.\n\n- __굵게__ _기울임_ my_mod/a_b.py:1\n",
  "places": "`src/a.rs:12`와 src/a.rs:12-18에서, (src/b.rs:3).\n\nsrc/a.rs:1",
};

describe("an answer that comes a letter at a time", () => {
  for (const [name, text] of Object.entries(samples)) {
    it(`is drawn like one that comes whole: ${name}`, () => {
      const want = show(dom(atOnce(text)));
      const v = new AnswerView(hooks);
      for (const c of text) {
        v.add(c);
        v.draw();
      }
      v.finish(text);
      expect(show(dom(v))).toBe(want);
    });
  }
  it("all in one text, too", () => {
    // without a link definition: with one everything is drawn anew at the end
    const text = Object.values(samples).filter((s) => !s.includes("def a") && !/^\[x\]:/m.test(s)).join("\n\n");
    const v = new AnswerView(hooks);
    for (let i = 0; i < text.length; i += 3) {
      v.add(text.slice(i, i + 3));
      v.draw();
    }
    v.finish(text);
    expect(show(dom(v))).toBe(show(dom(atOnce(text))));
  });
  it("does not draw finished blocks again", () => {
    const v = new AnswerView(hooks);
    v.add("하나\n\n둘\n\n셋");
    v.draw();
    const first = dom(v).childNodes[0], third = dom(v).childNodes[2];
    v.add("넷");
    v.draw();
    expect(dom(v).childNodes[0]).toBe(first);
    expect(dom(v).childNodes[2]).not.toBe(third);
    expect(dom(v).textContent).toBe("하나둘셋넷");
  });
});

describe("what an answer can put on the screen", () => {
  const made = new Set(["div", "p", "ul", "ol", "li", "blockquote", "pre", "code", "span", "em", "strong", "s", "br", "hr", "table", "tr", "th", "td"]);
  const nasty = [
    `<script>alert(1)</script>`, `<img src="https://example.invalid/i" onerror="alert(1)">`, `![그림](https://example.invalid/i.png)`,
    `[글](javascript:alert(1))`, `<javascript:alert(1)>`, `[글](data:text/html,x)`, `<a href="https://example.invalid">글</a>`,
    `<meta http-equiv="refresh" content="0;url=https://example.invalid/m">`, `<link rel="preconnect" href="https://example.invalid">`,
    `<style>body{display:none}</style>`, `<iframe src="https://example.invalid"></iframe>`, `https://example.invalid/자동`, `<svg onload=alert(1)>`,
    "```html\n<script>alert(1)</script>\n```", `[a]: javascript:alert(1)\n\n[글][a]`, `| <img src=x> |\n|---|\n| <b>x</b> |`,
  ];
  it("is only text and a few kinds of element", () => {
    for (const s of nasty) {
      for (const text of [s, `글 ${s} 글`, `- ${s}`, `> ${s}`]) {
        const v = atOnce(text);
        for (const e of dom(v).all()) {
          expect(made.has(e.tag), `${e.tag} from ${text}`).toBe(true);
          expect(Object.keys(e.attrs), text).toEqual([]);
        }
      }
    }
  });
  it("shows tags as their letters", () => {
    for (const s of nasty.filter((x) => x.startsWith("<") && !x.startsWith("<java"))) expect(dom(atOnce(s)).textContent, s).toContain(s);
    expect(dom(atOnce("[글](javascript:alert(1))")).textContent).toBe("글 (javascript:alert(1))");
    expect(dom(atOnce("![그림](https://example.invalid/i.png)")).textContent).toBe("[그림: 그림] (https://example.invalid/i.png)");
  });
});

describe("places in an answer", () => {
  const found = (s: string, whole = false) => findCites(s, whole).map((c) => [s.slice(c.from, c.to), c.path, c.first, c.last]);
  it("are found in running text", () => {
    expect(found("src/main.rs:12에서 (lib/한글 a.py:3-5), ./x.ts:7–9.")).toEqual([
      ["src/main.rs:12", "src/main.rs", 12, 12], ["a.py:3-5", "a.py", 3, 5], ["./x.ts:7–9", "./x.ts", 7, 9],
    ]);
    expect(found("「한글/파일.py:2」 ../밖.rs:1 /etc/hosts:1")).toEqual([
      ["한글/파일.py:2", "한글/파일.py", 2, 2], ["../밖.rs:1", "../밖.rs", 1, 1], ["/etc/hosts:1", "/etc/hosts", 1, 1],
    ]);
  });
  it("are not times, addresses or ratios", () => {
    for (const s of ["10:30", "오전 10:30", "http://127.0.0.1:8080/x", "https://example.invalid:443", "비율 1:2", "std::fmt:3", "a: 3", "x.rs:", ""]) expect(found(s), s).toEqual([]);
  });
  it("may have spaces in `code`", () => {
    expect(found("내 문서/읽기 전.md:4-6", true)).toEqual([["내 문서/읽기 전.md:4-6", "내 문서/읽기 전.md", 4, 6]]);
    expect(found("Makefile:3", true)).toEqual([["Makefile:3", "Makefile", 3, 3]]);
    expect(found("10:30", true)).toEqual([]);
    expect(found("see a.rs:1 and b.rs:2", true).length).toBe(2);
  });
  it("are looked for once through a long text", () => {
    const t0 = performance.now();
    findCites("a".repeat(2_000_000));
    findCites("a/b".repeat(300_000) + ":1");
    findCites(":1".repeat(300_000));
    expect(performance.now() - t0).toBeLessThan(1500);
  });

  const check = async (ps: Place[]): Promise<CheckedPlace[]> =>
    ps.map((p) => {
      const reason = p.path !== "src/a.rs" ? "file" as const : p.to > 20 ? "lines" as const : "" as const;
      return { ...p, ok: !reason, rel: reason ? "" : p.path, reason };
    });
  const settle = () => new Promise((r) => setTimeout(r, 0));

  it("can be followed only once the core has found them", async () => {
    const opened: CheckedPlace[] = [];
    const v = atOnce("src/a.rs:3-5, src/a.rs:21, src/none.rs:1, ../a.rs:1, /etc/hosts:1, `src/a.rs:9`\n\n```\nsrc/a.rs:4\n```", { check, open: (p) => opened.push(p) });
    const cites = dom(v).all().filter((e) => e.className.startsWith("cite"));
    expect(cites.every((e) => e.className === "cite" && !e.onclick)).toBe(true); // not yet known
    await settle();
    expect(cites.map((e) => [e.textContent, e.className])).toEqual([
      ["src/a.rs:3-5", "cite ok"], ["src/a.rs:21", "cite unknown"], ["src/none.rs:1", "cite unknown"], ["../a.rs:1", "cite unknown"],
      ["/etc/hosts:1", "cite unknown"], ["src/a.rs:9", "cite ok"], // none from the code block
    ]);
    expect(cites.filter((e) => e.onclick).map((e) => e.textContent)).toEqual(["src/a.rs:3-5", "src/a.rs:9"]);
    cites[0].onclick!();
    await settle();
    expect(opened).toEqual([{ path: "src/a.rs", from: 3, to: 5, ok: true, rel: "src/a.rs", reason: "" }]);
  });
  it("keep the underscores of their path", async () => {
    const asked: string[] = [];
    const v = atOnce("See pkg/__init__.py:12, __init__.py:3-5 and (app/__main__.py:7). **src/__init__.py:1** _src/a.py:2_ __src/b.py:3__ my_mod/a_b.py:4 __init__ a__b__c:1", {
      check: async (ps) => { asked.push(...ps.map((p) => p.path)); return ps.map((p) => ({ ...p, ok: true, rel: p.path, reason: "" as const })); }, open: () => {},
    });
    await settle();
    const all = dom(v).all();
    expect(asked).toEqual(["pkg/__init__.py", "__init__.py", "app/__main__.py", "src/__init__.py", "src/a.py", "src/b.py", "my_mod/a_b.py"]);
    expect(all.filter((e) => e.className === "cite ok").map((e) => e.textContent)).toEqual([
      "pkg/__init__.py:12", "__init__.py:3-5", "app/__main__.py:7", "src/__init__.py:1", "src/a.py:2", "src/b.py:3", "my_mod/a_b.py:4"]);
    // emphasis itself still works
    expect(all.filter((e) => e.tag === "strong").map((e) => e.textContent)).toEqual(["src/__init__.py:1", "src/b.py:3", "init"]);
    expect(all.filter((e) => e.tag === "em").map((e) => e.textContent)).toEqual(["src/a.py:2"]);
  });
  it("are not claimed of a bare word that is no file", async () => {
    const v = atOnce("`localhost:8080` `z-index:3` `Makefile:3` `none.rs:1`", {
      check: async (ps) => ps.map((p) => ({ ...p, ok: p.path === "Makefile", rel: "", reason: p.path === "Makefile" ? "" as const : "file" as const })), open: () => {},
    });
    await settle();
    expect(dom(v).all().filter((e) => e.tag === "span").map((e) => [e.textContent, e.className, !!e.title])).toEqual([
      ["localhost:8080", "", false], ["z-index:3", "", false], ["Makefile:3", "cite ok", true], ["none.rs:1", "cite unknown", true]]);
  });
  it("are checked again when chosen", async () => {
    let there = true;
    const opened: CheckedPlace[] = [];
    const v = atOnce("a.rs:1", { check: async (ps) => ps.map((p) => ({ ...p, ok: there, rel: "a.rs", reason: there ? "" : "lines" })), open: (p) => opened.push(p) });
    await settle();
    const c = dom(v).all().find((e) => e.className === "cite ok")!;
    there = false;
    c.onclick!();
    await settle();
    expect(opened).toEqual([]);
    expect(c.className).toBe("cite unknown");
    expect(c.onclick).toBe(null);
  });
  it("are not asked about before their number is whole", async () => {
    const asked: Place[] = [];
    const v = new AnswerView({ check: async (ps) => { asked.push(...ps); return check(ps); }, open: () => {} });
    for (const c of "src/a.rs:12 끝") {
      v.add(c);
      v.draw();
      await settle();
    }
    expect(asked).toEqual([{ path: "src/a.rs", from: 12, to: 12 }]);
    v.finish();
    await settle();
    expect(dom(v).all().filter((e) => e.className === "cite ok").length).toBe(1);
  });
});

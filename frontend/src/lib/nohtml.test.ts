// No text is ever turned into HTML in the screen's source: drawn content goes
// in as text nodes. This reads the source files, so it also holds for code no
// other test runs. A name put together at run time would escape it.
import { readdirSync, readFileSync } from "node:fs";
import { join, relative, resolve } from "node:path";
import { describe, expect, it } from "vitest";

const ways: Record<string, RegExp> = {
  innerHTML: /innerHTML/,
  outerHTML: /outerHTML/,
  insertAdjacentHTML: /insertAdjacentHTML/,
  "{@html}": /\{\s*@html\b/,
  "document.write": /\bdocument\s*(\?\.|\.)\s*write(ln)?\b/,
  // the same thing under newer or rarer names
  "setHTMLUnsafe/parseHTMLUnsafe": /HTMLUnsafe\b/,
  createContextualFragment: /createContextualFragment/,
  srcdoc: /srcdoc/i,
};

function found(src: string): string[] {
  return Object.keys(ways).filter((k) => ways[k].test(src));
}

const src = resolve(import.meta.dirname, "..");
const self = "lib/nohtml.test.ts"; // has to name them

function files(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? files(join(dir, e.name)) : [join(dir, e.name)]));
}

describe("no HTML from text", () => {
  it("control: each way is seen in made-up sources", () => {
    const made: [string, string][] = [
      ["innerHTML", `el.innerHTML = text;`],
      ["innerHTML", `<div bind:innerHTML={text} contenteditable></div>`],
      ["innerHTML", `el["innerHTML"] += text`],
      ["outerHTML", `el.outerHTML = text;`],
      ["insertAdjacentHTML", `el.insertAdjacentHTML("beforeend", text);`],
      ["{@html}", `<p>{@html text}</p>`],
      ["{@html}", `<p>{ @html text}</p>`],
      ["document.write", `document.write(text)`],
      ["document.write", `window.document\n  .writeln(text)`],
      ["setHTMLUnsafe/parseHTMLUnsafe", `el.setHTMLUnsafe(text)`],
      ["createContextualFragment", `range.createContextualFragment(text)`],
      ["srcdoc", `<iframe srcdoc={text}></iframe>`],
    ];
    for (const [way, code] of made) expect(found(code), code).toEqual([way]);
    expect(Object.keys(ways).filter((w) => !made.some(([m]) => m === w)), "ways without a control").toEqual([]);
    expect(found(`el.textContent = text; doc.writeable = 1; // @html`)).toEqual([]);
  });

  it("frontend/src has none", () => {
    const seen = files(src).filter((f) => /\.(svelte|ts|js|html)$/.test(f)).map((f) => relative(src, f));
    expect(seen).toContain("App.svelte");
    expect(seen).toContain("lib/cm/docRender.ts");
    expect(seen).toContain("lib/cm/hoverRender.ts");
    const bad = seen.filter((f) => f !== self).flatMap((f) => found(readFileSync(join(src, f), "utf8")).map((w) => `${f}: ${w}`));
    expect(bad).toEqual([]);
  });
});

// What the end-to-end and typography tests read from a code surface: a part
// of window.__cr, which is there only on the test harness. Some of it moves
// the caret, the selection, a fold or a scroll, as a hand would.
import { foldable, foldEffect, foldedRanges } from "@codemirror/language";
import type { EditorView } from "@codemirror/view";
import { blocksOf, docStats, toggleRaw } from "./cm/docTypeset";
import { scrollToLine } from "./cm/editor";
import { minimapStats } from "./cm/minimap";
import type { Spot } from "./nav";

/** What is asked of the surface (CodeView.svelte). */
export interface Surface {
  editor(): EditorView | null;
  caret(): Spot | null;
}

export function codeProbe(surface: () => Surface) {
  return {
    geometry: () => {
      const v = surface().editor();
      if (!v) return null;
      const line = v.contentDOM.querySelector(".cm-line") as HTMLElement;
      const r = line.getBoundingClientRect();
      const pad = parseFloat(getComputedStyle(line).paddingLeft);
      // Each line's CSS y on the page; code: false for a line drawn as a typeset doc block
      const bo = blocksOf(v.state);
      const shut = bo ? bo.blocks.filter((b) => !bo.raw(b)).map((b) => ({ first: b.firstLine, last: b.lastLine })) : [];
      const rows = [];
      for (let n = 1; n <= v.state.doc.lines; n++) {
        const inBlock = shut.some((b) => n >= b.first && n <= b.last);
        rows.push({ code: !inBlock, top: inBlock ? null : v.lineBlockAt(v.state.doc.line(n).from).top + v.documentTop });
      }
      const first = rows.find((x) => x.code);
      return { x0: r.left + pad, top: first?.top ?? r.top, lineHeight: v.defaultLineHeight, charWidth: v.defaultCharacterWidth, lines: v.state.doc.lines, rows };
    },
    /**
     * Every line number shown on screen against the line it numbers: the
     * difference of their tops in CSS px (drawn lines of the code only; a
     * typeset block's number is checked against the block's top). `below`
     * says the line is under the open peek.
     */
    gutterAlign: () => {
      const v = surface().editor();
      if (!v) return null;
      const sc = v.scrollDOM.getBoundingClientRect();
      const peekBox = v.contentDOM.querySelector<HTMLElement>(".cm-peek");
      const peekBottom = peekBox ? peekBox.getBoundingClientRect().bottom : null;
      const rows: { n: number; num: number; line: number; d: number; below: boolean; block: boolean }[] = [];
      for (const g of v.dom.querySelectorAll<HTMLElement>(".cm-lineNumbers .cm-gutterElement")) {
        if (g.style.visibility === "hidden" || g.closest(".cm-editor") !== v.dom) continue; // not the peek's own numbers
        const n = Number((g.textContent ?? "").replace(/\D/g, ""));
        if (!n || n > v.state.doc.lines) continue;
        const gr = g.getBoundingClientRect();
        if (gr.bottom <= sc.top || gr.top >= sc.bottom) continue;
        const from = v.state.doc.line(n).from;
        let el: HTMLElement | null = null;
        const block = v.contentDOM.querySelector<HTMLElement>(`:scope > .cm-doc-block[data-line="${n}"]`);
        if (block) el = block;
        else {
          const at = v.domAtPos(from);
          const node = at.node.nodeType === 1 ? (at.node as HTMLElement) : at.node.parentElement;
          const line = node?.closest<HTMLElement>(".cm-line") ?? null;
          if (line && line.parentElement === v.contentDOM) el = line;
        }
        if (!el) continue;
        const top = el.getBoundingClientRect().top;
        rows.push({ n, num: gr.top, line: top, d: gr.top - top, below: peekBottom !== null && top >= peekBottom - 1, block: !!block });
      }
      const worst = rows.reduce((m, r) => Math.max(m, Math.abs(r.d)), 0);
      return { rows: rows.length, below: rows.filter((r) => r.below).length, worst, bad: rows.filter((r) => Math.abs(r.d) > 1).map((r) => [r.n, Math.round(r.d * 10) / 10]) };
    },
    scrollTo: (n: number) => {
      const v = surface().editor();
      if (v) scrollToLine(v, n);
    },
    /** Fold the block that starts on 1-based line n (as the fold gutter does). */
    fold: (n: number) => {
      const v = surface().editor();
      if (!v) return false;
      const l = v.state.doc.line(n);
      const r = foldable(v.state, l.from, l.to);
      if (r) v.dispatch({ effects: foldEffect.of(r) });
      return !!r;
    },
    /** The lines where folded blocks start. */
    folded: () => {
      const v = surface().editor();
      const out: number[] = [];
      v && foldedRanges(v.state).between(0, v.state.doc.length, (from) => { out.push(v.state.doc.lineAt(from).number); });
      return out;
    },
    lineText: (n: number) => surface().editor()?.state.doc.line(n).text ?? null,
    minimap: () => ({ ...minimapStats, box: (() => { const b = document.querySelector<HTMLElement>(".cm-minimap-box"); return b ? { first: Number(b.dataset.first), last: Number(b.dataset.last), top: parseFloat(b.style.top), height: parseFloat(b.style.height) } : null; })(), scrollTop: surface().editor()?.scrollDOM.scrollTop ?? 0 }),
    docStats: () => ({ ...docStats }),
    /** Doc comment blocks: first line, last line, and whether each is shown raw. */
    docBlocks: () => {
      const v = surface().editor();
      const b = v ? blocksOf(v.state) : null;
      return b ? b.blocks.map((x) => ({ first: x.firstLine, last: x.lastLine, raw: b.raw(x) })) : [];
    },
    /** Open or close by hand the block whose first line is n (as its mark next to the number does). */
    toggleDoc: (n: number) => {
      const v = surface().editor();
      const b = v ? blocksOf(v.state)?.blocks.find((x) => x.firstLine === n) : null;
      if (v && b) v.dispatch({ effects: toggleRaw.of(b.from) });
      return !!b;
    },
    /** Select from the n-th occurrence of a to the end of the m-th occurrence of b. */
    selectRange: (a: string, b: string) => {
      const v = surface().editor();
      if (!v) return null;
      const doc = v.state.doc.toString();
      const from = doc.indexOf(a), to = doc.indexOf(b, from) + b.length;
      if (from < 0 || to < from) return null;
      v.dispatch({ selection: { anchor: from, head: to }, userEvent: "select" });
      return v.state.sliceDoc(from, to).length;
    },
    /** Coordinates of a drawn element, for real clicks. */
    coordsOfSel: (sel: string, n = 0) => {
      const e = document.querySelectorAll(sel)[n] as HTMLElement | undefined;
      if (!e) return null;
      const r = e.getBoundingClientRect();
      return { x: r.left + r.width / 2, y: r.top + r.height / 2, top: r.top, bottom: r.bottom, left: r.left, right: r.right };
    },
    /** Screen top of the line holding the n-th occurrence of text. */
    lineTop: (text: string, n = 0) => {
      const v = surface().editor();
      if (!v) return null;
      const doc = v.state.doc.toString();
      let at = -1;
      for (let i = 0; i <= n; i++) at = doc.indexOf(text, at + 1);
      if (at < 0) return null;
      const c = v.coordsAtPos(at);
      return c ? { top: c.top, bottom: c.bottom, left: c.left } : null;
    },
    /** Put the selection on the n-th occurrence of text in the shown file (as a click would). */
    place: (text: string, n = 0) => {
      const v = surface().editor();
      if (!v) return null;
      const doc = v.state.doc.toString();
      let at = -1;
      for (let i = 0; i <= n; i++) at = doc.indexOf(text, at + 1);
      if (at < 0) return null;
      v.dispatch({ selection: { anchor: at } });
      return surface().caret();
    },
    /** Coordinates of the n-th occurrence of text, for real mouse-like events. */
    coordsOf: (text: string, n = 0) => {
      const v = surface().editor();
      if (!v) return null;
      const doc = v.state.doc.toString();
      let at = -1;
      for (let i = 0; i <= n; i++) at = doc.indexOf(text, at + 1);
      const c = at < 0 ? null : v.coordsAtPos(at + 1);
      return c ? { x: c.left + 1, y: (c.top + c.bottom) / 2 } : null;
    },
  };
}

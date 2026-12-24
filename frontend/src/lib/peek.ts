// The peek box: head (`path:line`), a list when there is more than one place,
// and a small read-only code view of the chosen place. Content comes only from
// `read` (the app passes backend.readFile, which is repo.Read in the core, and
// readOutside for an absolute path) and only for places the core lets open; of
// any other place outside only where it is is shown and nothing is read.
import { EditorView } from "@codemirror/view";
import { makePeekState } from "./cm/editor";
import { eagerLanguage, languageFor } from "./cm/langs";
import type { FileData, Location } from "./bridge/types";
import type { PeekHost } from "./cm/peek";
import { placeName } from "./cm/hoverRender";
import { canOpen, placeOf } from "./nav";
import { dotted } from "./paint";

export const PEEK_LINES = 14; // the whole box, head included, is at most this many code lines tall

export interface PeekOptions {
  kind: "definition" | "references";
  subject: string;
  read: (path: string) => Promise<FileData | null>;
  onopen: (loc: Location) => void;
  onclose: () => void;
  lineHeight: number;
}

interface Item {
  loc: Location;
  /** the target line's text when first read; "" before */
  text: string;
  stale: boolean;
}

let ids = 0;

/**
 * Put pos in the middle of the small view by its own scrollTop. Not with
 * scrollIntoView: that also scrolls every scrollable ancestor, and the peek
 * sits inside the code surface, whose lines must not move.
 */
function centre(v: EditorView, pos: number, tries = 4) {
  v.requestMeasure({
    read: (view) => {
      const b = view.lineBlockAt(pos);
      return Math.max(0, b.top + view.documentPadding.top + b.height / 2 - view.scrollDOM.clientHeight / 2);
    },
    write: (top, view) => {
      if (Math.abs(view.scrollDOM.scrollTop - top) <= 1) return;
      view.scrollDOM.scrollTop = top;
      // after a new state the view's first heights are guesses and its own
      // scroll keeping may move it again: look once more in the next frame
      if (tries > 0) requestAnimationFrame(() => view.dom.isConnected && centre(view, pos, tries - 1));
    },
  });
}

/** Where the line that read `text` (at 1-based `line`) is now, or 0 when it is gone. */
export function followLine(content: string, line: number, text: string): number {
  const lines = content.split("\n");
  if (lines[line - 1] === text) return line;
  let best = 0, dist = Infinity;
  lines.forEach((l, i) => {
    if (l === text && Math.abs(i + 1 - line) < dist) {
      dist = Math.abs(i + 1 - line);
      best = i + 1;
    }
  });
  return best;
}

/** A place in the narrow list. */
const rowText = (l: Location) =>
  l.path ? `${l.path}:${l.start.line}` : l.source ? `밖 · ${l.source.label} · ${l.source.rel}:${l.start.line}` : `밖 · ${l.outside}`;

export class PeekBox implements PeekHost {
  id = ++ids;
  dom: HTMLDivElement;
  private head: HTMLDivElement;
  private list: HTMLDivElement;
  private body: HTMLDivElement;
  private code: HTMLDivElement;
  private note: HTMLDivElement;
  private view: EditorView | null = null;
  items: Item[] = [];
  index = 0;
  message = "";
  private seq = 0;

  constructor(readonly o: PeekOptions) {
    this.dom = document.createElement("div");
    this.dom.className = "cm-peek";
    this.dom.tabIndex = 0;
    this.dom.dataset.testid = "peek";
    this.dom.setAttribute("role", "dialog");
    this.dom.setAttribute("aria-label", o.kind === "definition" ? "정의 엿보기" : "사용처 엿보기");
    this.head = document.createElement("div");
    this.head.className = "cm-peek-head";
    this.head.title = "코드 면에서 열기 (⏎)";
    this.body = document.createElement("div");
    this.body.className = "cm-peek-body";
    this.list = document.createElement("div");
    this.list.className = "cm-peek-list";
    this.code = document.createElement("div");
    this.code.className = "cm-peek-code";
    this.note = document.createElement("div");
    this.note.className = "cm-peek-note";
    this.body.append(this.list, this.code, this.note);
    this.dom.append(this.head, this.body);
    this.head.addEventListener("mousedown", (e) => {
      e.preventDefault();
      this.open();
    });
    this.list.addEventListener("mousedown", (e) => {
      const row = (e.target as HTMLElement).closest<HTMLElement>(".cm-peek-row");
      if (!row) return;
      e.preventDefault();
      this.select(Number(row.dataset.i));
      this.dom.focus({ preventScroll: true });
    });
    this.dom.addEventListener("keydown", (e) => {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") this.select(this.index + (e.key === "ArrowDown" ? 1 : -1));
      else if (e.key === "Enter") this.open();
      else if (e.key === "Escape") this.o.onclose();
      else return;
      e.preventDefault();
      e.stopPropagation();
    });
    this.say("묻는 중…");
  }

  height(): number {
    return this.o.lineHeight * (1 + this.bodyLines()) + 2;
  }

  private bodyLines(): number {
    if (!this.items.length) return 1;
    return PEEK_LINES - 1;
  }

  /** A message instead of places (not trusted, counting, nothing found). */
  say(msg: string) {
    this.message = msg;
    this.items = [];
    this.head.textContent = `${this.o.kind === "definition" ? "정의" : "사용처"} · ${dotted(this.o.subject)}`;
    this.list.replaceChildren();
    this.list.style.display = "none";
    this.code.style.display = "none";
    this.note.style.display = "";
    this.note.textContent = dotted(msg);
    this.body.style.height = "var(--code-line-height)";
  }

  setItems(locs: Location[]) {
    this.message = "";
    this.items = locs.map((loc) => ({ loc, text: "", stale: false }));
    this.body.style.height = `calc(var(--code-line-height) * ${this.bodyLines()})`;
    this.list.style.display = locs.length > 1 ? "" : "none";
    this.list.replaceChildren(...locs.map((l, i) => {
      const row = document.createElement("div");
      row.className = "cm-peek-row";
      row.dataset.i = String(i);
      row.textContent = dotted(rowText(l));
      row.title = row.textContent;
      return row;
    }));
    this.select(0);
  }

  get current(): Item | null {
    return this.items[this.index] ?? null;
  }

  private headText(it: Item) {
    const where = dotted(canOpen(it.loc) ? placeName(it.loc) : `저장소 밖 · ${it.loc.outside}`);
    const n = this.items.length > 1 ? ` (${this.index + 1}/${this.items.length})` : "";
    return `${where}${n}${it.stale ? " · 낡음: 그 줄이 사라졌습니다" : ""}`;
  }

  async select(i: number) {
    if (!this.items.length) return;
    this.index = Math.max(0, Math.min(i, this.items.length - 1));
    for (const r of this.list.children) r.classList.toggle("on", Number((r as HTMLElement).dataset.i) === this.index);
    // the list's own scroll only (scrollIntoView would move the code around the peek too)
    const row = this.list.children[this.index] as HTMLElement | undefined;
    if (row) {
      const l = this.list;
      if (row.offsetTop < l.scrollTop) l.scrollTop = row.offsetTop;
      else if (row.offsetTop + row.offsetHeight > l.scrollTop + l.clientHeight) l.scrollTop = row.offsetTop + row.offsetHeight - l.clientHeight;
    }
    await this.show();
  }

  /** Read the chosen place (again) and draw it. */
  async show() {
    const it = this.current;
    if (!it) return;
    const my = ++this.seq;
    this.head.textContent = this.headText(it);
    this.head.classList.toggle("stale", it.stale);
    const path = placeOf(it.loc);
    if (!path) {
      // outside the folder and no library's source: where it is, nothing read
      this.code.style.display = "none";
      this.note.style.display = "";
      this.note.textContent = `저장소 밖이라 내용을 읽지 않습니다: ${dotted(it.loc.outside ?? "")}`;
      return;
    }
    const f = await this.o.read(path);
    if (my !== this.seq) return;
    if (!f || f.kind !== "text") {
      this.code.style.display = "none";
      this.note.style.display = "";
      this.note.textContent = `읽을 수 없습니다: ${dotted(placeName(it.loc))}`;
      return;
    }
    const lines = f.content.split("\n");
    if (!it.text) it.text = lines[it.loc.start.line - 1] ?? "";
    else {
      const now = followLine(f.content, it.loc.start.line, it.text);
      it.stale = now === 0;
      if (now) {
        const d = now - it.loc.start.line;
        it.loc = { ...it.loc, start: { ...it.loc.start, line: now }, end: { ...it.loc.end, line: it.loc.end.line + d } };
      }
      this.head.textContent = this.headText(it);
      this.head.classList.toggle("stale", it.stale);
      const row = this.list.children[this.index] as HTMLElement | undefined;
      if (row) row.textContent = dotted(rowText(it.loc));
    }
    this.note.style.display = "none";
    this.code.style.display = "";
    const eager = eagerLanguage(path);
    const state = makePeekState(f.content, eager?.support ?? null, it.loc.start.line);
    if (!this.view) this.view = new EditorView({ parent: this.code, state });
    else this.view.setState(state);
    const v = this.view;
    const target = v.state.doc.line(Math.max(1, Math.min(it.loc.start.line, v.state.doc.lines)));
    centre(v, target.from);
    if (!eager) {
      languageFor(path).then((pick) => {
        if (my !== this.seq || !pick.support || this.view !== v) return;
        v.setState(makePeekState(f.content, pick.support, it.loc.start.line));
        centre(v, target.from);
      });
    }
  }

  /** The files in paths changed on disk: read the chosen place again. */
  changed(paths: Set<string>) {
    const it = this.current;
    if (it?.loc.path && paths.has(it.loc.path)) this.show();
  }

  open() {
    const it = this.current;
    if (it && canOpen(it.loc)) this.o.onopen(it.loc);
  }

  /** What the tests read. */
  probe() {
    return {
      kind: this.o.kind,
      message: this.message,
      head: this.head.textContent,
      index: this.index,
      items: this.items.map((i) => ({ path: i.loc.path, line: i.loc.start.line, outside: i.loc.outside ?? "", stale: i.stale })),
      shown: this.view && this.code.style.display !== "none" ? this.view.state.doc.length : 0,
      target: this.view?.dom.querySelector(".cm-peek-target")?.textContent ?? null,
      // the target line is inside the small view's visible part
      targetShown: (() => {
        const t = this.view?.dom.querySelector(".cm-peek-target");
        if (!t || !this.view) return false;
        const r = t.getBoundingClientRect(), s = this.view.scrollDOM.getBoundingClientRect();
        return r.top >= s.top - 1 && r.bottom <= s.bottom + 1;
      })(),
      note: this.note.style.display !== "none" ? this.note.textContent : "",
      height: this.dom.getBoundingClientRect().height,
    };
  }

  destroy() {
    this.seq++;
    this.view?.destroy();
    this.view = null;
  }
}

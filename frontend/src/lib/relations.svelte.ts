// The relation pictures (calls ⌃⌥H, types ⌃H, modules ⌃⌥M) as the screen
// keeps them: which one is open, the answers it is drawn from, and what a
// step in it does. The model is lib/graph.ts, the drawing RelationPanel.svelte.
//
// What it needs from the screen comes in as RelScreen. The calls go one way:
// the screen calls this, and this calls RelScreen, which only reads here.
import { tick } from "svelte";
import type { Answer, Backend, FileData, Location, ModProgress, RelAnswer, RelNode, RelSide } from "./bridge/types";
import { answerKey, centre, needed, select, showMore, toggle, type GraphView, type RelKind, type VNode } from "./graph";
import type { History } from "./history";
import { dirOf, fileNode, folderLang, folderNode, isFolder, toRel } from "./modgraph";
import { canOpen, isOutside, langOf, noPicture, PICTURED, picturedLang, type Lang, type Spot } from "./nav";

export interface RelScreen {
  /** the file on screen */
  file(): FileData | null;
  /** the paths of the folder's files */
  files(): string[];
  caret(): Spot | null;
  /** the first line of the code in view */
  line(): number;
  /** the place to ask a language server about (the caret by default); says why when there is none */
  here(at?: Spot): { path: string; at: Spot } | null;
  /** go to a place in the code and record it; leaving is what the picture showed until now */
  jumpTo(loc: Location, focusCode: boolean, leaving: GraphView): Promise<void>;
  /** back/forward changed */
  syncNav(): void;
  /** open a folder in the file tree */
  showFolder(dir: string): void;
  /** close what else stands in the place under the code */
  clearBottom(): void;
  focusCode(): void;
  say(msg: string): void;
  explainUnavailable(a: Answer): void;
}

/** What is asked of the drawn picture (RelationPanel.svelte). */
export interface RelPanel {
  focus(): void;
  fit(): void;
  unattended(): void;
  probe(): { nodes: { path: string }[] };
}

interface RelStart {
  view: GraphView;
  loc: Location | null; // the code place where the picture was opened (none: no file was open)
}

export interface Picture {
  kind: RelKind;
  lang: Lang;
  /** null while the server indexes (or the first answer is on its way) */
  view: GraphView | null;
  pending?: { path: string; at: Spot; note: string; node?: RelNode; group?: boolean };
  start: RelStart | null;
  stale: boolean;
  rootNote: string;
}

const SIDES: RelSide[] = ["in", "out"];
const OUTSIDE = "저장소 밖 원문에서는 관계 그림을 그리지 않습니다.";

/** Marks for the size test's breakdown of the first picture (window.__relProf = []) */
const prof = (name: string) => {
  const a = (globalThis as any).__relProf;
  if (Array.isArray(a)) a.push([name, performance.now()]);
};

export class Relations {
  pic = $state<Picture | null>(null);
  /** changed in place; version grows when it is */
  readonly answers = new Map<string, RelAnswer>();
  version = $state(0);
  /** the symbols gone to since the picture was opened */
  foot = $state(new Set<string>());
  height = $state(0); // px; 0 = the list's height
  max = $state(false);
  panel = $state.raw<RelPanel>();
  private start: RelStart | null = null; // kept after closing, for back/forward
  private gen = 0; // answers asked before a new picture or a disk change are dropped
  private readonly site = new Map<string, number>(); // which call site an edge goes to next

  constructor(private readonly backend: Backend, private readonly history: History, private readonly screen: RelScreen) {}

  /** The picture's own height in px, 0 when it has none (the list's height, or the whole pane). */
  get ownHeight(): number {
    return this.pic && !this.max ? this.height : 0;
  }

  // ---- asking ----

  private ask(kind: RelKind) {
    return kind === "calls" ? this.backend.calls : this.backend.types;
  }

  private askNode(kind: RelKind, side: RelSide, n: RelNode): Promise<RelAnswer> {
    return kind === "modules"
      ? this.backend.modules(this.pic?.lang ?? "", n.location.path!, side).then((a) => toRel(a, side, n))
      : this.ask(kind)(n.location.path!, n.location.start.line, n.location.start.col, n.name, side);
  }

  /** Ask what the drawn picture still needs. */
  private async fill() {
    const my = this.gen;
    for (let round = 0; round < 50 && this.pic?.view && my === this.gen; round++) {
      const want = needed(this.pic.view, this.answers);
      if (!want.length) return;
      const kind = this.pic.view.kind;
      await Promise.all(want.map(async ([side, n]) => {
        const a = await this.askNode(kind, side, n).catch((e) => ({ state: "unavailable", reason: String(e), edges: [], outside: 0, asked: 0 } as unknown as RelAnswer));
        if (my !== this.gen) return;
        this.answers.set(answerKey(side, n), a);
      }));
      this.version++;
    }
  }

  // ---- opening ----

  /** Open a picture from a place in the code (the caret by default). */
  async open(kind: "calls" | "types", at?: Spot) {
    const h = this.screen.here(at);
    if (!h) return;
    const no = isOutside(h.path) ? OUTSIDE : kind === "types" ? noPicture(langOf(h.path), "types") : "";
    if (no) return this.screen.say(no);
    this.screen.clearBottom();
    const startLoc: Location = { path: h.path, start: h.at, end: h.at };
    await this.startSymbol(kind, h.path, h.at, startLoc);
  }

  /** Open the module picture of a file (the open one by default) or a folder (grouped by folder). */
  async openModules(path?: string, dir = false) {
    const file = this.screen.file();
    const p = path ?? (file?.kind === "text" ? file.path : "");
    if (!p) return this.screen.say("모듈 그림은 파일에서 엽니다. 파일을 열거나 트리에서 오른쪽 클릭으로 고르세요.");
    if (isOutside(p)) return this.screen.say(OUTSIDE);
    // in a folder of several languages the one that has a picture
    const lang = (dir ? folderLang(this.screen.files(), p, picturedLang) || folderLang(this.screen.files(), p, langOf) : langOf(p)) as Lang;
    if (dir && !lang) return this.screen.say(`이 폴더에는 모듈 그림을 그릴 파일(${PICTURED})이 없습니다.`);
    const no = noPicture(lang, "modules");
    if (no) return this.screen.say(no);
    this.screen.clearBottom();
    const caret = file?.kind === "text" ? (this.screen.caret() ?? { line: this.screen.line(), col: 0 }) : null;
    const startLoc: Location | null = caret && file ? { path: file.path, start: caret, end: caret } : null;
    await this.startModules(dir ? folderNode(p) : fileNode(p), lang, dir, startLoc);
  }

  /** The head of the picture switches relation: calls and types from the caret, modules from the file. */
  turnTo(k: RelKind) {
    if (k === "modules") this.openModules();
    else this.open(k);
  }

  private async startSymbol(kind: RelKind, path: string, at: Spot, startLoc: Location) {
    const my = ++this.gen;
    const lang = langOf(path);
    this.pic = { kind, lang, view: null, pending: { path, at, note: "묻는 중…" }, start: null, stale: false, rootNote: "" };
    prof("ask");
    const [ain, aout] = await Promise.all(SIDES.map((side) => this.ask(kind)(path, at.line, at.col, "", side)));
    prof("answers");
    if (my !== this.gen || !this.pic) return;
    if (ain.state === "counting" || aout.state === "counting") {
      // nothing is drawn before the server is ready; asked again then
      this.pic.pending = { path, at, note: "색인 중 — 언어 서버가 준비되면 그립니다" };
      return;
    }
    const root = ain.root ?? aout.root;
    if (!root) {
      this.pic = null;
      if (ain.state === "unavailable") return this.screen.explainUnavailable({ ...ain, items: [] } as unknown as Answer);
      this.screen.say(ain.reason || aout.reason || (kind === "calls" ? "여기에는 언어 서버가 아는 함수가 없습니다." : "여기에는 언어 서버가 아는 타입이 없습니다."));
      return;
    }
    this.draw(centre(kind, root), lang, startLoc, ain, aout);
  }

  private async startModules(node: RelNode, lang: Lang, group: boolean, startLoc: Location | null) {
    const my = ++this.gen;
    const path = node.location.path!;
    const at = { line: 1, col: 0 };
    this.pic = {
      kind: "modules", lang, view: null, pending: { path, at, note: "묻는 중…", node, group },
      start: startLoc ? { view: centre("modules", node, { group, lang }), loc: startLoc } : null, stale: false, rootNote: "",
    };
    prof("ask");
    const [ain, aout] = await Promise.all(SIDES.map((side) => this.backend.modules(lang, path, side).then((a) => toRel(a, side, node))));
    prof("answers");
    if (my !== this.gen || !this.pic) return;
    if (ain.state === "counting" || aout.state === "counting") {
      this.pic.pending = { path, at, note: "색인 중 — 언어 서버가 준비되면 그립니다", node, group };
      return;
    }
    if (aout.state === "unavailable") {
      this.pic = null;
      return this.screen.explainUnavailable({ ...aout, items: [] } as unknown as Answer);
    }
    if (aout.gone) {
      this.pic = null;
      return this.screen.say(`${isFolder(node) ? "폴더" : "파일"}이 없습니다: ${path}`);
    }
    this.draw(centre("modules", node, { group, lang }), lang, startLoc, ain, aout);
  }

  /** The first answers of a new picture are here. */
  private draw(view: GraphView, lang: Lang, startLoc: Location | null, ain: RelAnswer, aout: RelAnswer) {
    this.answers.clear();
    this.site.clear();
    this.answers.set(answerKey("in", view.root), ain);
    this.answers.set(answerKey("out", view.root), aout);
    this.start = { view, loc: startLoc };
    this.pic = { kind: view.kind, lang, view, start: this.start, stale: false, rootNote: "" };
    this.foot = new Set();
    this.version++;
    // the place where the picture was opened is the first step (from the side pane it is not in the file on screen)
    this.history.setGraph(view, startLoc?.path === this.screen.file()?.path ? startLoc?.start : undefined);
    tick().then(() => this.panel?.focus());
  }

  // ---- steps ----

  /** A step: the picture changes and the code goes to loc; back/forward keeps both. */
  private async step(next: GraphView, loc: Location | null) {
    if (!this.pic?.view) return;
    const before = this.pic.view;
    this.pic.view = next;
    this.fill();
    if (loc && canOpen(loc)) await this.screen.jumpTo(loc, false, before);
    else if (loc) this.screen.say(`저장소 밖이라 열지 않습니다: ${loc.outside}`);
    this.panel?.focus();
  }

  /** A step that leaves the code where it is (a folder node, folders grouped or not): back/forward keeps the picture. */
  private stepHere(next: GraphView) {
    if (!this.pic?.view) return;
    const before = this.pic.view;
    this.pic.view = next;
    this.version++;
    this.fill();
    const file = this.screen.file();
    if (file?.kind === "text") {
      const line = this.screen.line();
      const caret = this.screen.caret() ?? { line, col: 0 };
      this.history.jump({ path: file.path, line, target: caret.line, col: caret.col, graph: next }, line, before);
      this.screen.syncNav();
    }
    this.panel?.focus();
  }

  /** Folders grouped or not: the middle becomes the folder of the file, or a file of the folder. */
  group() {
    const v = this.pic?.view;
    if (!v || v.kind !== "modules") return;
    let node: RelNode;
    if (v.group) {
      const dir = v.root.location.path!;
      const file = this.screen.file();
      const mine = (f: string) => dirOf(f) === dir && langOf(f) === v.lang;
      const cand = file?.kind === "text" && mine(file.path) ? file.path : this.screen.files().filter(mine).sort()[0];
      if (!cand) return this.screen.say("이 폴더에 바로 든 파일이 없어 파일로 펼 수 없습니다.");
      node = fileNode(cand);
    } else node = folderNode(dirOf(v.root.location.path!));
    this.stepHere(centre("modules", node, { group: !v.group, lang: v.lang ?? this.pic!.lang }));
  }

  /** A node was chosen: the code goes to it (a folder: the file tree). */
  select(v: VNode) {
    if (!this.pic?.view || !v.node) return;
    if (v.key) this.foot = new Set([...this.foot, v.key]);
    const next = select(this.pic.view, v.path);
    if (isFolder(v.node)) {
      this.screen.showFolder(v.node.location.path!);
      return this.stepHere(next);
    }
    if (!canOpen(v.node.location)) {
      this.pic.view = next;
      this.screen.say(`저장소 밖이라 열지 않습니다: ${v.node.location.outside}`);
      return;
    }
    this.step(next, v.node.location);
  }

  /** The list's arrows: chosen without going to the code. */
  choose(v: VNode) {
    if (this.pic?.view) this.pic.view = select(this.pic.view, v.path);
  }

  recentre(v: VNode) {
    if (!this.pic?.view || !v.node?.location.path) return;
    if (v.key) this.foot = new Set([...this.foot, v.key]);
    const g = this.pic.view;
    const next = centre(g.kind, v.node, g.kind === "modules" ? { group: !!g.group, lang: g.lang ?? this.pic.lang } : undefined);
    if (isFolder(v.node)) {
      this.screen.showFolder(v.node.location.path);
      return this.stepHere(next);
    }
    this.step(next, v.node.location);
  }

  /** An edge of the call picture: the calling line; several call sites take turns. */
  edge(v: VNode) {
    if (!this.pic?.view || !v.sites?.length) return;
    const i = this.site.get(v.path) ?? 0;
    this.site.set(v.path, i + 1);
    const site = v.sites[i % v.sites.length];
    this.step(select(this.pic.view, v.path), site);
    const what = v.type === "elsewhere" ? "함수 밖 자리" : this.pic.view.kind === "modules" ? "가져오는 자리" : "부르는 자리";
    if (v.sites.length > 1) this.screen.say(`${what} ${(i % v.sites.length) + 1}/${v.sites.length}`);
  }

  toggle(v: VNode) {
    if (!this.pic?.view) return;
    this.pic.view = toggle(this.pic.view, v.path);
    this.version++;
    this.fill();
  }

  more(v: VNode) {
    if (!this.pic?.view || v.parent === null) return;
    this.pic.view = showMore(this.pic.view, v.parent);
    this.version++;
  }

  /** Back to where the picture was opened. */
  home() {
    const st = this.pic?.start ?? this.start;
    if (!st || !this.pic) return;
    if (st.loc) this.step(st.view, st.loc);
    else this.stepHere(st.view);
  }

  /** Back/forward came to a step that had a picture: show it as it was. */
  restore(g: GraphView) {
    if (!this.pic || !this.pic.view) {
      this.pic = { kind: g.kind, lang: (g.kind === "modules" ? g.lang ?? "" : langOf(g.root.location.path ?? "")) as Lang, view: g, start: this.start, stale: false, rootNote: "" };
    } else this.pic.view = g;
    this.version++;
    this.fill();
  }

  // ---- the servers and the disk ----

  /** The server of a language is ready, or will not say: ask what waited for it. */
  settled(lang: string) {
    const pic = this.pic;
    if (!pic || pic.lang !== lang) return;
    if (!pic.view && pic.pending) {
      const p = pic.pending;
      if (pic.kind === "modules" && p.node) this.startModules(p.node, pic.lang, !!p.group, pic.start?.loc ?? null);
      else this.startSymbol(pic.kind, p.path, p.at, pic.start?.loc ?? { path: p.path, start: p.at, end: p.at });
    } else if ([...this.answers.values()].some((a) => a.state === "counting") || pic.stale) this.refresh();
  }

  /** Files of these languages changed on disk. */
  changed(langs: Set<string>) {
    if (this.pic?.view && langs.has(this.pic.lang)) this.refresh();
  }

  /** How far the module index is: the counts on the picture, and the picture once every file was seen. */
  progress(p: ModProgress) {
    if (this.pic?.view?.kind !== "modules" || this.pic.lang !== p.lang) return;
    const collecting = [...this.answers.values()].some((a) => a.state === "collecting");
    if (p.dropped || (p.done && collecting)) return void this.refresh();
    if (!collecting) return;
    for (const [k, a] of this.answers) if (a.state === "collecting") this.answers.set(k, { ...a, seen: p.seen, total: p.total });
    this.version++;
  }

  /** Disk changed: ask everything again keeping what is unfolded; the old picture stays, marked stale. */
  private async refresh() {
    if (!this.pic?.view) return;
    const my = ++this.gen;
    this.pic.stale = true;
    const kind = this.pic.view.kind;
    const fresh = new Map<string, RelAnswer>();
    let view = this.pic.view;
    const [ain, aout] = await Promise.all(SIDES.map((side) => this.askNode(kind, side, view.root)));
    if (my !== this.gen || !this.pic?.view) return;
    if (ain.state === "counting" || aout.state === "counting") return; // asked again when the server is ready
    const root = ain.root ?? aout.root;
    if (!root) {
      this.pic.stale = false;
      const what = kind !== "modules" ? "심볼" : isFolder(view.root) ? "폴더" : "파일";
      this.pic.rootNote = ain.gone || aout.gone ? `시작한 ${what}, 「${view.root.name}」 자리가 사라졌습니다` : ain.reason || `시작한 ${what} 자리를 찾지 못했습니다`;
      this.version++;
      return;
    }
    this.pic.rootNote = "";
    view = { ...this.pic.view, root };
    fresh.set(answerKey("in", root), ain);
    fresh.set(answerKey("out", root), aout);
    for (let round = 0; round < 50; round++) {
      const want = needed(view, fresh);
      if (!want.length) break;
      await Promise.all(want.map(async ([side, n]) => fresh.set(answerKey(side, n), await this.askNode(kind, side, n))));
      if (my !== this.gen || !this.pic?.view) return;
    }
    // nobody touched the picture: if all of it was in view, it stays so
    this.panel?.unattended();
    this.answers.clear();
    for (const [k, v] of fresh) this.answers.set(k, v);
    this.pic.view = { ...this.pic.view, root };
    this.pic.stale = false;
    this.version++;
  }

  // ---- closing and size ----

  /** Something else takes its place; its size stays. */
  hide() {
    this.pic = null;
  }

  close() {
    this.pic = null;
    this.max = false;
    this.gen++;
    this.screen.focusCode();
  }

  /** Another folder is open. */
  reset() {
    this.pic = null;
    this.start = null;
    this.answers.clear();
  }

  toggleMax() {
    this.max = !this.max;
    tick().then(() => this.panel?.fit());
  }

  /** Its edge was pulled by dy; room is the height of the pane it stands in. */
  resize(dy: number, room: number) {
    this.height = Math.min(room - 60, Math.max(120, (this.height || room * 0.36) + dy));
  }

  // ---- keys and tests ----

  /** The keys that open a picture. Nothing else is open over the code. */
  key(e: KeyboardEvent): boolean {
    // ⌃⌥H calls, ⌃H types (as in PyCharm). ⌃H while typing in a field is the
    // field's own (delete the character before).
    if (!e.ctrlKey || e.metaKey || e.shiftKey) return false;
    if (e.altKey && e.code === "KeyM") {
      // ⌃⌥M: the module picture of the open file
      this.openModules();
      return true;
    }
    if (e.code !== "KeyH") return false;
    const a = document.activeElement as HTMLElement | null;
    const typing = !!a && (a.tagName === "INPUT" || a.tagName === "TEXTAREA" || a.isContentEditable);
    if (typing && !e.altKey) return false;
    this.open(e.altKey ? "calls" : "types");
    return true;
  }

  /** What the end-to-end tests read. */
  probe() {
    const p = this.pic;
    return p ? {
      kind: p.kind, pending: p.pending?.note ?? null, stale: p.stale, rootNote: p.rootNote, maximised: this.max, height: this.height,
      view: p.view ? { root: p.view.root.name, rootPath: p.view.root.location.path ?? null, selected: p.view.selected, expanded: p.view.expanded.length, group: !!p.view.group } : null,
      ...(p.view ? this.panel?.probe() ?? {} : {}),
    } : null;
  }
}

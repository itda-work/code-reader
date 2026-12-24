// The conversation as the screen keeps it. It lives apart from the panel, so
// an answer goes on coming while the panel is closed. The words are kept only
// here, for as long as the folder is open.
import type { Attached, Backend, ChatEvent, ChatProblem, ChatState, Question, ToolCall } from "./bridge/types";
import { AnswerView, type Fate } from "./answer";
import { Tour, type Asked, type Landed, type Landing } from "./tour.svelte";

export type Item =
  | { kind: "text"; at: number; view: AnswerView }
  /** fate: of the place of a show, once it was gone to */
  | { kind: "tool"; at: number; call: ToolCall; fate: Fate };

/** What the conversation asks of the rest of the screen. */
export interface ChatScreen {
  /** how it is now, for a question about to go out */
  asked(q: Question): Asked;
  /** bring the lines of a place on screen */
  land(l: Landing): Promise<Landed>;
  /** gives what tells, later on, that the reader has asked for no other file since */
  watch(): () => boolean;
  say(words: string): void;
}

export interface Turn {
  /** the core's number, 0 until it is known */
  id: number;
  text: string;
  attached: Attached | null;
  asked: Asked;
  items: Item[];
  phase: "starting" | "asked" | "retry" | "done";
  /** "2/10" while the service is tried again */
  retry: string;
  stopped: boolean;
  problem: ChatProblem | null;
}

/** Items as shown: texts, the places asked for, and the other tool calls that follow each other as one group. */
export type Part =
  | { kind: "text"; at: number; view: AnswerView }
  | { kind: "place"; at: number; place: NonNullable<ToolCall["place"]>; fate: Fate }
  | { kind: "tools"; at: number; calls: ToolCall[] };

export function parts(items: Item[]): Part[] {
  const out: Part[] = [];
  for (const it of items) {
    const last = out[out.length - 1];
    if (it.kind === "text") out.push({ kind: "text", at: it.at, view: it.view });
    else if (it.call.place) out.push({ kind: "place", at: it.at, place: it.call.place, fate: it.fate });
    else if (last?.kind === "tools") last.calls.push(it.call);
    else out.push({ kind: "tools", at: it.at, calls: [it.call] });
  }
  return out;
}

/** The tools by their names: in a row of its own, and in the line over a group. */
const TOOLS = new Map<string, [row: string, line: string]>([
  ["Read", ["읽음", "읽음"]], ["Grep", ["글 찾기", "찾음"]], ["Glob", ["파일 찾기", "찾음"]], ["show", ["보이기", "보이기"]],
  ["definition", ["정의", "정의"]], ["references", ["사용처", "사용처"]], ["implementations", ["구현", "구현"]],
  ["callers", ["부르는 쪽", "부르는 쪽"]], ["callees", ["부르는 것", "부르는 것"]],
]);
/** The name of a tool; one not known by its own, which comes from outside (paint.ts). */
export const toolName = (c: ToolCall) => TOOLS.get(c.name)?.[0] ?? c.name;
/** What a language server was asked: its note names the files that went out with the answer. */
export const isLookup = (c: ToolCall) => /^(definition|references|implementations|callers|callees)$/.test(c.name);

const WHY = {
  notRunning: "언어 서버가 꺼져 있음", notTrusted: "신뢰하지 않은 폴더", noServer: "언어 서버가 없음", failed: "언어 서버가 답하지 않음",
} satisfies Record<NonNullable<ToolCall["unanswered"]>, string>;
/** Why a language server gave no answer, "" when it gave one: an answer that finds nothing is something else. */
export const unansweredWords = (c: ToolCall) => (c.unanswered ? `답하지 못함: ${WHY[c.unanswered]}` : "");

/** "읽음 2 · 찾음 1 · 사용처 1 · 답 못 함 1 · 거부 1" */
export function toolsLine(calls: ToolCall[]): string {
  const n = new Map<string, number>();
  const words = [...new Set([...TOOLS.values()].map(([, w]) => w))];
  for (const c of calls) {
    const w = c.state === "denied" ? "거부" : c.unanswered ? "답 못 함" : TOOLS.get(c.name)?.[1] ?? "찾음";
    n.set(w, (n.get(w) ?? 0) + 1);
  }
  return [...words, "답 못 함", "거부"].filter((w) => n.has(w)).map((w) => `${w} ${n.get(w)}`).join(" · ");
}

export class Conversation {
  turns = $state<Turn[]>([]);
  state = $state<ChatState>({ turn: 0, going: false, resumed: false, earlier: null });
  /** what is typed */
  draft = $state("");
  /** why the last question could not even be taken */
  error = $state("");
  /** the last number seen: events of finished or dropped questions are older */
  private seen = 0;
  private gen = 0;

  /** the places of an answer, one by one */
  readonly tour: Tour;

  constructor(private readonly backend: Backend, private readonly screen: ChatScreen) {
    this.tour = new Tour({ check: (p) => backend.checkPlaces(p), land: (l) => screen.land(l), say: (w) => screen.say(w), watch: () => screen.watch() });
  }

  get busy(): boolean {
    const t = this.turns[this.turns.length - 1];
    return !!t && t.phase !== "done";
  }

  /** Another folder is open. */
  async reset() {
    const my = ++this.gen;
    this.forget();
    this.draft = "";
    this.state = { turn: 0, going: false, resumed: false, earlier: null };
    const st = await this.backend.chatState().catch(() => null);
    if (st && my === this.gen) this.state = st;
  }

  private forget() {
    for (const t of this.turns) this.seen = Math.max(this.seen, t.id);
    this.turns = [];
    this.tour.clear();
    this.error = "";
  }

  async ask(q: Question) {
    if (this.busy || this.state.earlier || !q.text.trim()) return;
    const my = this.gen;
    this.error = "";
    this.draft = "";
    this.turns.push({ id: 0, text: q.text.trim(), attached: null, asked: this.screen.asked(q), items: [], phase: "starting", retry: "", stopped: false, problem: null });
    const t = this.turns[this.turns.length - 1];
    try {
      const a = await this.backend.chatAsk(q);
      this.seen = Math.max(this.seen, a.turn);
      if (my !== this.gen) return;
      t.id = a.turn;
      t.attached = a.attached;
      this.state.going = true;
    } catch (e) {
      if (my !== this.gen) return;
      this.turns = this.turns.filter((x) => x !== t);
      this.giveBack(q.text);
      this.error = String((e as Error)?.message ?? e);
    }
  }

  /** The question goes back into the field, unless something is typed there. */
  private giveBack(text: string) {
    if (!this.draft) this.draft = text;
  }

  async stop() {
    await this.backend.chatStop().catch(() => {});
  }

  async renew() {
    this.gen++;
    this.forget();
    this.state = await this.backend.chatNew();
  }

  async resume() {
    try {
      this.state = await this.backend.chatResume();
    } catch (e) {
      this.error = String((e as Error)?.message ?? e);
    }
  }

  take(e: ChatEvent) {
    let t = this.turns.find((x) => x.id === e.turn);
    if (!t) {
      // the first events can be here before the answer to the call
      const last = this.turns[this.turns.length - 1];
      if (!last || last.id || last.phase === "done" || e.turn <= this.seen) return;
      last.id = e.turn;
      t = last;
    }
    this.seen = Math.max(this.seen, e.turn);
    switch (e.kind) {
      case "starting":
        t.phase = "starting";
        return;
      case "asked":
        t.phase = "asked";
        return;
      case "retry":
        t.phase = "retry";
        t.retry = `${e.attempt ?? 0}/${e.max ?? 0}`;
        return;
      case "add":
      case "text": {
        t.phase = "asked";
        const view = this.textAt(t, e.item);
        if (e.kind === "add") view.add(e.text ?? "");
        else view.finish(e.text ?? "");
        return;
      }
      case "tool": {
        t.phase = "asked";
        const it = t.items.find((x) => x.at === e.item);
        const had = it?.kind === "tool" && !!it.call.place;
        if (it?.kind === "tool") it.call = e.tool!;
        else if (!it) t.items.push({ kind: "tool", at: e.item, call: e.tool!, fate: "" });
        if (e.tool!.place && !had) {
          this.changed(t);
          this.tour.shown(t, e.item);
        }
        return;
      }
      case "end":
        t.phase = "done";
        t.stopped = !!e.stopped;
        t.problem = e.problem ?? null;
        for (const it of t.items) if (it.kind === "text") it.view.finish();
        if (t.problem) this.giveBack(t.text);
        if (t.problem?.code === "resume") this.state = { ...this.state, going: false, resumed: false };
    }
  }

  private textAt(t: Turn, at: number): AnswerView {
    const it = t.items.find((x) => x.at === at);
    if (it?.kind === "text") return it.view;
    const view = new AnswerView({ check: (p) => this.backend.checkPlaces(p), open: (n) => this.tour.press(t, at, n), changed: () => this.changed(t) });
    t.items.push({ kind: "text", at, view });
    return view;
  }

  /** Places of an answer came, or something else is known of them. One of a conversation that is over has nothing to say. */
  private changed(t: Turn) {
    if (this.turns.includes(t)) this.tour.changed(t, t === this.turns[this.turns.length - 1]);
  }
}

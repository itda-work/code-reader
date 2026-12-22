// The conversation as the screen keeps it. It lives apart from the panel, so
// an answer goes on coming while the panel is closed. The words are kept only
// here, for as long as the folder is open.
import type { Attached, Backend, ChatEvent, ChatProblem, ChatState, CheckedPlace, Question, ToolCall } from "./bridge/types";
import { AnswerView } from "./answer";

export type Item =
  | { kind: "text"; at: number; view: AnswerView }
  | { kind: "tool"; at: number; call: ToolCall };

export interface Turn {
  /** the core's number, 0 until it is known */
  id: number;
  text: string;
  attached: Attached | null;
  items: Item[];
  phase: "starting" | "asked" | "retry" | "done";
  /** "2/10" while the service is tried again */
  retry: string;
  stopped: boolean;
  problem: ChatProblem | null;
}

/** Items as shown: texts, and tool calls that follow each other as one group. */
export type Part = { kind: "text"; at: number; view: AnswerView } | { kind: "tools"; at: number; calls: ToolCall[] };

export function parts(items: Item[]): Part[] {
  const out: Part[] = [];
  for (const it of items) {
    const last = out[out.length - 1];
    if (it.kind === "text") out.push({ kind: "text", at: it.at, view: it.view });
    else if (last?.kind === "tools") last.calls.push(it.call);
    else out.push({ kind: "tools", at: it.at, calls: [it.call] });
  }
  return out;
}

/** "읽음 2 · 찾음 1 · 거부 1" */
export function toolsLine(calls: ToolCall[]): string {
  const ok = calls.filter((c) => c.state !== "denied");
  const n = { read: ok.filter((c) => c.name === "Read").length, denied: calls.length - ok.length };
  const found = ok.length - n.read;
  return [n.read && `읽음 ${n.read}`, found && `찾음 ${found}`, n.denied && `거부 ${n.denied}`].filter(Boolean).join(" · ");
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

  constructor(private readonly backend: Backend, private readonly open: (p: CheckedPlace) => void) {}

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
    this.error = "";
  }

  async ask(q: Question) {
    if (this.busy || this.state.earlier || !q.text.trim()) return;
    const my = this.gen;
    this.error = "";
    this.draft = "";
    this.turns.push({ id: 0, text: q.text.trim(), attached: null, items: [], phase: "starting", retry: "", stopped: false, problem: null });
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
        if (it?.kind === "tool") it.call = e.tool!;
        else if (!it) t.items.push({ kind: "tool", at: e.item, call: e.tool! });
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
    const view = new AnswerView({ check: (p) => this.backend.checkPlaces(p), open: this.open });
    t.items.push({ kind: "text", at, view });
    return view;
  }
}

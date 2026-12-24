// The places of an answer, gone through one by one. There is one way to a place
// for all that ask for one: a show of the answering side (by itself, and only
// where it takes nothing from the reader), the keys ⌥⌘J and ⌥⌘K, and a press.
//
// The places are those of one answer, in the order of its words: what a show
// asked for, and each path:line that the core has found.
import type { CheckedPlace, Place, ToolCall } from "./bridge/types";
import type { AnswerView, Fate, Mention } from "./answer";
import { dotted } from "./paint";

export type How = "auto" | "step" | "press";

/** How the screen was when a question was asked. */
export interface Asked {
  /** from the main pane, with its code in sight */
  main: boolean;
  path: string;
  /** the line at the top */
  top: number;
  /** what was selected, "" for nothing */
  selection: string;
  /** a selection went along */
  told: boolean;
}

/** Lines to bring on screen, looked up just now. */
export interface Landing {
  path: string;
  from: number;
  to: number;
  /** of the file when the place was written down: another one now, and the lines are not painted */
  hash: string;
  /** of the file as it is now */
  now: string;
  how: How;
  asked: Asked;
  /** false once something else is asked for */
  still: () => boolean;
}
/** no: nothing moved. */
export type Landed = "no" | "here" | "changed";

export interface TourHooks {
  check(places: Place[]): Promise<CheckedPlace[]>;
  land(l: Landing): Promise<Landed>;
  say(words: string): void;
  /** Gives what tells, later on, that the reader has asked for no other file since. */
  watch(): () => boolean;
}

/** What a turn of the conversation (chat.svelte.ts) has of it. */
export interface TourTurn {
  asked: Asked;
  phase: string;
  items: ({ kind: "text"; at: number; view: AnswerView } | { kind: "tool"; at: number; call: ToolCall; fate: Fate })[];
}

/** A place among those of its answer: the item it is in, and which one of its text (null: the item is a show). */
interface Spot {
  at: number;
  said: Mention | null;
}
interface Stop extends Spot {
  /** its number in the text, which holds until more is drawn; -1: a show */
  n: number;
  place: { path: string; from: number; to: number; hash: string };
}
const same = (a: Spot, b: Spot) => a.at === b.at && a.said?.key === b.said?.key && a.said?.nth === b.said?.nth;

/** The places of an answer that can be gone to. Those that follow each other and are the same are in one group. */
function groups(t: TourTurn): Stop[][] {
  const out: Stop[][] = [];
  const add = (s: Stop) => {
    const last = out[out.length - 1], p = last?.[0].place;
    if (p && p.path === s.place.path && p.from === s.place.from && p.to === s.place.to) last.push(s);
    else out.push([s]);
  };
  for (const it of t.items) {
    if (it.kind === "tool") {
      if (it.call.place && it.fate !== "gone") add({ at: it.at, said: null, n: -1, place: it.call.place });
    } else for (const { n, key, nth, place: c } of it.view.places()) add({ at: it.at, said: { key, nth }, n, place: { path: c.rel, from: c.from, to: c.to, hash: c.hash } });
  }
  return out;
}

export class Tour {
  /** the answer whose places these are */
  turn = $state.raw<TourTurn | null>(null);
  /** where the reader is: kept also when that place turns out to be gone */
  private spot = $state.raw<Spot | null>(null);
  /** the texts of answers are no state of the screen: they say when they have changed */
  private version = $state(0);
  /** one more with each step by key or button: the conversation goes along */
  steps = $state(0);
  /** what a step has come to, for those who do not see it: "자리 2/7, src/a.rs:12-20" */
  told = $state("");
  private seq = 0;
  /** the way that the reader asked for and that is not over yet, 0: none */
  private asked = 0;
  /** the answers that had their first place */
  private led = new WeakSet<TourTurn>();

  private groups = $derived.by(() => {
    this.version;
    return this.turn ? groups(this.turn) : [];
  });
  readonly count = $derived(this.groups.length);
  /** 1-based, 0 when the reader has gone to none of them yet */
  readonly index = $derived.by(() => {
    const s = this.spot;
    return s ? this.groups.findIndex((g) => g.some((x) => same(x, s))) + 1 : 0;
  });

  constructor(private readonly hooks: TourHooks) {}

  isNow(t: TourTurn, at: number): boolean {
    return this.turn === t && this.spot?.at === at && !this.spot.said;
  }

  clear() {
    this.seq++;
    this.asked = 0;
    this.told = "";
    this.put(null, null);
  }

  /** An answer has more places, or something else is known of them. newest: it is the last answer. */
  changed(t: TourTurn, newest: boolean) {
    this.version++;
    if (!newest || this.led.has(t) || !groups(t).length) return;
    this.led.add(t);
    this.put(t, null);
  }

  /** A show is done: open its place if that takes nothing from the reader, who may be on the way to another one. */
  shown(t: TourTurn, at: number) {
    if (this.asked) return;
    const s = this.find(t, at, -1);
    if (s) this.go(t, s, "auto");
  }

  /** A place was pressed. */
  press(t: TourTurn, at: number, n: number) {
    const s = this.find(t, at, n);
    if (s) this.go(t, s, "press");
  }

  step(by: 1 | -1) {
    const t = this.turn, all = this.groups;
    if (!t || !all.length) return this.hooks.say("답에 오갈 자리가 없습니다.");
    const s = this.spot;
    if (!s && by < 0) return this.hooks.say("아직 간 자리가 없습니다. ⌥⌘J 로 첫 자리에 갑니다.");
    let to: Stop[] | undefined;
    if (!s) to = all[0];
    else if (this.index) to = all[this.index - 1 + by];
    else {
      // where the reader is, is no place any more: the one after it or before it
      const it = t.items.find((x) => x.at === s.at);
      const n = it?.kind === "text" && s.said ? it.view.numberOf(s.said) : -1;
      const past = (x: Stop) => x.at > s.at || (x.at === s.at && x.n > n);
      to = by > 0 ? all.find((g) => past(g[0])) : all.filter((g) => !past(g[0])).pop();
    }
    if (to) {
      this.steps++;
      this.go(t, to[0], "step");
    } else if (by < 0) this.hooks.say("첫 자리입니다. 앞에는 더 없습니다.");
    else this.hooks.say(t.phase === "done" ? "마지막 자리입니다. 더 없습니다." : "아직 답이 오는 중입니다. 지금은 뒤에 자리가 더 없습니다.");
  }

  private find(t: TourTurn, at: number, n: number): Stop | undefined {
    return groups(t).flat().find((x) => x.at === at && x.n === n);
  }

  /** The one way to a place. */
  private async go(t: TourTurn, s: Stop, how: How) {
    const my = ++this.seq;
    if (how !== "auto") this.asked = my;
    try {
      await this.way(t, s, how, my);
    } finally {
      if (this.asked === my) this.asked = 0;
    }
  }

  private async way(t: TourTurn, s: Stop, how: How, my: number) {
    const still = () => my === this.seq;
    const alone = this.hooks.watch();
    if (how !== "auto") {
      this.told = "";
      this.led.add(t);
      this.put(t, s); // at once: the next press goes on from here
    }
    const { path, from, to, hash } = s.place;
    const now = (await this.hooks.check([{ path, from, to }]).catch(() => [] as CheckedPlace[]))[0];
    // a file that the reader asked for after this goes first
    if (!still() || !alone()) return;
    if (!now) {
      if (how !== "auto") this.hooks.say("이 자리를 확인하지 못해 열지 않았습니다.");
      return;
    }
    if (!now.ok) return this.tell(t, s.place, "gone");
    const got = await this.hooks.land({ path: now.rel, from, to, hash, now: now.hash, how, asked: t.asked, still }).catch(() => "no" as const);
    if (!still() || got === "no") return;
    if (how === "auto") this.put(t, s);
    this.tell(t, s.place, got === "changed" ? "changed" : "");
    if (how === "step" && this.index) this.told = `자리 ${this.index}/${this.count}, ${dotted(path)}:${from}${to > from ? `-${to}` : ""}`;
  }

  /** What is known of a place is said at each mention of it in the answer: none is gone to only to hear it again. */
  private tell(t: TourTurn, p: Stop["place"], fate: Fate) {
    for (const it of t.items) {
      if (it.kind === "text") it.view.tell(p, fate);
      else {
        const o = it.call.place;
        if (o && o.path === p.path && o.from === p.from && o.to === p.to) it.fate = fate;
      }
    }
    this.version++;
  }

  private put(t: TourTurn | null, s: Spot | null) {
    this.mark(null);
    this.turn = t;
    this.spot = s && { at: s.at, said: s.said };
    if (s) this.mark(s.said);
  }

  /** The place in a text is marked on its node, that of a show by the panel. */
  private mark(m: Mention | null) {
    const it = this.turn?.items.find((x) => x.at === this.spot?.at);
    if (it?.kind === "text") it.view.setNow(m);
  }
}

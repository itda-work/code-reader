// Errors and warnings of the file on screen, and what may be said of them. An
// empty list is not good news by itself: a tool that stopped half way, one that
// never saw the file and one that ran to its end all give one. So the words
// come from one place, verdict(), and it never says that there are no errors.
import type { Backend, Position, Problem, ProblemAnswer } from "./bridge/types";
import { isOutside, langOf, type Lang } from "./nav";

/** unknown: grey, plain: the usual letters. There is no tone for good news. */
export type Tone = "unknown" | "warn" | "bad" | "plain";

export interface Verdict {
  text: string;
  tone: Tone;
  /** of a text before the last change: drawn faint */
  dim: boolean;
  /** more, for the pointer over it */
  title: string;
}

/** What to do about a module that was not found: that it is not installed is only one way. */
export const MODULE_HINT = "설치했는지, 이름이 맞는지 보세요.";

const isCargo = (a: ProblemAnswer) => a.tool.startsWith("cargo");

/** What each tool leaves out even when it ran to its end. */
function limits(a: ProblemAnswer): string {
  if (isCargo(a)) return "기본 기능과 이 기기용 설정으로만 검사합니다. 설정으로 빠진 코드의 오류는 알 수 없습니다.";
  return a.tool ? `${a.tool}의 설정이 뺀 파일과 코드의 오류는 알 수 없습니다.` : "";
}

/** The numbers, "" when there are none. Modules that were not found may only be missing on this machine and are counted apart. */
export function counts(a: ProblemAnswer): string {
  const missing = a.items.filter((p) => p.missingModule).length;
  // the core's numbers count also what a list that was cut leaves out
  const of = (s: Problem["severity"]) => a.items.filter((p) => p.severity === s && !p.missingModule).length;
  const errors = a.truncated ? Math.max(a.errors, of("error")) : of("error");
  const warnings = a.truncated ? Math.max(a.warnings, of("warning")) : of("warning");
  return [
    errors ? `오류 ${errors}` : "", warnings ? `경고 ${warnings}` : "", missing ? `찾지 못한 모듈 ${missing}` : "",
  ].filter(Boolean).join(" · ");
}

function toneOf(a: ProblemAnswer): Tone {
  const real = a.items.filter((p) => !p.missingModule);
  if (a.errors > 0 && a.truncated || real.some((p) => p.severity === "error")) return "bad";
  return real.length ? "warn" : "unknown";
}

/** What a run that ended says: only words that hold for what the tool looked at. */
function result(a: ProblemAnswer, scope: "file" | "folder"): { text: string; tone: Tone } {
  const n = counts(a);
  if (scope === "file" && a.file === "none" && !n) return { text: "이 파일은 검사에 들지 않음", tone: "unknown" };
  const whole = scope === "file" ? a.file === "checked" : isCargo(a) ? a.whole : a.file === "checked";
  if (n) {
    // with nothing but missing modules the rest was not looked at to its end
    const only = a.items.every((p) => p.missingModule) && !a.truncated;
    return { text: only ? `${n} · 다 보지 못함` : n, tone: toneOf(a) };
  }
  if (!whole || !a.tool) return { text: "찾은 오류 0 · 다 보지 못함", tone: "unknown" };
  if (isCargo(a)) return { text: `${a.tool} 통과`, tone: "plain" };
  return { text: `${a.tool}가 알린 오류 0`, tone: "plain" };
}

/** What the status bar says of an answer (null: no file whose errors are looked for). */
export function verdict(a: ProblemAnswer | null, scope: "file" | "folder" = "file"): Verdict {
  const say = (text: string, tone: Tone, ...more: (string | undefined)[]): Verdict =>
    ({ text, tone, dim: false, title: more.filter(Boolean).join("\n") });
  if (!a) return say("", "unknown");
  const byHand = a.manual ? "스스로 검사하지 않습니다. 오류 목록의 ‘지금 검사’로 돌립니다." : "";
  const before = a.checkedAt > 0;
  const module = a.items.some((p) => p.missingModule) ? `찾지 못한 모듈은 ${MODULE_HINT}` : "";
  switch (a.state) {
    case "off":
      return say("오류 검사 끔", "unknown", "설정에서 켤 수 있습니다.");
    case "untrusted":
      return say("검사 안 함 (신뢰 안 함)", "unknown", a.reason);
    case "missing":
      // without a tool's name: a server that is there and does not know the question
      return a.tool ? say(`검사 안 함 (${a.tool.split(" ")[0]} 없음)`, "unknown", a.reason) : say(a.reason?.replace(/\.$/, "") || "검사 안 함", "unknown");
    case "waiting":
      return say("아직 검사 안 함", "unknown", a.reason, byHand);
    case "running": {
      if (!before) return say("검사 중…", "unknown", a.reason);
      const r = result(a, scope);
      return { ...say(`${r.text} · 다시 검사 중`, "unknown", "앞에 한 검사의 결과입니다.", module, a.reason, a.fileReason), dim: true };
    }
    case "failed": {
      const n = counts(a);
      return say(n ? `⚠ 검사 실패 · 그때까지 ${n}` : "⚠ 검사 실패", "warn", a.reason || "까닭을 알 수 없습니다.", module, byHand);
    }
    case "done": {
      const r = result(a, scope);
      const more = [module, a.reason, a.fileReason, limits(a), byHand];
      if (a.stale) return { ...say(`${r.text} (바뀌기 전 결과)`, r.tone === "bad" ? "bad" : "unknown", "검사를 시작한 뒤에 파일이 바뀌었습니다.", ...more), dim: true };
      return say(r.text, r.tone, ...more);
    }
    default: // a state this screen does not know
      return say("아직 모름", "unknown", a.reason);
  }
}

const before = (a: Position, b: Position) => a.line < b.line || (a.line === b.line && a.col < b.col);
/** In the order of the text. */
export const sortProblems = (items: Problem[]): Problem[] => [...items].sort(order);
const order = (a: Problem, b: Problem) => a.start.line - b.start.line || a.start.col - b.start.col;

/** The next problem after `from` (dir 1) or the last one before it (-1); past the end it goes on at the other. */
export function step(items: Problem[], from: Position, dir: 1 | -1): Problem | null {
  if (!items.length) return null;
  const all = sortProblems(items);
  if (dir > 0) return all.find((p) => before(from, p.start)) ?? all[0];
  // the first of those that begin at one place, as going forward finds it
  const last = all.filter((p) => before(p.start, from)).at(-1) ?? all[all.length - 1];
  return all.find((p) => !before(p.start, last.start)) ?? last;
}

/**
 * F2 and ⇧F2: where to go from `from`, and what to say. hash is that of the
 * text on screen: places found in another text are said to be so.
 */
export function stepProblem(a: ProblemAnswer | null, hash: string, from: Position, dir: 1 | -1): { to: Problem | null; say: string } {
  if (!a) return { to: null, say: "오류를 찾는 도구가 없는 파일입니다." };
  const to = step(a.items, from, dir);
  if (!to) {
    const v = verdict(a);
    return { to, say: v.title ? `${v.text}. ${v.title.split("\n")[0]}` : v.text };
  }
  return { to, say: a.stale || a.hash !== hash ? "바뀌기 전의 결과라 자리가 다를 수 있습니다" : "" };
}

/** Asks for the problems of the text on screen and keeps the last answer. */
export class ProblemController {
  answer: ProblemAnswer | null = null;
  private path = "";
  private hash = "";
  private gen = 0;
  private busy = false;
  private again = false;

  constructor(private asker: Pick<Backend, "problems">, private onchange: (a: ProblemAnswer | null) => void) {}

  /**
   * The text on screen is another one: what was found in the last one goes, and
   * it is asked. Not for a file that no tool looks at: no language of ours, or
   * a library's file outside the folder.
   */
  setText(path: string, hash: string) {
    if (!langOf(path) || isOutside(path)) path = hash = "";
    if (path === this.path && hash === this.hash) return;
    const same = path === this.path;
    this.path = path;
    this.hash = hash;
    this.gen++;
    this.busy = this.again = false;
    // of the same file the last answer stays until the next one, as of a text before
    this.put(same && path && this.answer ? { ...this.answer, stale: true } : null);
    this.ask();
  }

  /** Ask (again). Nothing is asked while nobody sees the window: asking has the tool run. */
  async ask(): Promise<void> {
    if (!this.path || (typeof document !== "undefined" && document.visibilityState === "hidden")) return;
    if (this.busy) {
      this.again = true;
      return;
    }
    this.busy = true;
    const my = this.gen;
    const a = await this.asker.problems(this.path).catch(() => null);
    if (my !== this.gen) return;
    this.busy = false;
    if (a) this.put(a);
    if (this.again) {
      this.again = false;
      return this.ask();
    }
  }

  private put(a: ProblemAnswer | null) {
    if (!a && !this.answer) return;
    this.answer = a;
    this.onchange(a);
  }
}

/**
 * Asks for the problems of a whole folder, one question of a language at a
 * time: files change faster than a large folder is looked through. What is
 * asked for meanwhile is asked once more after the answer.
 */
export class FolderProblems {
  private lang: Lang = "";
  private gen = 0;
  private busy = false;
  private again = false;

  constructor(
    private asker: (lang: Lang) => Promise<ProblemAnswer>,
    private got: (a: ProblemAnswer) => void,
    private failed: (why: string) => void,
  ) {}

  async ask(lang: Lang): Promise<void> {
    if (lang !== this.lang) {
      this.lang = lang;
      this.gen++;
      this.busy = this.again = false;
    }
    if (!lang) return;
    if (this.busy) {
      this.again = true;
      return;
    }
    this.busy = true;
    const my = this.gen;
    try {
      const a = await this.asker(lang);
      if (my === this.gen) this.got(a);
    } catch (e) {
      if (my === this.gen) this.failed(`폴더 전체의 오류를 묻지 못했습니다: ${(e as Error)?.message ?? e}`);
    }
    if (my !== this.gen) return;
    this.busy = false;
    if (this.again) {
      this.again = false;
      return this.ask(lang);
    }
  }
}

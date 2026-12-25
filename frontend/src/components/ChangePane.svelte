<script lang="ts">
  // One change of the inbox, over the code surface: the whole declaration in
  // the code font, with the removed lines in their place. Only the lines in
  // view are rendered; every line has the code's line height and none wraps.
  import { onDestroy, tick, untrack } from "svelte";
  import type { ChangeSet, TestReason } from "../lib/bridge/types";
  import type { Entry, Shown, Since } from "../lib/changes.svelte";
  import { changeWords, classWord, nameEnds, sizeWords } from "../lib/changewords";
  import { paneLines, placeOf, textOf } from "../lib/changeview";
  import { languageFor } from "../lib/cm/langs";
  import type { Asker } from "../lib/asked.svelte";
  import { groupComments, known } from "../lib/comments";
  import { anchored, askedDetails, askedWords, carry, detailsOf, groupsOf, Layout, nameFor, plainWords, reasonRow, wordsOf, writtenOf, type Detail, type AskedWords, type Group, type Spot, type Words } from "../lib/hunks";
  import { sameText, type Reasons, type Want } from "../lib/reasons.svelte";
  import { COLOURED, dotted, LINE_DRAWN, Painted, plain, signed, stats } from "../lib/paint";
  import type { Language } from "@codemirror/language";

  interface Props {
    entry: Entry;
    /** null: the keys are on the file's name */
    shown: Shown | null;
    lineHeight: number;
    /** the change since it was read, for a row that was read once */
    since?: Since | null;
    /** shown from the base all the same */
    fromBase?: boolean;
    /** of commits, not of the work tree */
    commits?: boolean;
    /** what was written along with the change (⌥⌘Y), and the list it is asked of */
    reasons: Reasons;
    /** what the AI picked from that (⌥⏎) */
    asker: Asker;
    set: ChangeSet | null;
    onreasons: () => void;
    onask: () => void;
    ontest: (t: Pick<TestReason, "path" | "line">) => void;
    onturn?: () => void;
    onmark: () => void;
    onopen: () => void;
    onclose: () => void;
  }
  let { entry, shown, lineHeight, since = null, fromBase = false, commits = false, reasons, asker, set, onreasons, onask, ontest, onturn, onmark, onopen, onclose }: Props = $props();

  let box = $state<HTMLDivElement>();
  let scrollTop = $state(0);
  let height = $state(600);
  let width = $state(0);
  let lang = $state.raw<Language | null>(null);
  /** the path whose language is known, if it has any */
  let langOf = $state("");

  // Every scan makes `shown` and the entry's file anew. What is costly below
  // hangs on values that stay equal, so a file that did not move is not drawn again.
  const row = $derived(shown?.row ?? null);
  const path = $derived(entry.path);
  const here = $derived(!!shown && shown.state !== "left");
  const view = $derived(since?.state === "ok" && !fromBase ? since.view : null);
  const change = $derived(view ? view.change : row?.change ?? null);
  const units = $derived(view ? view.units : entry.units);
  const sides = $derived(since?.state === "wait" ? null : view?.sides ?? entry.sides);
  /** the row is the file itself */
  const whole = $derived(row?.key === "" && !change);
  const lines = $derived(sides && here && (change || whole) ? paneLines(change, whole ? null : units, sides) : []);
  const oldText = $derived(sides ? textOf(sides, "old") : null);
  const newText = $derived(sides ? textOf(sides, "new") : null);
  const painted = $derived({ old: new Painted(oldText ?? "", lang), new: new Painted(newText ?? "", lang) });
  const first = $derived(Math.max(0, Math.floor(scrollTop / lineHeight) - 10));
  const last = $derived(Math.min(layout.length, Math.ceil((scrollTop + height) / lineHeight) + 10));
  const digits = $derived(Math.max(3, String(lines.reduce((m, l) => Math.max(m, l.oldNo, l.newNo), 0)).length));
  // wide signs take two places
  const wide = (s: string) => s.replace(/\t/g, "    ").replace(/[\u1100-\uffdc]/g, "  ").length;
  const widest = $derived(lines.reduce((m, l) => Math.max(m, l.text.length < m / 2 ? 0 : wide(l.text.slice(0, LINE_DRAWN))), 0));
  const words = $derived(view ? classWord(view.change) : shown ? [change?.cls === "changed" && entry.units?.parsed ? "바뀜" : "", changeWords(entry, shown)].filter(Boolean).join(" · ") : "");
  const stateWord = $derived(entry.file.kind === "unknown" ? "" : shown ? { unread: "안 읽음", again: "다시 바뀜", reverted: "읽은 뒤 되돌아감", gone: "읽은 뒤 사라짐", read: "읽음", left: "" }[shown.state] : "");

  const notes = $derived.by(() => {
    const out: string[] = [];
    if (!sides || !shown) return out;
    if (entry.file.kind === "unknown") out.push(entry.reason || "바뀌었는지 알 수 없습니다");
    if (sides.state === "missingOld") out.push(`${entry.reason}. ${commits ? "커밋의" : "지금"} 내용만 보입니다.`);
    if (since?.state === "no") out.push(`${since.reason}${shown.state === "again" ? " 기준부터의 변경을 모두 보입니다." : ""}`);
    if (view && !lines.some((l) => l.kind === "old" || l.kind === "new")) out.push("줄은 읽은 것과 같습니다. 이름이 같은 선언 가운데 놓인 순서나 줄에 보이지 않는 것이 바뀌었습니다.");
    if (shown.state === "reverted") out.push(whole && entry.file.kind !== "same" ? "읽었던 BOM이나 줄 끝의 변경이 되돌려졌습니다." : "읽었던 변경이 되돌려져 지금은 기준과 같습니다.");
    if (shown.state === "gone") out.push("읽었던 선언이 지금은 없고 기준에도 없습니다.");
    if (shown.state === "left") out.push("더는 기준과 다르지 않습니다.");
    if (row?.unsure || view?.change?.unsure) out.push("구문 오류가 있거나 이름이 같은 선언이 너무 많아, 어느 선언이 바뀌었는지는 짐작입니다.");
    for (const w of (whole && here && entry.units?.edges.split(",")) || []) {
      if (w === "bom+") out.push("파일 맨 앞에 바이트 순서 표시(BOM)가 더해졌습니다.");
      else if (w === "bom-") out.push("파일 맨 앞의 바이트 순서 표시(BOM)가 없어졌습니다.");
      else if (w) out.push(`줄 끝이 바뀌었습니다: ${{ lf: "모두 LF", crlf: "모두 CRLF", mixed: "LF와 CRLF가 섞임" }[w]}.`);
    }
    if (entry.large && here) out.push(`${entry.large} 선언으로 나누지 않고 파일 하나로 보입니다.`);
    if (lang && Math.max(oldText?.length ?? 0, newText?.length ?? 0) > COLOURED) out.push("글이 커서 색을 입히지 않았습니다.");
    if (lines.some((l) => l.text.length > LINE_DRAWN)) out.push(`긴 줄은 앞의 ${LINE_DRAWN.toLocaleString()}자까지만 보입니다. 바뀐 곳이 그 뒤에 있을 수 있습니다.`);
    if (change?.renamedFrom) out.push(`옛 이름: ${change.renamedFrom.split("\n").pop()}`);
    if (entry.file.oldPath) out.push(`옛 경로: ${entry.file.oldPath}`);
    if (entry.file.kind === "mode") out.push("실행 권한만 바뀌었습니다.");
    if (entry.file.kind === "lineEndings") out.push("줄 끝(CRLF, LF)만 바뀌었습니다.");
    if (sides.old?.invalidUtf8 || sides.new?.invalidUtf8) out.push("UTF-8이 아닌 바이트가 있어 �로 바꿔 보여 줍니다. 여기 보이지 않는 차이가 있을 수 있습니다.");
    return out;
  });

  // the header gives way from its left: the folders first, the declaration's name last
  const cut = $derived(path.lastIndexOf("/") + 1);
  // in one text: a sign knows of the Arabic letters that stand before it
  const trail = $derived([entry.path, ...(row ? [...row.container, ""] : [])].join(" › "));
  // its end stays whole however narrow: signs there, and the numbers in the title
  const end = $derived(nameEnds(row?.label ?? "")[0].length);

  /** What a side without text is. */
  function what(side: "old" | "new"): string {
    const f = sides?.[side];
    const link = side === "old" ? sides?.oldLink : sides?.newLink;
    if (link) return `링크 → ${link}`;
    if (!f || f.kind === "missing") return "없음";
    // git was stopped at the limit: how long it is, is not known
    const size = f.size < 0 ? "" : sizeWords(f.size);
    return `${{ text: "글", binary: "글이 아닌 파일", tooLarge: "4 MB를 넘는 파일", notFile: "보통 파일이 아님", missing: "" }[f.kind]}${size && ` · ${size}`}`;
  }
  const bare = $derived(!!sides && !!shown && whole && !lines.length && shown.state !== "left");

  $effect(() => {
    const my = path;
    lang = null;
    languageFor(my).then((p) => my === path && (lang = p.support?.language ?? null)).catch(() => {}).finally(() => my === path && (langOf = my));
  });

  // Another row, or the other text to start from, starts at its top; the same row that changed on disk stays where it is.
  const where = $derived(`${path}\n${shown?.id}\n${view ? "read" : since?.state}`);

  // ---- what was written along with it (⌥⌘Y): a row under each group of changed lines ----

  const NONE: { hunks: never[]; groups: never[] } = { hunks: [], groups: [] };
  /** Not for the change since it was read, nor where no line is there to explain. */
  const parts = $derived(reasons.on && set && sides && !view && since?.state !== "wait" && entry.file.kind !== "unknown" ? groupsOf(lines) : NONE);
  const want = $derived.by((): Want | null => {
    const c = row?.change, u = c?.new ?? c?.old;
    return parts.hunks.length ? { set: set!, row: shown!.id, path, token: sides!.token, name: nameFor(u?.name ?? ""), hunks: parts.hunks } : null;
  });
  const answer = $derived(want && langOf === path && reasons.answer && sameText(reasons.answer.to, want) ? reasons.answer.got : null);
  /** the new comments of each group */
  const said = $derived(want && langOf === path ? groupComments(parts.groups, lines, painted.new.comments(path), known(oldText ?? "", painted.old.comments(entry.file.oldPath || path))) : null);
  const written = $derived.by(() => {
    const a = answer;
    return a?.state === "ok" && said ? parts.groups.map((g, i) => writtenOf(g, parts.hunks, a, said[i], set!, painted.new.guesses(path))) : null;
  });
  const unread = $derived(answer?.state === "failed" ? `근거를 읽지 못함: ${answer.reason}` : "");
  const wordsAt = (g: number): Words => (written ? wordsOf(written[g]) : { head: unread || "근거를 찾는 중…", title: "", tail: "" });

  // why, picked by the AI: one row more under each, from the first question on, whether there is an answer or not
  const asks = $derived(asker.on ? want : null);
  const askRow = $derived(asks && said ? reasonRow(asks.name, parts, said) : null);
  const got = $derived(asks && asker.answer && sameText(asker.answer.to, asks) ? asker.answer.got : null);
  const phase = $derived(asks ? asker.phase(path, asks.row) : "");
  function askedAt(g: number): AskedWords {
    const a = got?.rows[0]?.[g];
    if (a && a.state !== "unasked") return askedWords(a, got!.reason, written?.[g] ?? null, unread);
    if (phase) return { text: phase === "asking" ? "까닭을 찾는 중…" : "차례를 기다리는 중", source: "" };
    // nothing to pick from any more: why it could not be asked once does not matter
    if (a && a.shown.commits + a.shown.comments + a.shown.tests === 0) return { text: "", source: "" };
    const why = asks && askRow ? asker.failure(path, asks.token, askRow, g) : null;
    return { text: why === null ? "" : `묻지 못함: ${why}`, source: "" };
  }
  const pickedOf = (g: number): Detail[] => {
    const a = got?.rows[0]?.[g];
    return a ? askedDetails(a) : [];
  };
  $effect(() => {
    const w = asks, r = askRow;
    untrack(() => asker.look(w, r));
  });
  onDestroy(() => asker.look(null, null));
  // What is told is of the row where ⌥⏎ was pressed: on another one, or with the pane gone, no key may agree to it.
  const pressedAt = $derived(`${path}\n${shown?.id}`); // the same after a scan
  $effect.pre(() => {
    pressedAt;
    return () => {
      // a button of the pane is another row's by then: the pane gets the keys, and ⏎ opens the code
      if (box && hadBefore?.closest(".change")) hadBefore = box;
      asker.decline();
    };
  });

  /** the groups that are open, and how many lines each had when that was last known: of the app's own, and picked */
  let open = $state.raw<number[]>([]);
  let held = new Map<number, number>(), heldPicks = new Map<number, number>();
  const details = $derived(new Map(open.flatMap((g): [number, Detail[]][] => (written?.[g] ? [[g, detailsOf(written[g])]] : unread ? [[g, [{ t: "remark", text: unread }]]] : []))));
  /** what was picked, before those; null while it is asked for again */
  const picks = $derived(got ? new Map(open.map((g) => [g, pickedOf(g)])) : null);
  const layout = $derived(new Layout(lines.length, parts.groups, parts.groups.map((_, g) => (open.includes(g) ? details.get(g)?.length ?? held.get(g) ?? 0 : 0)), !!asks,
    parts.groups.map((_, g) => (asks && open.includes(g) ? picks?.get(g)?.length ?? heldPicks.get(g) ?? 0 : 0))));
  /** a line that is open, by its number in the layout */
  const detailAt = (g: number, j: number) => (j < 0 ? picks?.get(g)?.[j + layout.picked(g)] : details.get(g)?.[j]);
  const spots = $derived(Array.from({ length: Math.max(0, last - first) }, (_, i) => layout.at(first + i)));
  const widestOpen = $derived([...details.values(), ...(picks?.values() ?? [])].flat().reduce((m, d) => Math.max(m, wide(d.text)), 0));
  /** the line a comment was found at */
  let marked = $state(0);
  /** px the lines must not get shorter than, or what is in sight could not keep its place */
  let floor = $state(0);

  $effect(() => {
    const w = want;
    untrack(() => reasons.ask(w));
  });
  onDestroy(() => reasons.ask(null));
  $effect(() => {
    for (const [g, d] of details) held.set(g, d.length);
    for (const [g, d] of picks ?? []) heldPicks.set(g, d.length);
  });

  // The same row with another text keeps open what was open; another row begins with all closed.
  let groupsWere: Group[] = [], whereWas = "";
  $effect.pre(() => {
    const now = parts.groups, at = where;
    untrack(() => {
      if (at !== whereWas) {
        open = [];
        held = new Map();
        heldPicks = new Map();
        floor = marked = 0;
      } else if (now !== groupsWere && now.length && open.length) {
        const to = open.flatMap((g) => carry([g], groupsWere, now).map((x) => [g, x] as const));
        held = new Map(to.map(([g, x]) => [x, held.get(g) ?? 0]));
        heldPicks = new Map(to.map(([g, x]) => [x, heldPicks.get(g) ?? 0]));
        open = [...held.keys()];
      }
      whereWas = at;
      if (now.length) groupsWere = now;
    });
  });

  // Rows of ours that come, go, grow or shrink leave what is in sight where it is (anchored).
  let layoutWas: Layout | null = null, linesWere: typeof lines | null = null, to: number | null = null;
  $effect.pre(() => {
    const now = layout, of = lines;
    untrack(() => {
      if (box && layoutWas && now !== layoutWas && of === linesWere && of.length) {
        const y = Math.max(0, anchored(layoutWas, now, box.scrollTop, box.clientHeight, lineHeight));
        if (y !== box.scrollTop) to = y;
        floor = y + box.clientHeight;
      }
      if (of !== linesWere) floor = marked = 0; // both are of the text that was
      layoutWas = now;
      linesWere = of;
    });
  });
  $effect(() => {
    layout;
    untrack(() => {
      if (to !== null && box) scrollTo(to);
      to = null;
    });
  });
  function scrollTo(y: number) {
    box!.scrollTop = y;
    scrollTop = box!.scrollTop;
  }

  function toggle(g: number) {
    open = open.includes(g) ? open.filter((x) => x !== g) : [...open, g];
  }

  /** The line of a comment, in this pane. */
  function toLine(no: number) {
    const k = layout.line(lines.findIndex((l) => l.newNo === no));
    marked = no;
    if (k * lineHeight < box!.scrollTop || (k + 1) * lineHeight > box!.scrollTop + box!.clientHeight) scrollTo(Math.max(0, k - 4) * lineHeight);
    box!.focus({ preventScroll: true });
  }

  /** ⇥ from row to row and to the links in what is open, also to one that is not drawn yet. By hand: the web view itself passes over buttons. */
  async function tab(e: KeyboardEvent) {
    if (!parts.groups.length) return;
    const dir = e.shiftKey ? -1 : 1, top = box!.getBoundingClientRect().top;
    const all = [...box!.querySelectorAll<HTMLElement>("button")], i = all.indexOf(e.target as HTMLElement);
    if (i < 0 && dir < 0) return;
    let to = i < 0 ? all.find((b) => b.getBoundingClientRect().top >= top) : all[i + dir];
    if (!to) {
      const ks = parts.groups.flatMap((_, g) => {
        const k = layout.group(g), ds = open.includes(g) ? details.get(g) ?? [] : [];
        return [k, ...ds.flatMap((d, j) => (isLink(d) ? [layout.detail(g) + j] : []))];
      }).filter((k) => (dir > 0 ? k >= last : k < first));
      const k = dir > 0 ? ks[0] : ks[ks.length - 1];
      if (k === undefined) {
        if (dir > 0) return; // out of the pane
        e.preventDefault();
        return box!.focus({ preventScroll: true });
      }
      e.preventDefault();
      scrollTo((k + 0.5) * lineHeight - box!.clientHeight / 2);
      await tick();
      to = box?.querySelector<HTMLElement>(`[data-spot="${keyOf(layout.at(k))}"] button`) ?? undefined;
    }
    e.preventDefault();
    if (!to || !box) return;
    const y = to.getBoundingClientRect().top - top;
    if (y < 0 || y + lineHeight > box.clientHeight) scrollTo(box.scrollTop + y - box.clientHeight / 2);
    to.focus({ preventScroll: true });
  }

  // The row or link that has the keys is known by what it is, not by its button: that can be
  // put elsewhere, drawn anew or be another's now. Where it is not there any more the pane has the keys.
  /** a spot as keyOf has it; "": of the pane */
  let had: string | null = null;
  /** what had them, while its text is asked for again; the next key is for the pane */
  let awaited = "";
  let groupsDrawn: Group[] = [], whereDrawn = "";
  $effect.pre(() => {
    spots;
    details;
    const now = parts.groups, at = where;
    untrack(() => {
      const a = document.activeElement;
      had = null;
      if (!box || !box.contains(a)) return;
      if (a !== box) had = a!.closest<HTMLElement>("[data-spot]")?.dataset.spot ?? "";
      else if (awaited) had = awaited;
      const m = had && /^([rd])(\d+)(.*)$/.exec(had);
      if (!m) return;
      const g = at === whereDrawn ? (now === groupsDrawn ? [+m[2]] : carry([+m[2]], groupsDrawn, now)) : [];
      had = g.length ? m[1] + g[0] + m[3] : "";
    });
  });
  $effect(() => {
    spots;
    details;
    groupsDrawn = parts.groups;
    whereDrawn = where;
    untrack(() => {
      awaited = "";
      const a = document.activeElement;
      if (had === null || !box || (a && a !== document.body && !box.contains(a))) return;
      const to = (had && box.querySelector<HTMLElement>(`[data-spot="${had}"] button`)) || box;
      if (to === box && had && groupsDrawn.length && !written && !unread) awaited = had;
      if (a !== to) to.focus({ preventScroll: true });
      had = null;
    });
  });

  // Where it goes is told over the code, which stays where it is; the keys go there, and back to what had them.
  let ask = $state<HTMLDivElement>();
  let hadBefore: Element | null = null;
  $effect.pre(() => {
    if (asker.notice) hadBefore = document.activeElement;
  });
  $effect(() => {
    if (!asker.notice) return;
    ask?.querySelector("button")?.focus({ preventScroll: true });
    return () => {
      const a = document.activeElement;
      if (a && a !== document.body && !ask?.contains(a)) return; // they went on meanwhile
      if (hadBefore instanceof HTMLElement && hadBefore !== document.body && hadBefore.isConnected) hadBefore.focus({ preventScroll: true });
      else box?.focus({ preventScroll: true });
    };
  });
  /** ⇥ between its two buttons: the web view passes over them. */
  function askKey(e: KeyboardEvent) {
    if (e.key === "Enter" && e.repeat) e.preventDefault(); // a key held down agrees to nothing
    if (e.key !== "Tab" || e.metaKey || e.ctrlKey || e.altKey) return;
    e.preventDefault();
    [...ask!.querySelectorAll("button")].find((b) => b !== document.activeElement)?.focus();
  }

  function scrolled() {
    scrollTop = box!.scrollTop;
    if (floor) floor = Math.min(floor, scrollTop + box!.clientHeight);
  }

  $effect(() => {
    where;
    untrack(() => {
      if (!box) return;
      box.scrollTop = box.scrollLeft = 0;
      scrollTop = 0;
      // a long declaration opens where it changes
      const i = lines.findIndex((l) => l.kind === "old" || l.kind === "new");
      const k = i < 0 ? i : layout.line(i);
      if (k * lineHeight > height * 0.7) box.scrollTop = (k - 4) * lineHeight;
    });
  });

  // The size of the code's letters changed: the line at the top stays.
  // svelte-ignore state_referenced_locally
  let drawnAt = lineHeight;
  $effect(() => {
    const now = lineHeight;
    untrack(() => {
      if (now === drawnAt) return;
      floor = 0;
      if (box) box.scrollTop = (box.scrollTop / drawnAt) * now; // every row of the pane is as high as a line
      drawnAt = now;
    });
  });

  export function focus() {
    box?.focus();
  }
  export function page(dir: 1 | -1) {
    if (box) box.scrollTop += dir * Math.max(lineHeight, box.clientHeight - 2 * lineHeight);
  }
  /** The line of the file the code opens at. */
  export function place(): number {
    return placeOf(lines, change, units);
  }
  export function probe() {
    return { path: entry.path, key: row?.key ?? null, state: shown?.state ?? null, since: since?.state ?? null, view: view ? "read" : "base", words, notes, lines: lines.map((l) => `${l.kind[0]} ${l.oldNo}/${l.newNo} ${l.text}`), drawn: last - first, parsed: stats.parsed,
      reasons: { on: reasons.on, rows: parts.groups.map((_, g) => plainWords(wordsAt(g))), open, details: [...details].map(([g, ds]) => [...(picks?.get(g) ?? []), ...ds].map((d) => d.text)), marked },
      asked: { on: asker.on, notice: asker.notice, run: asker.run && { at: asker.run.at, files: asker.run.items.map((i) => i.path) }, rows: asks ? parts.groups.map((_, g) => { const w = askedAt(g); return w.text + w.source; }) : [] } };
  }

  const isLink = (d: Detail | undefined) => d?.t === "comment" || (d?.t === "test" && !commits);
  const keyOf = (s: Spot) => (s.t === "line" ? s.line : s.t === "reason" ? `r${s.g}` : s.t === "asked" ? `a${s.g}` : `d${s.g}.${s.j}`);

  const pieces = (l: (typeof lines)[number]) =>
    l.kind === "gap" ? [{ text: l.text, cls: "" }] : l.newNo ? painted.new.line(l.newNo, l.text) : l.oldNo ? painted.old.line(l.oldNo, l.text) : plain(l.text, "");
</script>

<section class="change" data-testid="change-pane" aria-label="변경">
  <header>
    <span class="title" title={dotted([entry.path, ...(row ? [...row.container, row.label] : [])].join(" › "))}><span class="path">{dotted(entry.path, 0, cut)}</span><span class="path in">{dotted(trail, cut)}</span>{#if row}<b>{dotted(row.label, 0, end)}</b><b class="end">{signed(row.label, end)}</b>{/if}</span>
    {#if words}<span class="dim">{words}</span>{/if}
    {#if stateWord}<span class={["state", shown?.state]} data-testid="change-state">{stateWord}</span>{/if}
    <span class="grow"></span>
    {#if since}
      <span class="turn" role="group" aria-label="무엇부터의 변경을 볼지" title={since.state === "no" ? dotted(since.reason) : "⌥⌘0으로 바꾸기"} data-testid="change-turn">
        <button aria-pressed={!!view || since.state === "wait"} disabled={since.state !== "ok"} onclick={() => fromBase && onturn?.()}>읽은 뒤부터</button><button aria-pressed={!view && since.state !== "wait"} disabled={since.state === "wait"} onclick={() => view && onturn?.()}>기준부터</button>
        {#if since.state === "ok"}<kbd>⌥⌘0</kbd>{/if}
      </span>
    {/if}
    {#if shown && entry.file.kind !== "unknown"}
      <button onclick={onmark} title="읽음으로 표시하고 다음 안 읽은 것으로">{shown.state === "read" || shown.state === "left" ? "다음" : "읽음"} <kbd>⌘⏎</kbd></button>
    {/if}
    <button class="icon" onclick={onclose} title="코드로 (esc)">닫기</button>
  </header>
  {#each notes as n}<p class="note">{dotted(n)}</p>{/each}
  {#if asker.notice}
    <div class="over">
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <div class="ask" role="dialog" aria-label="까닭 찾기" tabindex="-1" bind:this={ask} onkeydown={askKey} data-testid="ask-notice">
        <p>바뀐 줄(지운 줄도), 그 줄을 쓴 커밋의 메시지, 새 주석과 시험의 이름이 Anthropic으로 갑니다. 누를 때마다 구독으로 지금 파일부터 아래로 10개까지 차례로 묻습니다. 비밀 이름의 파일은 보내지 않지만, 커밋 메시지나 다른 파일에 적힌 비밀은 가려내지 못합니다.</p>
        <button onclick={() => asker.agree()}>묻기</button>
        <button onclick={() => asker.decline()}>그만두기</button>
      </div>
    </div>
  {/if}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <div class="body" tabindex="0" role="region" aria-label="바뀐 줄" bind:this={box} bind:clientHeight={height} bind:clientWidth={width}
    onscroll={scrolled} onkeydown={(e) => {
      awaited = "";
      if (e.key === "Tab" && !e.metaKey && !e.ctrlKey && !e.altKey) return void tab(e);
      // ⏎ and Space on a row are that row's, and a key held down presses it once
      if (e.target !== box) return void (e.repeat && (e.key === "Enter" || e.key === " ") && e.preventDefault());
      if (e.key === "Enter" && !e.metaKey && !e.ctrlKey && !e.altKey && !e.shiftKey) {
        e.preventDefault();
        onopen();
      }
    }}>
    {#if !shown}
      <p class="empty">
        {#if entry.status === "failed"}읽지 못했습니다: {dotted(entry.reason ?? "")}
        {:else if entry.status === "wait"}{entry.loading ? "선언으로 나누는 중…" : "아직 나누지 않은 파일입니다. ⏎로 나눕니다."}
        {:else}이 파일의 변경 {entry.rows.length}개. ⏎나 ↓로 읽습니다.{/if}
      </p>
    {:else if entry.status === "failed"}
      <p class="empty">읽지 못했습니다: {dotted(entry.reason ?? "")}</p>
    {:else if !sides}
      <p class="empty">{shown.state === "left" ? "" : "여는 중…"}</p>
    {:else if bare}
      <dl>
        <dt>{commits ? "커밋 전" : view ? "읽은 글" : "기준"}</dt><dd>{dotted(what("old"))}</dd>
        <dt>{commits ? "커밋 뒤" : "지금"}</dt><dd>{dotted(what("new"))}</dd>
      </dl>
    {:else}
      <div class="lines" style:height="{Math.max(layout.length * lineHeight, floor)}px" style:--digits={digits} style:min-width="calc({Math.max(widest + 2 * digits + 8, widestOpen && widestOpen + 6)}ch + 16px)">
        {#each spots as s, k (keyOf(s))}
          {#if s.t === "reason"}
            {@const w = wordsAt(s.g)}
            <div class="reason" data-spot={keyOf(s)} style:top="{(first + k) * lineHeight}px"><button class="why" data-group={s.g} style:width="{width}px" aria-expanded={open.includes(s.g)} title={dotted(plainWords(w))} onclick={() => toggle(s.g)}><span class="fold">{open.includes(s.g) ? "▾" : "▸"}</span><span>{dotted(w.head)}</span>{#if w.title}<span class="subject" style:min-width="min(2em, {w.title.length * 0.24}em)">{dotted(w.title)}</span><span>{w.tail}</span>{/if}</button></div>
          {:else if s.t === "asked"}
            {@const w = askedAt(s.g)}
            <div class="reason" data-spot={keyOf(s)} style:top="{(first + k) * lineHeight}px"><div class="why asked" data-asked={s.g} style:width="{width}px" title={signed(w.text + w.source) || undefined}><span class="gloss">{signed(w.text)}</span>{#if w.source}<span class="source">{signed(w.source)}</span>{/if}</div></div>
          {:else if s.t === "detail"}
            {@const d = detailAt(s.g, s.j)}
            <div class={["reason", "detail", d?.t]} data-spot={keyOf(s)} style:top="{(first + k) * lineHeight}px">{#if d?.t === "comment"}<button onclick={() => toLine(d.no)}>{dotted(d.text)}</button>{:else if d?.t === "test" && !commits}<button onclick={() => ontest(d)}>{dotted(d.text)}</button>{:else}<span class="words">{dotted(d?.text ?? "")}</span>{/if}</div>
          {:else}
            {@const l = lines[s.line]}
            <div class={["line", l.kind, { marked: marked > 0 && l.newNo === marked && reasons.on }]} style:top="{(first + k) * lineHeight}px"><span class="no">{l.oldNo || ""}</span><span class="no">{l.newNo || ""}</span><span class="sign">{l.kind === "old" ? "-" : l.kind === "new" ? "+" : ""}</span><span class="text">{#each pieces(l) as p}{#if p.cls}<span class={p.cls}>{p.text}</span>{:else}{p.text}{/if}{/each}</span></div>
          {/if}
        {/each}
      </div>
    {/if}
  </div>
  <footer>
    <button aria-pressed={reasons.on} onclick={onreasons} title="바뀐 줄 아래에 함께 적힌 커밋 메시지, 주석, 시험을 보이기" data-testid="change-reasons"><kbd>⌥⌘Y</kbd> 적힌 근거</button>{#if asker.run}<button onclick={() => asker.stop()} title="까닭 찾기를 멈추기" data-testid="ask-stop">{asker.run.at + 1}/{asker.run.items.length} · 멈추기</button>{:else}<button onclick={onask} title="적힌 근거에서 이 변경의 까닭을 AI가 고르게 하기" data-testid="ask-reasons"><kbd>⌥⏎</kbd> 까닭 찾기</button>{/if}<span><kbd>⏎</kbd> {commits ? "지금 파일에서 열기" : "코드에서 열기"}</span><span><kbd>⌥⌘↓</kbd> <kbd>⌥⌘↑</kbd> 다음·이전 안 읽은 것</span><span><kbd>Space</kbd> 아래로</span><span><kbd>⇧⌘⏎</kbd> 표시 되돌리기</span><span><kbd>esc</kbd> 코드로</span>
  </footer>
</section>

<style>
  .change {
    display: flex;
    flex-direction: column;
    height: 100%;
    background: var(--bg);
  }
  header {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 5px 8px 5px 14px;
    white-space: nowrap;
    background: var(--panel);
    border-bottom: 1px solid var(--panel-border);
  }
  .title {
    display: flex;
    min-width: 0;
    overflow: hidden;
  }
  .title > * {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    white-space: pre;
    text-overflow: ellipsis;
  }
  .title > .path {
    flex-shrink: 1000000;
    color: var(--muted);
  }
  .title > .in {
    flex-shrink: 1000;
  }
  .title > .end {
    flex-shrink: 0;
  }
  .dim {
    color: var(--dim);
  }
  header > .dim {
    flex: none;
    color: var(--muted);
    font-size: 12px;
  }
  .state {
    flex: none;
    font-size: 12px;
    color: var(--accent);
  }
  .state.again,
  .state.reverted,
  .state.gone {
    color: var(--warn);
  }
  .state.read {
    color: #95f38b;
  }
  .grow {
    flex: 1;
  }
  header button {
    flex: none;
    padding: 2px 8px;
    font-size: 12px;
  }
  .turn {
    display: flex;
    flex: none;
    align-items: center;
  }
  .turn button {
    color: var(--muted);
    border-radius: 0;
  }
  .turn button:first-child {
    border-radius: 4px 0 0 4px;
  }
  .turn button + button {
    border-left: none;
    border-radius: 0 4px 4px 0;
  }
  .turn button[aria-pressed="true"] {
    color: var(--bg);
    background: var(--accent);
  }
  .turn button:disabled:not([aria-pressed="true"]) {
    opacity: 0.5;
  }
  .turn kbd {
    margin-left: 6px;
  }
  .icon {
    background: none;
    border-color: transparent;
  }
  .note {
    margin: 0;
    padding: 4px 14px;
    font-size: 12px;
    line-height: 1.5;
    color: var(--warn);
    background: #2f2f3a;
    -webkit-user-select: text;
    user-select: text;
  }
  .body {
    flex: 1;
    min-height: 0;
    overflow: auto;
    outline: none;
  }
  .body:focus-visible {
    box-shadow: inset 2px 0 0 var(--accent);
  }
  .empty,
  dl {
    margin: 0;
    padding: 24px 28px;
    color: var(--muted);
  }
  dl {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: 6px 16px;
    -webkit-user-select: text;
    user-select: text;
  }
  dd {
    margin: 0;
    color: var(--fg);
    overflow-wrap: anywhere;
  }
  .lines {
    position: relative;
    font-family: var(--code-font-family);
    font-size: var(--code-font-size);
    line-height: var(--code-line-height);
    -webkit-font-smoothing: var(--code-smoothing);
    font-variant-ligatures: var(--code-ligatures);
    font-kerning: none;
    tab-size: 4;
  }
  .line {
    position: absolute;
    left: 0;
    right: 0;
    height: var(--code-line-height);
    white-space: pre;
  }
  .line.old {
    background: #4a2c38;
  }
  .line.new {
    background: #28432f;
  }
  .no {
    display: inline-block;
    box-sizing: content-box;
    width: calc(var(--digits) * 1ch);
    padding-left: 1ch;
    text-align: right;
    color: #a3a4b7;
  }
  .sign {
    display: inline-block;
    width: 3ch;
    text-align: center;
    color: #a3a4b7;
  }
  .text {
    unicode-bidi: isolate;
    -webkit-user-select: text;
    user-select: text;
  }
  .gap .text {
    color: #7682b8;
  }
  .line :global(.cm-doc-comment) {
    color: #9fb0f9;
  }
  .line :global(.cut) {
    color: var(--warn);
  }
  .line :global(.hidden-char) {
    color: #ff79c6;
  }
  .line.marked {
    box-shadow: inset 3px 0 0 var(--muted);
  }
  /* What was written along with the lines above: as high as a line of code, in one quiet colour. */
  .reason {
    position: absolute;
    left: 0;
    right: 0;
    height: var(--code-line-height);
    white-space: pre;
    color: var(--muted);
    background: var(--panel);
  }
  .reason button {
    height: 100%;
    padding: 0;
    color: inherit;
    line-height: inherit;
    text-align: left;
    white-space: pre;
    background: none;
    border: none;
    border-radius: 0;
  }
  .reason button:focus-visible {
    outline-offset: -2px;
  }
  /* it stays at the left however far the code is moved */
  .reason .why {
    position: sticky;
    left: 0;
    display: flex;
    padding: 0 14px 0 8px;
    overflow: hidden;
    font: 12px/var(--code-line-height) -apple-system, BlinkMacSystemFont, "Apple SD Gothic Neo", sans-serif;
  }
  .why > * {
    flex: none;
  }
  .why > .fold {
    width: 16px;
  }
  /* the title gives way first, then what comes last */
  .why > :last-child {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .why > .subject {
    flex: 0 1000000 auto;
    overflow: hidden;
    text-overflow: ellipsis;
    unicode-bidi: isolate;
  }
  .why.asked {
    box-sizing: border-box;
    padding-left: 24px;
    -webkit-user-select: text;
    user-select: text;
  }
  .asked > * {
    overflow: hidden;
    text-overflow: ellipsis;
    unicode-bidi: isolate;
  }
  /* neither is seen without the other, however narrow: the quote gives way first, and keeps where it is from */
  .asked > .gloss {
    flex: 0 1 auto;
    min-width: 0;
  }
  .asked > .source {
    flex: 0 1000000 auto;
    min-width: 11em;
  }
  .over {
    position: relative;
    z-index: 1;
  }
  .ask {
    position: absolute;
    left: 0;
    right: 0;
    padding: 10px 14px;
    color: var(--fg);
    background: var(--panel);
    border-bottom: 1px solid var(--panel-border);
    outline: none;
  }
  .ask p {
    margin: 0 0 8px;
    font-size: 12px;
    line-height: 1.6;
  }
  .detail {
    padding-left: 24px;
  }
  .detail.message {
    padding-left: calc(24px + 2ch);
  }
  .detail button:hover {
    text-decoration: underline;
  }
  .words {
    -webkit-user-select: text;
    user-select: text;
  }
  footer button {
    padding: 0;
    color: inherit;
    background: none;
    border: none;
  }
  footer button[aria-pressed="true"] {
    color: var(--fg);
  }
  footer {
    display: flex;
    gap: 16px;
    padding: 4px 14px;
    overflow: hidden;
    font-size: 11px;
    white-space: nowrap;
    color: var(--muted);
    background: var(--panel);
    border-top: 1px solid var(--panel-border);
  }
</style>

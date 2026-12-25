// Test transport: the real Go core behind tools/harness, over HTTP + SSE.
import type { Backend, ChatEvent, CheckedPlace, LangChanged, LangStatus, MenuCommand, ModProgress, ReadMark, SearchDone, SearchResults } from "./types";
import type { Lang } from "../nav";
import { askedOf } from "./asked";

// Calls per method, for the size and end-to-end tests (window.__calls).
const calls: Record<string, number> = {};
(globalThis as any).__calls = calls;

// Per-call times when a test asks for them (window.__timing = []): the core's
// own time (Server-Timing from the harness), until the reply's headers, and
// until its body is read and parsed.
async function call<T>(method: string, ...args: unknown[]): Promise<T> {
  calls[method] = (calls[method] ?? 0) + 1;
  const t0 = performance.now();
  const res = await fetch(`/api/${method}`, { method: "POST", body: JSON.stringify(args) });
  const t1 = performance.now();
  const body = await res.json();
  const timing = (globalThis as any).__timing;
  if (Array.isArray(timing)) {
    const core = Number(/dur=([\d.]+)/.exec(res.headers.get("Server-Timing") ?? "")?.[1] ?? NaN);
    timing.push({ method, start: t0, core, headers: t1 - t0, parsed: performance.now() - t0 });
  }
  if (body.error) throw new Error(body.error);
  return body.value as T;
}

export function httpBackend(): Backend {
  const listeners = new Set<(p: string) => void>();
  const langListeners = new Set<(s: LangStatus) => void>();
  const changeListeners = new Set<(c: LangChanged) => void>();
  const resultListeners = new Set<(r: SearchResults) => void>();
  const doneListeners = new Set<(d: SearchDone) => void>();
  const modListeners = new Set<(p: ModProgress) => void>();
  const gitListeners = new Set<() => void>();
  const chatListeners = new Set<(e: ChatEvent) => void>();
  const movedListeners = new Set<() => void>();
  const problemListeners = new Set<(m: { lang: Lang }) => void>();
  const menuListeners = new Set<(c: MenuCommand) => void>();
  let source: EventSource | null = null;
  const ensure = () => {
    if (source) return;
    source = new EventSource("/api/events");
    source.onmessage = (e) => {
      const msg = JSON.parse(e.data);
      if (msg.name === "file:changed") listeners.forEach((cb) => cb(msg.data.path));
      if (msg.name === "lsp:status") langListeners.forEach((cb) => cb(msg.data));
      if (msg.name === "lsp:changed") changeListeners.forEach((cb) => cb(msg.data));
      if (msg.name === "lsp:modules") modListeners.forEach((cb) => cb(msg.data));
      if (msg.name === "git:changed") gitListeners.forEach((cb) => cb());
      if (msg.name === "search:results") resultListeners.forEach((cb) => cb({ ...msg.data, matches: msg.data.matches ?? [] }));
      if (msg.name === "search:done") doneListeners.forEach((cb) => cb(msg.data));
      if (msg.name === "changes:moved") movedListeners.forEach((cb) => cb());
      if (msg.name === "lsp:problems") problemListeners.forEach((cb) => cb(msg.data));
      if (msg.name === "menu") menuListeners.forEach((cb) => cb(msg.data));
      if (msg.name === "chat") chatListeners.forEach((cb) => cb(msg.data));
    };
  };
  const on = <T>(set: Set<(v: T) => void>) => (cb: (v: T) => void) => {
    ensure();
    set.add(cb);
    return () => set.delete(cb);
  };
  return {
    kind: "harness",
    // No window here; a test can still draw the band with ?titlebar=1.
    titleBar: new URLSearchParams(location.search).has("titlebar"),
    // counted so a test can see that a double click on the band asked for it
    dragWindow: () => {},
    toggleMaximise: () => { (window as any).__zoomCount = ((window as any).__zoomCount ?? 0) + 1; },
    isFullscreen: async () => new URLSearchParams(location.search).has("fullscreen"),
    info: () => call("Info"),
    typography: () => call("Typography"),
    openRepo: (p) => call("OpenRepo", p),
    pickRepo: () => call("PickRepo"),
    currentRepo: () => call("CurrentRepo"),
    recentRepos: async () => (await call<string[]>("RecentRepos")) ?? [],
    listFiles: async () => {
      const l = await call<any>("ListFiles");
      return { ...l, files: l.files ?? [] };
    },
    readFile: (p) => call("ReadFile", p),
    watchFile: (p, h) => call("WatchFile", p, h),
    watchSide: (p, h) => call("WatchSide", p, h),
    readOutside: (p) => call("ReadOutside", p),
    readImage: (p) => call("ReadImage", p),
    places: () => call("Places"),
    setPlaces: (root, p) => call("SetPlaces", root, p),
    setTitle: (t) => call("SetTitle", t),
    onFileChanged: on(listeners),
    changes: async (base) => {
      const s = await call<any>("Changes", base);
      return { ...s, files: s.files ?? [], notes: s.notes ?? [] };
    },
    commitChanges: async (commits) => {
      const s = await call<any>("CommitChanges", commits);
      return { ...s, files: s.files ?? [], notes: s.notes ?? [] };
    },
    recentCommits: async (more) => ((await call<any[]>("RecentCommits", more)) ?? []).map((c) => ({ ...c, parents: c.parents ?? [] })),
    changeText: (set, p) => call("ChangeText", set, p),
    readMarks: async (set, paths) => (await call<Record<string, Record<string, ReadMark>>>("ReadMarks", set, paths)) ?? {},
    readText: async (set, p, key) => (await call<string | null>("ReadText", set, p, key)) ?? null,
    keptTexts: () => call("KeptTexts"),
    clearTexts: (all) => call("ClearTexts", all),
    setRead: (set, p, token, units, undo) => call("SetRead", set, p, token, units, undo),
    changeReasons: async (set, p, token, name, hunks) => {
      const r = await call<any>("ChangeReasons", set, p, token, name, hunks);
      return {
        ...r, tests: r.tests ?? [], hunks: (r.hunks ?? []).map((h: any) => ({ ...h, commits: h.commits ?? [] })),
        commits: (r.commits ?? []).map((c: any) => ({ ...c, body: c.body ?? [] })),
      };
    },
    askReasons: async (set, p, token, rows) => askedOf(await call("AskReasons", set, p, token, rows)),
    knownReasons: async (set, p, token, rows) => askedOf(await call("KnownReasons", set, p, token, rows)),
    stopReasons: () => call("StopReasons"),
    setBase: (base) => call("SetBase", base),
    watchChanges: (on) => call("WatchChanges", on),
    onChangesMoved: on(movedListeners),
    trust: () => call("Trust"),
    setTrust: (on) => call("SetTrust", on),
    languages: async () => (await call<LangStatus[]>("Languages")) ?? [],
    definition: (p, l, c) => call("Definition", p, l, c),
    references: (p, l, c) => call("References", p, l, c),
    implementation: (p, l, c) => call("Implementation", p, l, c),
    outline: (p) => call("Outline", p),
    symbols: (q) => call("Symbols", q),
    onLangStatus: on(langListeners),
    onLangChanged: on(changeListeners),
    calls: async (p, l, c, n, s) => {
      const a = await call<any>("Calls", p, l, c, n, s);
      return { ...a, edges: a.edges ?? [] };
    },
    types: async (p, l, c, n, s) => {
      const a = await call<any>("Types", p, l, c, n, s);
      return { ...a, edges: a.edges ?? [] };
    },
    modules: async (lang, p, side) => {
      const a = await call<any>("Modules", lang, p, side);
      return { ...a, edges: (a.edges ?? []).map((e: any) => ({ ...e, sites: e.sites ?? [] })), files: a.files ?? [] };
    },
    onModules: on(modListeners),
    hover: (p, l, c) => call("Hover", p, l, c),
    highlights: (p, l, c) => call("Highlights", p, l, c),
    problems: (p) => call("Problems", p),
    folderProblems: (lang) => call("FolderProblems", lang),
    checkNow: (lang) => call("CheckNow", lang),
    onProblems: on(problemListeners),
    useCounts: async (p, at) => {
      const a = await call<any>("UseCounts", p, at);
      return { ...a, counts: a.counts ?? [] };
    },
    inlayTypes: async (p, from, to) => {
      const a = await call<any>("InlayTypes", p, from, to);
      return { ...a, hints: a.hints ?? [] };
    },
    semantic: async (p) => {
      const a = await call<any>("Semantic", p);
      return { ...a, marks: a.marks ?? [] };
    },
    lastAuthors: async (p, h, decls) => {
      const a = await call<any>("LastAuthors", p, h, decls);
      return { ...a, items: a.items ?? [] };
    },
    onGitChanged: on(gitListeners),
    inlays: () => call("Inlays"),
    setInlays: (v) => call("SetInlays", v),
    view: () => call("View"),
    setView: (v) => call("SetView", v),
    screen: () => call("Screen"),
    setCodeSize: (px) => call("SetCodeSize", px),
    setReopen: (on) => call("SetReopen", on),
    settingsInfo: () => call("SettingsInfo"),
    copySettingsPath: () => call("CopySettingsPath"),
    onMenu: on(menuListeners),
    search: (o) => call("Search", o),
    cancelSearch: () => call("CancelSearch"),
    onSearchResults: on(resultListeners),
    onSearchDone: on(doneListeners),
    chatState: () => call("ChatState"),
    chatAsk: (q) => call("ChatAsk", q),
    chatAttach: (q) => call("ChatAttach", q),
    chatStop: () => call("ChatStop"),
    chatNew: () => call("ChatNew"),
    chatResume: () => call("ChatResume"),
    onChat: on(chatListeners),
    checkPlaces: async (p) => (await call<CheckedPlace[]>("CheckPlaces", p)) ?? [],
    chatPanel: () => call("ChatPanel"),
    setChatPanel: (p) => call("SetChatPanel", p),
  };
}

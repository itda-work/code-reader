// The only screen module that knows about Wails. It talks to the binding type
// (App in main/app.go) through the globals the Wails runtime injects.
import type { Backend } from "./types";
import { askedOf } from "./asked";

type Bound = Record<string, (...args: unknown[]) => Promise<any>>;

interface WailsWindow {
  wails?: { flags: { deferDragToMouseMove: boolean } };
  go?: { main?: { App?: Bound } };
  runtime?: {
    EventsOn(name: string, cb: (data: any) => void): () => void;
    WindowToggleMaximise(): void;
    WindowIsFullscreen(): Promise<boolean>;
  };
}

export function wailsAvailable(): boolean {
  return !!(window as unknown as WailsWindow).go?.main?.App;
}

export function wailsBackend(): Backend {
  const w = window as unknown as WailsWindow;
  const app = w.go!.main!.App!;
  // Ask the system for a window drag at the press itself, not once the pointer
  // has moved: some macOS 27.2 machines refuse the late one, some refuse both
  // (then dragWindow moves the window, #24).
  if (w.wails) w.wails.flags.deferDragToMouseMove = false;
  return {
    kind: "wails",
    titleBar: true, // main.go hides the system title; the window buttons stay over the page
    toggleMaximise: () => w.runtime!.WindowToggleMaximise(),
    dragWindow: () => void app.DragWindow(),
    isFullscreen: async () => !!(await w.runtime!.WindowIsFullscreen()),
    info: () => app.Info(),
    typography: () => app.Typography(),
    openRepo: (p) => app.OpenRepo(p),
    pickRepo: () => app.PickRepo(),
    currentRepo: () => app.CurrentRepo(),
    recentRepos: async () => (await app.RecentRepos()) ?? [],
    listFiles: async () => {
      const l = await app.ListFiles();
      return { ...l, files: l.files ?? [] };
    },
    readFile: (p) => app.ReadFile(p),
    watchFile: (p, h) => app.WatchFile(p, h),
    watchSide: (p, h) => app.WatchSide(p, h),
    readOutside: (p) => app.ReadOutside(p),
    readImage: (p) => app.ReadImage(p),
    places: () => app.Places(),
    setPlaces: (root, p) => app.SetPlaces(root, p),
    setTitle: (t) => app.SetTitle(t),
    onFileChanged: (cb) => w.runtime!.EventsOn("file:changed", (d: { path: string }) => cb(d.path)),
    changes: async (base) => {
      const s = await app.Changes(base);
      return { ...s, files: s.files ?? [], notes: s.notes ?? [] };
    },
    commitChanges: async (commits) => {
      const s = await app.CommitChanges(commits);
      return { ...s, files: s.files ?? [], notes: s.notes ?? [] };
    },
    recentCommits: async (more) => ((await app.RecentCommits(more)) ?? []).map((c: any) => ({ ...c, parents: c.parents ?? [] })),
    changeText: (set, p) => app.ChangeText(set, p),
    readMarks: async (set, paths) => (await app.ReadMarks(set, paths)) ?? {},
    readText: async (set, p, key) => (await app.ReadText(set, p, key)) ?? null,
    keptTexts: () => app.KeptTexts(),
    clearTexts: (all) => app.ClearTexts(all),
    setRead: (set, p, token, units, undo) => app.SetRead(set, p, token, units, undo),
    changeReasons: async (set, p, token, name, hunks) => {
      const r = await app.ChangeReasons(set, p, token, name, hunks);
      return {
        ...r, tests: r.tests ?? [], hunks: (r.hunks ?? []).map((h: any) => ({ ...h, commits: h.commits ?? [] })),
        commits: (r.commits ?? []).map((c: any) => ({ ...c, body: c.body ?? [] })),
      };
    },
    askReasons: async (set, p, token, rows) => askedOf(await app.AskReasons(set, p, token, rows)),
    knownReasons: async (set, p, token, rows) => askedOf(await app.KnownReasons(set, p, token, rows)),
    stopReasons: () => app.StopReasons(),
    setBase: (base) => app.SetBase(base),
    watchChanges: (on) => app.WatchChanges(on),
    onChangesMoved: (cb) => w.runtime!.EventsOn("changes:moved", () => cb()),
    trust: () => app.Trust(),
    setTrust: (on) => app.SetTrust(on),
    languages: async () => (await app.Languages()) ?? [],
    definition: (p, l, c) => app.Definition(p, l, c),
    references: (p, l, c) => app.References(p, l, c),
    implementation: (p, l, c) => app.Implementation(p, l, c),
    outline: (p) => app.Outline(p),
    symbols: (q) => app.Symbols(q),
    onLangStatus: (cb) => w.runtime!.EventsOn("lsp:status", cb),
    onLangChanged: (cb) => w.runtime!.EventsOn("lsp:changed", cb),
    calls: async (p, l, c, n, s) => {
      const a = await app.Calls(p, l, c, n, s);
      return { ...a, edges: a.edges ?? [] };
    },
    types: async (p, l, c, n, s) => {
      const a = await app.Types(p, l, c, n, s);
      return { ...a, edges: a.edges ?? [] };
    },
    modules: async (lang, p, side) => {
      const a = await app.Modules(lang, p, side);
      return { ...a, edges: (a.edges ?? []).map((e: any) => ({ ...e, sites: e.sites ?? [] })), files: a.files ?? [] };
    },
    onModules: (cb) => w.runtime!.EventsOn("lsp:modules", cb),
    hover: (p, l, c) => app.Hover(p, l, c),
    highlights: (p, l, c) => app.Highlights(p, l, c),
    problems: (p) => app.Problems(p),
    folderProblems: (lang) => app.FolderProblems(lang),
    checkNow: (lang) => app.CheckNow(lang),
    onProblems: (cb) => w.runtime!.EventsOn("lsp:problems", cb),
    useCounts: async (p, at) => {
      const a = await app.UseCounts(p, at);
      return { ...a, counts: a.counts ?? [] };
    },
    inlayTypes: async (p, from, to) => {
      const a = await app.InlayTypes(p, from, to);
      return { ...a, hints: a.hints ?? [] };
    },
    semantic: async (p) => {
      const a = await app.Semantic(p);
      return { ...a, marks: a.marks ?? [] };
    },
    lastAuthors: async (p, h, decls) => {
      const a = await app.LastAuthors(p, h, decls);
      return { ...a, items: a.items ?? [] };
    },
    onGitChanged: (cb) => w.runtime!.EventsOn("git:changed", () => cb()),
    inlays: () => app.Inlays(),
    setInlays: (v) => app.SetInlays(v),
    view: () => app.View(),
    setView: (v) => app.SetView(v),
    screen: () => app.Screen(),
    setCodeSize: (px) => app.SetCodeSize(px),
    setReopen: (on) => app.SetReopen(on),
    settingsInfo: () => app.SettingsInfo(),
    copySettingsPath: () => app.CopySettingsPath(),
    onMenu: (cb) => w.runtime!.EventsOn("menu", cb),
    search: (o) => app.Search(o),
    cancelSearch: () => app.CancelSearch(),
    onSearchResults: (cb) => w.runtime!.EventsOn("search:results", (d: any) => cb({ ...d, matches: d.matches ?? [] })),
    onSearchDone: (cb) => w.runtime!.EventsOn("search:done", cb),
    chatState: () => app.ChatState(),
    chatAsk: (q) => app.ChatAsk(q),
    chatAttach: (q) => app.ChatAttach(q),
    chatStop: () => app.ChatStop(),
    chatNew: () => app.ChatNew(),
    chatResume: () => app.ChatResume(),
    onChat: (cb) => w.runtime!.EventsOn("chat", cb),
    checkPlaces: async (p) => (await app.CheckPlaces(p)) ?? [],
    chatPanel: () => app.ChatPanel(),
    setChatPanel: (p) => app.SetChatPanel(p),
  };
}

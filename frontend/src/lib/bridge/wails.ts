// The only screen module that knows about Wails. It talks to the binding type
// (App in main/app.go) through the globals the Wails runtime injects.
import type { Backend } from "./types";

type Bound = Record<string, (...args: unknown[]) => Promise<any>>;

interface WailsWindow {
  go?: { main?: { App?: Bound } };
  runtime?: { EventsOn(name: string, cb: (data: any) => void): () => void };
}

export function wailsAvailable(): boolean {
  return !!(window as unknown as WailsWindow).go?.main?.App;
}

export function wailsBackend(): Backend {
  const w = window as unknown as WailsWindow;
  const app = w.go!.main!.App!;
  return {
    kind: "wails",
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
    setTitle: (t) => app.SetTitle(t),
    onFileChanged: (cb) => w.runtime!.EventsOn("file:changed", (d: { path: string }) => cb(d.path)),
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
  };
}

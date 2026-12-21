// What the screen can ask of the app. Mirrors internal/core in Go.

export interface AppInfo {
  name: string;
  initialRepo: string;
  settingsError: string;
}

export interface RepoInfo {
  name: string;
  path: string;
}

export interface TypographyProfile {
  fontFamily: string;
  fontPath: string;
  fontSize: number; // CSS px
  lineHeight: number; // CSS px
  smoothing: string;
  ligatures: boolean;
  hangulFallback: string;
}

export interface FontChoice {
  family: string;
  url: string;
  source: "settings" | "pycharm" | "system";
  fallback: boolean;
  wanted: string;
  file: string;
}

export interface TypographyInfo {
  profile: TypographyProfile;
  font: FontChoice;
}

export type FileKind = "text" | "binary" | "tooLarge" | "missing" | "notFile";

export interface FileData {
  path: string;
  kind: FileKind;
  size: number;
  content: string;
  invalidUtf8: boolean;
  invalidBytes: number;
  lineEnding: "" | "lf" | "crlf" | "mixed";
  hash: string;
  modTime: number;
}

export interface Listing {
  files: string[];
  source: "git" | "walk";
  candidates?: number;
  dropped?: number;
  confirmMs?: number;
  truncated: boolean;
}

// Language servers (internal/lsp, internal/trust). Lines are 1-based, columns
// count UTF-16 code units from 0, like CodeMirror.

export type LangState =
  | "untrusted" | "missing" | "starting" | "indexing" | "ready" | "unknown" | "restarting" | "failed" | "stopped";

/** Disk changes of one language, already given to its server. */
export interface LangChanged {
  lang: string;
  paths: string[];
}

export interface LangStatus {
  lang: "rust" | "python" | "";
  server: string;
  command?: string;
  state: LangState;
  readiness?: string;
  message?: string;
  fix?: string;
  install?: string;
  restarts: number;
  gen: number;
}

export interface Position {
  line: number;
  col: number;
}

export interface Location {
  path?: string;
  outside?: string;
  start: Position;
  end: Position;
  preview?: string;
}

export type AnswerState = "final" | "counting" | "provisional" | "unavailable";

export interface Answer {
  state: AnswerState;
  reason?: string;
  server: LangStatus;
  items: Location[];
  outside: number;
}

export interface SymbolItem {
  name: string;
  detail?: string;
  kind: string;
  container?: string;
  location: Location;
  children?: SymbolItem[];
}

export interface SymbolAnswer {
  state: AnswerState;
  reason?: string;
  server: LangStatus;
  symbols: SymbolItem[];
}

export interface TrustInfo {
  path: string;
  trusted: boolean;
  policy: string;
  consequences: string[];
}

export interface Backend {
  readonly kind: string;
  /**
   * The screen draws its own title band at the top (the real window: the
   * system draws only the window buttons over the web view). Off in tests
   * unless the page asks for it (?titlebar=1 with the harness).
   */
  readonly titleBar: boolean;
  /** Zoom the window or put it back (a double click on the title band). */
  toggleMaximise(): void;
  /** Whether the window is in full screen (the window buttons are gone then). */
  isFullscreen(): Promise<boolean>;
  info(): Promise<AppInfo>;
  typography(): Promise<TypographyInfo>;
  openRepo(path: string): Promise<RepoInfo>;
  /** Folder dialog. "" when cancelled or not available. */
  pickRepo(): Promise<string>;
  currentRepo(): Promise<RepoInfo | null>;
  recentRepos(): Promise<string[]>;
  listFiles(): Promise<Listing>;
  readFile(path: string): Promise<FileData>;
  watchFile(path: string, hash: string): Promise<void>;
  setTitle(title: string): Promise<void>;
  /** Subscribe to "the open file changed on disk". Returns an unsubscribe function. */
  onFileChanged(cb: (path: string) => void): () => void;

  trust(): Promise<TrustInfo>;
  setTrust(on: boolean): Promise<TrustInfo>;
  languages(): Promise<LangStatus[]>;
  definition(path: string, line: number, col: number): Promise<Answer>;
  references(path: string, line: number, col: number): Promise<Answer>;
  implementation(path: string, line: number, col: number): Promise<Answer>;
  outline(path: string): Promise<SymbolAnswer>;
  symbols(query: string): Promise<SymbolAnswer>;
  /** Subscribe to language-server state changes. */
  onLangStatus(cb: (st: LangStatus) => void): () => void;
  onLangChanged(cb: (ch: LangChanged) => void): () => void;
}

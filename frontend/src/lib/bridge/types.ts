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
  /** Where the file was found; user and machine are the font folders. */
  source: "settings" | "pycharm" | "user" | "machine" | "system";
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
  /** text search: the line's UTF-16 column where preview starts ("…" before it when > 0) */
  previewCol?: number;
  /** text search: FNV-1a 32 of the whole line's UTF-8 bytes (no trailing CR) */
  lineHash?: number;
}

export type AnswerState = "final" | "counting" | "provisional" | "unavailable" | "collecting";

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

/** The number of uses of the declaration at line:col; shown only when final. */
export interface UseCount {
  line: number;
  col: number;
  state: AnswerState;
  count: number;
}

export interface CountAnswer {
  server: LangStatus;
  counts: UseCount[];
  /** how many went to the server (the rest came from the core's memory) */
  asked: number;
}

/** An inferred type: the variable ends at line:col. */
export interface Hint {
  line: number;
  col: number;
  label: string;
}

export interface HintAnswer {
  state: AnswerState;
  reason?: string;
  server: LangStatus;
  hints: Hint[];
}

/** A semantic mark (internal/lsp/semantic.go decides which and how). */
export interface Mark {
  line: number;
  col: number;
  len: number;
  look: "mutable" | "self" | string;
}

export interface MarkAnswer {
  state: AnswerState;
  reason?: string;
  server: LangStatus;
  marks: Mark[];
}

/** A declaration: its name is at line:col, it ends on line end. */
export interface Decl extends Position {
  end: number;
}

/** Who last changed the declaration at line:col. Texts are cleaned by the core. */
export interface LastAuthor extends Position {
  /** some of its lines are not committed; nothing else is set then */
  uncommitted?: boolean;
  name?: string;
  commit?: string;
  date?: string;
  subject?: string;
}

/** Last authors from git history (internal/author). A declaration that is not in items is not known. */
export interface AuthorAnswer {
  state: "final" | "untrusted" | "none" | "stale" | "canceled" | "failed";
  /** why history could not be read (state "failed") */
  reason?: string;
  /** the content (FileData.hash) the items are for */
  hash: string;
  items: LastAuthor[];
}

/** Which hints are drawn at line ends (app settings). */
export interface Inlays {
  useCounts: boolean;
  inferredTypes: boolean;
  /** who last changed a declaration (reads git history) */
  lastAuthor: boolean;
}

/** Which reading aids are on (app settings). */
export interface ViewSettings {
  /** wrap long lines of prose files at the window width */
  wrap: boolean;
  minimap: boolean;
  /** doc comments drawn as prose */
  docTypeset: boolean;
}

export interface SearchOptions {
  query: string;
  caseSensitive: boolean;
  word: boolean;
  regexp: boolean;
  max?: number;
}

export interface SearchSummary {
  files: number;
  searched: number;
  skipped: number;
  matches: number;
  more: boolean;
  firstMs: number;
  totalMs: number;
  canceled: boolean;
}

export interface SearchResults {
  id: number;
  matches: Location[];
}

export interface SearchDone {
  id: number;
  summary: SearchSummary;
  error?: string;
}

// Relation pictures (internal/lsp/hierarchy.go). "in" is the left side
// (callers, types above), "out" the right side (callees, types below).
export type RelSide = "in" | "out";

export interface RelNode {
  name: string;
  kind: string;
  detail?: string;
  /** the type, impl or class around it, else the file; empty outside the folder */
  container?: string;
  /** the symbol's name; path inside the folder, outside otherwise (never opened) */
  location: Location;
  /** which of the symbols of this name in this container (a name defined twice, overloads); absent = 0 */
  nth?: number;
}

export interface RelEdge {
  node: RelNode;
  /** call sites, in the caller's file */
  sites?: Location[];
}

export interface RelAnswer {
  state: AnswerState;
  reason?: string;
  server: LangStatus;
  root?: RelNode;
  /** the symbol asked for by name is not in its file any more */
  gone?: boolean;
  edges: RelEdge[];
  outside: number;
  /** the server does not tell this side: not "none" */
  unsupported?: string;
  via?: string;
  asked: number;
  /** callers only: the number of uses (the count at the end of the line) */
  uses?: number;
  /** callers only: the uses that are no caller's call site (outside any function) */
  elsewhere?: Location[];
  /** modules, while the index is made (state "collecting"): files seen of all */
  seen?: number;
  total?: number;
}

// Module pictures (internal/lsp/modules.go).
export interface ModNode {
  /** a file inside the folder */
  path?: string;
  /** a module outside (named only, never opened) */
  outside?: string;
  /** an outside module's name as written */
  name?: string;
}

export interface ModEdge {
  /** the importing file */
  from: string;
  to: ModNode;
  /** places in the importing file that name the module (one per line) */
  sites: Location[];
}

export interface ModAnswer {
  state: AnswerState;
  reason?: string;
  server: LangStatus;
  lang: "rust" | "python" | "";
  path: string;
  dir: boolean;
  /** the files the question covered (the file, or those directly in the folder) */
  files: string[];
  gone?: boolean;
  edges: ModEdge[];
  outside: number;
  /** how many of the language's files the index has seen */
  seen: number;
  total: number;
  failed?: number;
  asked: number;
}

export interface ModProgress {
  lang: "rust" | "python" | "";
  seen: number;
  total: number;
  done: boolean;
  dropped?: boolean;
}

export interface TrustInfo {
  path: string;
  trusted: boolean;
  policy: string;
  consequences: string[];
}

// The conversation (internal/chat).
export interface LineRange {
  from: number;
  to: number;
}

/** What a question is about. It names places; the core reads the text itself. */
export interface Question {
  text: string;
  /** the file on screen, "" for none */
  path: string;
  /** its content on screen */
  hash: string;
  visible: LineRange | null;
  /** columns in UTF-16 units from 0 */
  selection: { from: number; fromCol: number; to: number; toCol: number } | null;
}

export interface Attached {
  path: string;
  /** on the list of secret files: nothing goes along */
  secret: boolean;
  visible: LineRange | null;
  selected: LineRange | null;
  bytes: number;
  cut: boolean;
}

export interface ToolCall {
  name: string;
  target: string;
  state: "running" | "done" | "denied" | "failed";
  note: string;
}

export interface ChatProblem {
  code: string;
  message: string;
  todo: string;
  sent: boolean;
}

export interface ChatEvent {
  turn: number;
  kind: "starting" | "asked" | "add" | "text" | "tool" | "retry" | "end";
  item: number;
  text?: string;
  tool?: ToolCall;
  attempt?: number;
  max?: number;
  stopped?: boolean;
  problem?: ChatProblem;
}

export interface ChatState {
  turn: number;
  going: boolean;
  resumed: boolean;
  /** when the folder's last conversation was, if it is still to be chosen */
  earlier: string | null;
}

/** A place an answer names. */
export interface Place {
  path: string;
  from: number;
  to: number;
}

export interface CheckedPlace extends Place {
  ok: boolean;
  /** the path to open it by */
  rel: string;
  reason: "" | "file" | "lines";
}

export interface ChatPanelState {
  open: boolean;
  width: number;
  noticed: boolean;
}

// ---- the change inbox (docs/briefs/3a-change-inbox.md) ----

export interface CommitRow {
  hash: string;
  parents: string[];
  /** seconds since 1970 */
  at: number;
  author: string;
  subject: string;
}

/** A file that differs from the base, or that holds a read mark made under it. */
export interface ChangedFile {
  path: string;
  /** the path at the base, for "renamed"; else "" */
  oldPath: string;
  kind: "added" | "removed" | "changed" | "renamed" | "mode" | "type" | "lineEndings" | "same" | "unknown";
  /** why it is "unknown", in the app's words; else "" */
  reason: string;
  fold: "" | "lock" | "lineEndings" | "renamed";
}

export interface ChangeSet {
  /** names this answer in changeText and setRead; a later scan makes it old */
  id: number;
  state: "ok" | "untrusted" | "none" | "noBase" | "failed";
  /** for noBase and failed, in the app's words */
  reason: string;
  /** work: base against the folder. commits: what commits changed (commitChanges). */
  scope: "work" | "commits";
  /**
   * Full commit hashes; "" when there is no commit. For commits, base is the
   * first parent of the oldest and head the newest.
   */
  base: string;
  head: string;
  /** commits after the base; -1: the base is not among the last 100 */
  ahead: number;
  files: ChangedFile[];
  /** changed files left out of `files` */
  skipped: number;
  /** what else the reader must know (submodules, sparse files, a subfolder, ...) */
  notes: string[];
  /** a problem with the stored marks, or "" */
  marksProblem: string;
}

/** Both sides of one file. A side that does not exist is null. */
export interface ChangeSides {
  state: "ok" | "old" | "untrusted" | "missingOld" | "failed";
  reason: string;
  old: FileData | null;
  new: FileData | null;
  /** a link shows only where it points */
  oldLink: string;
  newLink: string;
  /** names the new side; setRead refuses when the disk has moved on */
  token: string;
}

export interface ReadMark {
  hashes: string[];
  /** the base it was made under */
  base: string;
}

/** Marks of one file by declaration key; "" is the file itself. */
export type FileMarks = Record<string, ReadMark>;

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
  /** The window follows the pointer until the button is let go. */
  dragWindow(): void;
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
  /** Scan. "" is the stored base, or HEAD; else one recentCommits gave, or the stored one. */
  changes(base: string): Promise<ChangeSet>;
  /** 100 commits, or 1,000 with `more`. */
  recentCommits(more: boolean): Promise<CommitRow[]>;
  /**
   * What these commits changed together, newest first as recentCommits gave
   * them. It fails when they are not of one line of history. The answer takes the place of the
   * last scan. Its marks are apart from those of the work tree.
   */
  commitChanges(commits: string[]): Promise<ChangeSet>;
  /** "old" when `set` is no longer the last scan. */
  changeText(set: number, path: string): Promise<ChangeSides>;
  /** The marks for the scope of `set`; those of commits have base "". */
  readMarks(set: number, paths: string[]): Promise<Record<string, FileMarks>>;
  /**
   * The whole text of the file as it was when declaration `key` was last marked
   * read, or null when it was not kept. For the work tree only. The caller must
   * check that the declaration in it is one the mark holds.
   */
  readText(set: number, path: string, key: string): Promise<string | null>;
  /** Bytes of the texts kept, for this work tree and for all. */
  keptTexts(): Promise<{ here: number; all: number }>;
  /** Delete the kept texts of this work tree, or all. The marks stay. */
  clearTexts(all: boolean): Promise<void>;
  /** Replace the hashes of these declarations; an empty list takes the mark away. `undo`: the last mark of them is taken back, and the text read before it counts again. */
  setRead(set: number, path: string, token: string, units: Record<string, string[]>, undo: boolean): Promise<"saved" | "stale">;
  /** Store the base; the same rule as changes(). */
  setBase(base: string): Promise<void>;
  /** While on, onChangesMoved reports that the work tree or HEAD moved. */
  watchChanges(on: boolean): Promise<void>;
  onChangesMoved(cb: () => void): () => void;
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

  /** One step of the call picture from the symbol at path:line:col. name: the node's name ("" from the code). */
  calls(path: string, line: number, col: number, name: string, side: RelSide): Promise<RelAnswer>;
  /** One step of the type picture. */
  types(path: string, line: number, col: number, name: string, side: RelSide): Promise<RelAnswer>;

  /** One step of the module picture from a file or a folder ("." the root) of a language. */
  modules(lang: "rust" | "python" | "", path: string, side: RelSide): Promise<ModAnswer>;
  /** Subscribe to how far a language's module index is. */
  onModules(cb: (p: ModProgress) => void): () => void;

  useCounts(path: string, at: Position[]): Promise<CountAnswer>;
  inlayTypes(path: string, from: number, to: number): Promise<HintAnswer>;
  semantic(path: string): Promise<MarkAnswer>;
  /** Who last changed each declaration; hash is the content on screen. */
  lastAuthors(path: string, hash: string, decls: Decl[]): Promise<AuthorAnswer>;
  /** Subscribe to "HEAD moved" (a commit, checkout or reset outside the app). */
  onGitChanged(cb: () => void): () => void;
  inlays(): Promise<Inlays>;
  setInlays(v: Inlays): Promise<Inlays>;
  view(): Promise<ViewSettings>;
  setView(v: ViewSettings): Promise<ViewSettings>;
  /** Start a text search; returns its id. Results come through onSearchResults/onSearchDone. */
  search(o: SearchOptions): Promise<number>;
  cancelSearch(): Promise<void>;
  onSearchResults(cb: (r: SearchResults) => void): () => void;
  onSearchDone(cb: (d: SearchDone) => void): () => void;

  chatState(): Promise<ChatState>;
  /** Send a question; the answer comes through onChat, possibly before this returns. */
  chatAsk(q: Question): Promise<{ turn: number; attached: Attached }>;
  /** What would go along with a question; nothing is sent. */
  chatAttach(q: Question): Promise<Attached>;
  chatStop(): Promise<void>;
  chatNew(): Promise<ChatState>;
  chatResume(): Promise<ChatState>;
  onChat(cb: (e: ChatEvent) => void): () => void;
  checkPlaces(places: Place[]): Promise<CheckedPlace[]>;
  chatPanel(): Promise<ChatPanelState>;
  setChatPanel(p: ChatPanelState): Promise<ChatPanelState>;
}

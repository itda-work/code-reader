// What the screen can ask of the app. Mirrors internal/core in Go.
import type { Lang } from "../nav";

export interface AppInfo {
  name: string;
  initialRepo: string;
  settingsError: string;
  /** the folder to open by itself with openRepo, "" for none: show the recent ones */
  reopen: string;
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
  /** a file without text that begins like a picture: ask readImage */
  image?: ImageKind;
  /** set by readOutside only; path is then absolute, and no question about the folder takes it */
  outside?: OutsideSource;
}

export type ImageKind = "png" | "jpeg" | "gif" | "webp";

/** A picture of the folder (not DOM's ImageData). What it is comes from its first bytes, not from its name. */
export interface RepoImage {
  path: string;
  hash: string;
  mime: string;
  size: number;
  width: number;
  height: number;
  /** base64; null unless reason is "" */
  data: string | null;
  reason: "" | "notImage" | "tooLarge" | "tooManyPixels" | "tooSlow" | "missing";
}

/** A library's source file outside the folder that readOutside gives. */
export interface OutsideSource {
  /** absolute: what readOutside takes, and the path of the FileData it gives */
  path: string;
  /** the library: "itoa 1.0.18" */
  label: string;
  /** the place in it: "src/lib.rs" */
  rel: string;
  lang: string;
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
  lang: Lang;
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
  /** names a place outside the folder; source says whether it can be opened */
  outside?: string;
  source?: OutsideSource;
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

/** What the server says about the name at a place. */
export interface HoverAnswer {
  state: AnswerState;
  reason?: string;
  server: LangStatus;
  /** markdown; a link "place:N" is places[N], and no other link is to be followed. "": nothing to say */
  text: string;
  /** of code blocks without a name */
  lang: string;
  truncated: boolean;
  places: Location[];
  start: Position;
  end: Position;
}

/** One place of the same name in the file; "text": the server does not say which. */
export interface Highlight {
  start: Position;
  end: Position;
  kind: "read" | "write" | "text";
}

export interface HighlightAnswer {
  state: AnswerState;
  reason?: string;
  server: LangStatus;
  /** the content the places are for */
  hash: string;
  items: Highlight[];
  truncated: boolean;
}

/** done: the tool ran to its end, with errors or without. running: the numbers, if checkedAt is not 0, are of the run before. */
export type CheckState = "off" | "untrusted" | "missing" | "waiting" | "running" | "done" | "failed";

/** Whether no problem in a file means anything: the tool looked at all of it, at a part (fileReason), or not at all. */
export type Coverage = "checked" | "partial" | "none";

export interface Problem {
  path: string;
  start: Position;
  end: Position;
  severity: "error" | "warning";
  code?: string;
  /** plain text */
  message: string;
  unused?: boolean;
  /** a module that is not installed here: not a fault of the code */
  missingModule?: boolean;
}

/** Errors of a file or of all files of a language. Never say "no errors" from an empty list alone. */
export interface ProblemAnswer {
  state: CheckState;
  reason?: string;
  tool: string;
  /** cargo only: it ran over everything and passed */
  whole: boolean;
  /** ms since 1970, 0: never */
  checkedAt: number;
  tookMs: number;
  /** files changed after the check began */
  stale: boolean;
  /** checked only when the user asks (checkNow) */
  manual: boolean;
  file: Coverage;
  fileReason?: string;
  /** the content of the file the places are for */
  hash: string;
  errors: number;
  warnings: number;
  items: Problem[];
  truncated: boolean;
}

/** The number of uses of the declaration at line:col. provisional: there can be more, and reason says why when that is known. */
export interface UseCount {
  line: number;
  col: number;
  state: AnswerState;
  count: number;
  reason?: string;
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
  /** the box with type and docs under the pointer */
  hover: boolean;
  /** the other places of the name at the cursor */
  sameName: boolean;
  /** when errors are looked for; manual: only with checkNow */
  problems: "auto" | "manual" | "off";
}

/** Settings of the screen itself. */
export interface ScreenSettings {
  /** CSS px, 10 to 32; 0: typography.fontSize */
  codeSize: number;
  /** open the last folder at the start */
  reopen: boolean;
}

export interface ServerInfo {
  /** a Lang, or a name the app does not know */
  language: string;
  /** "": the one the app finds */
  command: string;
  /** null: the app's own */
  args: string[] | null;
}

/** What only the settings file itself can change. */
export interface SettingsInfo {
  path: string;
  /** why the file is not used, "" if fine */
  problem: string;
  servers: ServerInfo[];
  /** "": the one the app finds */
  chatCommand: string;
  /** "": Claude Code's own default */
  chatModel: string;
  chatLanguage: string;
}

/** Where a file was being read. */
export interface PlaceFile {
  path: string;
  /** the top line on screen, from 1 */
  line: number;
  /** line from 1, column from 0 (UTF-16) */
  anchor: [number, number];
  head: [number, number];
  /** pairs of offsets, good only for the content of hash */
  folds: [number, number][];
  hash: string;
}

export interface PlaceTab {
  path: string;
  /** false: the one tab the next file takes over */
  keep: boolean;
}

/** Where the user was reading in a folder. Files outside it are not kept. */
export interface Places {
  version: number;
  tabs: PlaceTab[];
  /** the file in front, "" for none */
  active: string;
  /** the file in the side pane, "" when closed */
  side: string;
  /** the last seen first */
  files: PlaceFile[];
}

/** Items of the 보기 menu. A key the page handles (preventDefault) does not reach the menu. */
export type MenuCommand =
  | "settings" | "goto" | "recent" | "closeTab" | "nextTab" | "prevTab" | "bigger" | "smaller" | "resetSize" | "side"
  | "hover" | "problems" | "nextProblem" | "prevProblem" | "nextPlace" | "prevPlace";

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
  lang: Lang;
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
  lang: Lang;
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
  /** what a show that is done asks to have on screen */
  place?: { path: string; from: number; to: number; hash: string };
  /** of a lookup that is done: why the language server gave no answer; not there when it gave one */
  unanswered?: "notRunning" | "notTrusted" | "noServer" | "failed";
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
  /** of the file as it is now, when ok */
  hash: string;
}

export interface ChatPanelState {
  open: boolean;
  width: number;
  noticed: boolean;
  /** seen what goes out when one asks why a change was made (docs/briefs/3d-asked-reasons.md) */
  reasonsNoticed: boolean;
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

// ---- what was written along with a change (docs/briefs/3c-written-reasons.md) ----

/** One run of changed lines with no unchanged line in it. Lines of the file, both ends included; 0 where that side has none. */
export interface Hunk {
  oldFrom: number;
  oldTo: number;
  newFrom: number;
  newTo: number;
}

/** Who wrote the added lines of one hunk; but for commits, numbers of lines. */
export interface HunkReasons {
  /** places in ChangeReasons.commits */
  commits: number[];
  uncommitted: number;
  /** written by commits that are not after the base */
  before: number;
  unknown: number;
  /** only of a hunk that takes lines away and adds none */
  removedBy: "" | "unknown";
}

export interface CommitReason {
  hash: string;
  title: string;
  body: string[];
  /** lines of the body left out */
  more: number;
  /** the body was too large and not read */
  titleOnly: boolean;
}

export interface TestReason {
  name: string;
  path: string;
  line: number;
}

export interface ChangeReasons {
  state: "ok" | "old" | "failed";
  /** for failed, in the app's words */
  reason: string;
  /** in the order they were sent */
  hunks: HunkReasons[];
  commits: CommitReason[];
  /** tests added in the same list that speak of the row */
  tests: TestReason[];
  moreTests: number;
}

// ---- why a change was made, picked by the AI from what was written (docs/briefs/3d-asked-reasons.md) ----

/** Changed lines shown as one. */
export interface ReasonGroup {
  /** places in the hunks of its row */
  hunks: number[];
  /** runs of lines of the new side with new comments, both ends included */
  comments: LineRange[];
}

/** One row of the inbox; name and hunks as changeReasons takes them. */
export interface ReasonRow {
  name: string;
  hunks: Hunk[];
  groups: ReasonGroup[];
}

export interface AskedReason {
  /** unasked: nothing to pick from, or not asked yet; closed: a file that is not sent */
  state: "picked" | "none" | "unasked" | "closed" | "failed";
  from: "" | "commit" | "comment" | "test";
  /** the hash of the commit, the first line of the comment, the name of the test */
  at: string;
  /** what was picked, from the text the app has */
  quote: string;
  /** the only text here that the AI wrote */
  gloss: string;
  /** so many lines from its start were sent; 0: all */
  cut: number;
  /** how many of each the AI was shown, or would be: an unasked one with none has nothing to pick from */
  shown: { commits: number; comments: number; tests: number };
  /** that wrote the answer; for picked and none */
  model: string;
}

export interface AskedReasons {
  state: "ok" | "old" | "failed";
  /** for failed, and for groups that failed, in the app's words */
  reason: string;
  /** no other file is to be asked about either */
  stop: boolean;
  /** how many groups were asked about this time; what is known is not */
  asked: number;
  /** in the order of the rows that were sent and their groups */
  rows: AskedReason[][];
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
  /** The file in the side pane, watched beside that of watchFile (the event is the same); "" stops. */
  watchSide(path: string, hash: string): Promise<void>;
  /** A library's source file, by the source.path of a Location. Fails for any other. */
  readOutside(path: string): Promise<FileData>;
  readImage(path: string): Promise<RepoImage>;
  /** Where the user was reading in the open folder, without files that are gone. */
  places(): Promise<Places>;
  /**
   * Keep it; dropped when root is not the open folder any more. Send one once a
   * folder is open and drawn, also without tabs: until then the app takes the
   * opening for unfinished and does not open that folder by itself next time.
   */
  setPlaces(root: string, p: Places): Promise<void>;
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
  /**
   * What was written along with these changes of a row. path must be of the last
   * scan; name is the declaration's, or "" for a file or what is outside of any.
   * Fails for a path or lines it does not know; "old" when set or token is.
   */
  changeReasons(set: number, path: string, token: string, name: string, hunks: Hunk[]): Promise<ChangeReasons>;
  /** Have the AI pick why, for rows of one file. Uses the subscription; refused until reasonsNoticed is stored. */
  askReasons(set: number, path: string, token: string, rows: ReasonRow[]): Promise<AskedReasons>;
  /** The answers that are known. Starts nothing. */
  knownReasons(set: number, path: string, token: string, rows: ReasonRow[]): Promise<AskedReasons>;
  stopReasons(): Promise<void>;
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
  modules(lang: Lang, path: string, side: RelSide): Promise<ModAnswer>;
  /** Subscribe to how far a language's module index is. */
  onModules(cb: (p: ModProgress) => void): () => void;

  hover(path: string, line: number, col: number): Promise<HoverAnswer>;
  highlights(path: string, line: number, col: number): Promise<HighlightAnswer>;
  /** Errors known in the file. Asking also has them looked for when that is due; onProblems tells when to ask again. */
  problems(path: string): Promise<ProblemAnswer>;
  folderProblems(lang: Lang): Promise<ProblemAnswer>;
  checkNow(lang: Lang): Promise<void>;
  onProblems(cb: (m: { lang: Lang }) => void): () => void;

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
  screen(): Promise<ScreenSettings>;
  /** 0 (the default) or 10 to 32; fails for others. */
  setCodeSize(px: number): Promise<ScreenSettings>;
  setReopen(on: boolean): Promise<ScreenSettings>;
  settingsInfo(): Promise<SettingsInfo>;
  /** Put the path of the settings file on the clipboard. */
  copySettingsPath(): Promise<void>;
  onMenu(cb: (c: MenuCommand) => void): () => void;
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

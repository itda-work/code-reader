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

export interface Backend {
  readonly kind: string;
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
}

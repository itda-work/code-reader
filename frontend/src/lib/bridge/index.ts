import type { Backend } from "./types";
import { wailsAvailable, wailsBackend } from "./wails";
import { httpBackend } from "./http";
import { fakeBackend } from "./fake";

export type * from "./types";

/** Pick the transport: Wails in the app, the HTTP harness for tests, else an empty fake. */
export function pickBackend(): Backend {
  if (wailsAvailable()) return wailsBackend();
  if (new URLSearchParams(location.search).has("harness")) return httpBackend();
  return fakeBackend({}, false);
}

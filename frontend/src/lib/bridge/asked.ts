import type { AskedReasons } from "./types";

/** The answers as the core sends them: Go has null for an empty list. */
export const askedOf = (r: any): AskedReasons => ({ ...r, rows: (r.rows ?? []).map((g: any) => g ?? []) });

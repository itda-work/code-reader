import { describe, expect, it } from "vitest";
import { leaves } from "./stay";

describe("leaves", () => {
  const app = "wails://wails/";
  it("lets the app's own address be loaded again", () => {
    for (const d of [app, "wails://wails/?x=1", "/#y", ""]) expect(leaves(d, app), d).toBe(false);
    expect(leaves("wails://wails.localhost:34115/", "wails://wails.localhost:34115/")).toBe(false);
  });
  it("sees every other address", () => {
    for (const d of ["http://example.invalid/", "https://wails/", "//example.invalid/", "wails://other/", "wails://wails:1/", "file:///tmp/x", "data:text/html,x", "about:blank", "http://[bad"])
      expect(leaves(d, app), d).toBe(true);
  });
});

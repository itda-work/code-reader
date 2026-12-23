import { describe, expect, it } from "vitest";
import { fontStack, profileVars } from "./profile";
import { defaultTypography } from "./bridge/fake";

const p = defaultTypography.profile;
const served = { ...defaultTypography.font, family: "Droid Sans Mono Slashed", url: "/__font/code", source: "pycharm" as const, fallback: false, file: "DroidSansMonoSlashed.ttf" };

describe("profile to CSS", () => {
  it("uses the step 0 a closest variant", () => {
    const v = profileVars(p, served, true);
    expect(v).toEqual({
      "--code-font-family": '"CR Code", "Apple SD Gothic Neo", monospace',
      "--code-font-size": "16px",
      "--code-line-height": "23px", // px, never the multiplier 1.2
      "--code-smoothing": "auto",
      "--code-ligatures": "none",
      "--code-scale": "1",
    });
  });
  it("letters whose size is not the code's own grow with it", () => {
    expect(profileVars({ ...p, base: 16, fontSize: 24 }, served, true)["--code-scale"]).toBe("1.5");
    // a size the user set in the file is the base: nothing is scaled then
    expect(profileVars({ ...p, fontSize: 14 }, served, true)["--code-scale"]).toBe("1");
  });
  it("falls back to the system family when no file is served", () => {
    expect(fontStack(p, defaultTypography.font, false)).toBe('Menlo, "Apple SD Gothic Neo", monospace');
  });
  it("falls back to Menlo when the served file fails to load", () => {
    expect(fontStack(p, served, false)).toBe('Menlo, "Apple SD Gothic Neo", monospace');
  });
  it("follows profile changes", () => {
    const v = profileVars({ ...p, fontSize: 14, lineHeight: 20, smoothing: "antialiased", ligatures: true, hangulFallback: "" }, served, true);
    expect(v["--code-font-family"]).toBe('"CR Code", monospace');
    expect(v["--code-line-height"]).toBe("20px");
    expect(v["--code-smoothing"]).toBe("antialiased");
    expect(v["--code-ligatures"]).toBe("normal");
  });
});

import { describe, expect, it } from "vitest";
import { sha256 } from "./sha256";

describe("sha256", () => {
  it("gives the published answers", () => {
    expect(sha256("")).toBe("e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855");
    expect(sha256("abc")).toBe("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
    expect(sha256("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq"))
      .toBe("248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1");
    expect(sha256("a".repeat(1_000_000))).toBe("cdc76e5c9914fb9281a1c7e284d73e67f1809a48a497200e046d39ccc7112cd0");
  });

  it("agrees with the platform at every length around a block, and outside ASCII", async () => {
    const texts = Array.from({ length: 130 }, (_, n) => "x".repeat(n)).concat("커피 한 잔", "\u{1f600}\u0000\u00a0");
    for (const t of texts) {
      const want = new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(t)));
      expect(sha256(t)).toBe(Array.from(want, (b) => b.toString(16).padStart(2, "0")).join(""));
    }
  });
});

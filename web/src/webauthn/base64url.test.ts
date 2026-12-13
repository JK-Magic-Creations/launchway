import { describe, expect, it } from "vitest";
import { fromBase64url, toBase64url } from "./base64url.ts";

describe("toBase64url", () => {
  it("writes the URL-safe alphabet with no padding", () => {
    expect(toBase64url(new Uint8Array([0xde, 0xad, 0xbe, 0xef]))).toBe("3q2-7w");
    expect(toBase64url(new Uint8Array([0xfb, 0xff]))).toBe("-_8");
    expect(toBase64url(new Uint8Array([]))).toBe("");
    expect(toBase64url(new Uint8Array([1, 2, 3]).buffer)).toBe("AQID");
  });
});

describe("fromBase64url", () => {
  it("reads what toBase64url writes", () => {
    expect([...fromBase64url("3q2-7w")]).toEqual([0xde, 0xad, 0xbe, 0xef]);
    expect([...fromBase64url("-_8")]).toEqual([0xfb, 0xff]);
    expect([...fromBase64url("")]).toEqual([]);
  });

  it.each([
    ["padding", "3q2-7w=="],
    ["the standard alphabet", "3q2+7w"],
    ["a slash", "3q2/7w"],
    ["a space", "3q2 7w"],
    ["a length no bytes can have", "3q2-7"],
    ["bits left over that are not zero", "3q2-7x"],
  ])("refuses %s", (_, text) => {
    expect(() => fromBase64url(text)).toThrow("not strict base64url");
  });
});

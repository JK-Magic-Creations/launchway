import { describe, expect, it } from "vitest";
import { hasHidden } from "./code.ts";

describe("the characters a name or a file can hide behind", () => {
  it.each([
    ["the Arabic letter mark", "\u061C"],
    ["a zero-width space", "\u200B"],
    ["a left-to-right mark", "\u200E"],
    ["a right-to-left mark", "\u200F"],
    ["a right-to-left override", "\u202E"],
    ["the embedding controls", "\u202A"],
    ["the word joiner", "\u2060"],
    ["the invisible times, separator and plus", "\u2062\u2063\u2064"],
    ["the last of the invisible operators", "\u2064"],
    ["an isolate", "\u2066"],
    ["the byte order mark", "\uFEFF"],
    ["the first tag character", "\u{E0000}"],
    ["a tag letter", "\u{E0041}"],
    ["the last tag character", "\u{E007F}"],
  ])("finds %s", (_name, mark) => {
    expect(hasHidden(`a${mark}b`)).toBe(true);
    expect(hasHidden("fine", `x${mark}`)).toBe(true);
  });

  it.each(["plain", "naïve café", "日本語", "emoji \u{1F600}", "a\tb", "\u2065", "\u{DFFF}", "\u{E0080}", "\u2059"])(
    "does not find anything in %j",
    (text) => {
      expect(hasHidden(text)).toBe(false);
    },
  );

  it("finds nothing in nothing", () => {
    expect(hasHidden()).toBe(false);
    expect(hasHidden(undefined, "")).toBe(false);
  });
});

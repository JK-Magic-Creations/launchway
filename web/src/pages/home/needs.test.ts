import { describe, expect, it } from "vitest";
import { homeSentence } from "./needs";
import { count, needLook } from "../../format";

describe("the sentence under the title of Home", () => {
  it("says both counts, each in the right number", () => {
    expect(homeSentence(2, 3)).toBe("2 things need you · 3 Clearances wait on you");
    expect(homeSentence(1, 1)).toBe("1 thing needs you · 1 Clearance waits on you");
  });
  it("leaves a zero part out, and never speaks of changes on their way (that widget is gone)", () => {
    expect(homeSentence(2, 0)).toBe("2 things need you");
    expect(homeSentence(0, 3)).toBe("3 Clearances wait on you");
    expect(homeSentence(0, 0)).toBe("Nothing needs you.");
    expect(homeSentence(4, 4)).not.toMatch(/on their way|on its way/);
  });
});

describe("plural helpers", () => {
  it("agree the verb and the noun with the number", () => {
    expect(needLook(1)).toBe("1 needs a look");
    expect(needLook(2)).toBe("2 need a look");
    expect(count(1, "runner")).toBe("1 runner");
    expect(count(3, "runner")).toBe("3 runners");
  });
});

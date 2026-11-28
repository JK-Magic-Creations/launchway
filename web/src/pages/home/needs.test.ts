import { describe, expect, it } from "vitest";
import { homeSentence, onTheirWay } from "./needs";
import { count, needLook } from "../../format";
import { needTitle } from "../../dash/widgets/needs";

describe("the sentence under the title of Home", () => {
  it("says both counts, each in the right number", () => {
    expect(homeSentence(2, 3)).toBe("2 things need you · 3 changes on their way");
    expect(homeSentence(1, 1)).toBe("1 thing needs you · 1 change on its way");
  });
  it("leaves a zero part out", () => {
    expect(homeSentence(2, 0)).toBe("2 things need you");
    expect(homeSentence(0, 3)).toBe("3 changes on their way");
    expect(homeSentence(0, 0)).toBe("Nothing needs you, and nothing is on its way.");
  });
  it("counts the changes that have not finished", () => {
    expect(onTheirWay([{ status: "running" }, { status: "waiting" }, { status: "queued" }, { status: "succeeded" }, { status: "failed" }])).toBe(3);
    expect(onTheirWay(null)).toBe(0);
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

describe("the title of a Needs you entry", () => {
  it("drops the server's prefix on a Clearance, which the row's own line already names", () => {
    expect(needTitle({ kind: "decision", title: "Waiting for a decision: Release shop-web" })).toBe("Release shop-web");
    expect(needTitle({ kind: "failed", title: "Flight #1 failed" })).toBe("Flight #1 failed");
  });
});

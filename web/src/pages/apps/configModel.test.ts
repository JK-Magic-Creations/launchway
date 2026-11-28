import { describe, expect, it } from "vitest";
import type { ConfigChange, Delivered } from "../../appConfigApi";
import { changeWords, diffLines, driftState, LANGUAGES, liveFlag, parseSetting, showSetting, snippet } from "./configModel";

const del = (o: Partial<Delivered>): Delivered => ({ project: "p", service: "s", environment: "dev", spec: { runtime: "kubernetes" }, state: "done", channel: "runner", hash: "h", behind: false, drifted: false, ...o });

describe("configuration values", () => {
  it("reads what a person typed in the setting's type", () => {
    expect(parseSetting("number", " 4.5 ")).toBe(4.5);
    expect(parseSetting("bool", "Yes")).toBe(true);
    expect(parseSetting("bool", "off")).toBe(false);
    expect(parseSetting("json", '{"a":1}')).toEqual({ a: 1 });
    expect(parseSetting("duration", "30s")).toBe("30s");
    expect(() => parseSetting("number", "")).toThrow(/number/);
    expect(() => parseSetting("bool", "maybe")).toThrow(/true or false/);
    expect(() => parseSetting("json", "{")).toThrow(/JSON/);
  });
  it("shows a value as the text a file holds", () => {
    expect(showSetting(undefined)).toBe("");
    expect(showSetting("x")).toBe("x");
    expect(showSetting(true)).toBe("true");
    expect(showSetting({ a: [1] })).toBe('{"a":[1]}');
  });
  it("names a live setting as a flag", () => expect(liveFlag("db.pool")).toBe("config.db.pool"));
});

describe("the difference of a change", () => {
  it("marks the lines added and removed and keeps the rest", () => {
    const d = diffLines({ a: 1, b: 2 }, { a: 1, b: 3 });
    expect(d.filter((l) => l.kind === "del").map((l) => l.text)).toEqual(['  "b": 2']);
    expect(d.filter((l) => l.kind === "add").map((l) => l.text)).toEqual(['  "b": 3']);
    expect(d.filter((l) => l.kind === "same").length).toBe(3);
  });
  it("is all additions for a first value and all removals for a removed one", () => {
    expect(diffLines(undefined, "x")).toEqual([{ kind: "add", text: "x" }]);
    expect(diffLines("x", undefined)).toEqual([{ kind: "del", text: "x" }]);
    expect(diffLines("same", "same")).toEqual([{ kind: "same", text: "same" }]);
  });
  it("says in a line who did what and how it was held", () => {
    const c = { id: 1, actor: "ada", action: "set", name: "pool", status: "pending", retreat: false } as ConfigChange;
    expect(changeWords(c)).toBe("ada set pool (waiting for approval)");
    expect(changeWords({ ...c, status: "applied", retreat: true })).toBe("ada set pool as a retreat");
    expect(changeWords({ ...c, status: "applied", action: "unset" })).toBe("ada removed the value of pool");
  });
});

describe("the drift badge", () => {
  it("puts drift first, then a failed or late delivery", () => {
    expect(driftState(undefined)).toBe("none");
    expect(driftState(del({ drifted: true, behind: true }))).toBe("drifted");
    expect(driftState(del({ state: "failed", behind: true }))).toBe("failed");
    expect(driftState(del({ behind: true, state: "pending" }))).toBe("behind");
    expect(driftState(del({}))).toBe("ok");
    expect(driftState(del({ channel: "manual" }))).toBe("none");
  });
});

describe("the code that connects an SDK", () => {
  it("is given for the five languages and always names the host, the flag and the bearer header", () => {
    expect(LANGUAGES).toEqual(["Go", "Java", "Node", "Python", ".NET"]);
    for (const l of LANGUAGES) {
      const code = snippet(l, "https://lw.example.com", "", "checkout-v2");
      expect(code, l).toContain("https://lw.example.com");
      expect(code, l).toContain("checkout-v2");
      expect(code, l).toContain("Bearer");
      expect(code, l).toContain("LAUNCHWAY_KEY");
    }
  });
  it("never puts a key in the code: it comes from the environment", () => {
    expect(snippet("Node", "h", "", "f")).toContain("process.env.LAUNCHWAY_KEY");
    expect(snippet("Node", "h", "", "f")).not.toMatch(/lwc_/);
  });
});

import { describe, expect, it } from "vitest";
import { readSource } from "../test/readSource";
import type { Context } from "./contract";
import { toQuery } from "./context";
import { evidenceOf } from "./evidence";
import { ctxFor } from "./test";

const widgets = Object.keys(import.meta.glob("./widgets/*.{ts,tsx}", { eager: false })).map((p) => "src/dash/" + p.slice(2));

// Whose things a widget shows is the server's to say (Mine, My Projects, Everything I can see mean one thing each, in one Go
// function). A widget hands the context to the server and draws what comes back; nothing in a widget file may filter by the
// viewing or by the person's roles, or read what the browser alone holds.
const FORBIDDEN = /\b(inTeam|byScope|narrow|narrowNeeds|extraNeeds|tapsFor|useHomeAnswer|useNeeds|latestRuns|scopeWords|customization)\b|ctx\.local|\.roles\b|\bme\.roles|from "[./]*(dash\/)?legacy"|pages\/home\//;

describe("a widget reads only the context", () => {
  it("has files to check", () => expect(widgets.length).toBeGreaterThan(10));
  it.each(widgets)("%s filters nothing by the viewing or the person's roles", (path) => {
    expect(readSource(path)).not.toMatch(FORBIDDEN);
  });
  it("leaves no module of browser-side filters in src/dash", () => {
    const fs = (globalThis as unknown as { process: { getBuiltinModule(n: string): { existsSync(p: string): boolean } } }).process.getBuiltinModule("node:fs");
    expect(fs.existsSync("src/dash/legacy.ts")).toBe(false);
  });
  it("names the page's viewing in a widget's definition, never a scope of its own", () => {
    for (const path of widgets) expect(readSource(path), path).not.toMatch(/\bscope\b/);
  });
});

describe("toQuery", () => {
  const ctx = (over: Partial<Context> = {}) => ctxFor(over);
  it("writes the context as the one set of parameters every endpoint reads, with the machine keys unit and project", () => {
    const q = toQuery(ctx({ viewing: "team", project: "payments", repository: "pay-api", application: "pay", environment: "prod", pipeline: "ci", branch: "main", period: 90 }));
    expect(Object.fromEntries(q)).toEqual({ view: "team", unit: "payments", project: "pay-api", application: "pay", environment: "prod", pipeline: "ci", branch: "main", days: "90" });
  });
  it("leaves out what is not set, so Home asks only for the viewing and the period", () => {
    expect(toQuery(ctx()).toString()).toBe("view=all&days=30");
  });
  it("round-trips: what is written is what the server's parser reads back", () => {
    const c = ctx({ viewing: "mine", repository: "pay-api", period: 7 });
    const back = new URLSearchParams(toQuery(c).toString());
    expect([back.get("view"), back.get("project"), back.get("days"), back.get("unit")]).toEqual(["mine", "pay-api", "7", null]);
  });
});

describe("what a Flight already proves", () => {
  it("says what evidence the Flight holds", () => {
    expect(evidenceOf(undefined)).toEqual([]);
    expect(evidenceOf({ tests: { total: 5, passed: 4, failed: 1, errored: 0, skipped: 0, flaky: 0, duration_ms: 0 }, findings: { total: 2, critical: 0, high: 1, medium: 1, low: 0, unknown: 0 } } as never))
      .toEqual(["tests 4 passed, 1 failed", "1 critical or high finding"]);
  });
});

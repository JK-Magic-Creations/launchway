import { describe, expect, it } from "vitest";
import type { RunSummary } from "../../api";
import type { Pull } from "../../pullsApi";
import { flightStats, groupOf, median, pullCycleHours, span } from "./stats";

const run = (o: Partial<RunSummary>): RunSummary => ({ id: "r", project: "p", number: 1, pipeline: "", status: "succeeded", cancel_requested: false, event: "push", ref: "", branch: "main", tag: "", sha: "", actor: "", message: "", author: "", created_at: 0, started_at: 1000, finished_at: 61000, steps: [], waiting: [], ...o } as RunSummary);

describe("flightStats", () => {
  it("takes the newest Flight of the branch and counts only the finished ones", () => {
    const runs = [run({ number: 5, status: "running", finished_at: 0 }), run({ number: 4 }), run({ number: 3, status: "failed", finished_at: 121000 }), run({ number: 2, branch: "dev", status: "failed" }), run({ number: 1, event: "pull_request" })];
    const s = flightStats(runs, "main");
    expect(s.latest?.number).toBe(5);
    expect(s.finished).toBe(2);
    expect(s.rate).toBe(0.5);
    expect(s.medianSeconds).toBe(90);
  });
  it("says nothing when no Flight finished", () => {
    expect(flightStats([], "main")).toEqual({ latest: null, rate: null, medianSeconds: 0, finished: 0 });
  });
});

describe("helpers", () => {
  it("median", () => { expect(median([3, 1, 2])).toBe(2); expect(median([1, 2, 3, 4])).toBe(2.5); expect(median([])).toBe(0); });
  it("span", () => { expect(span(38)).toBe("38s"); expect(span(252)).toBe("4m 12s"); expect(span(3900)).toBe("1h 05m"); });
  it("pullCycleHours", () => {
    const p = (state: string, c: string, m?: string) => ({ state, created_at: c, merged_at: m }) as unknown as Pull;
    expect(pullCycleHours([p("merged", "2026-01-01T00:00:00Z", "2026-01-01T04:00:00Z"), p("merged", "2026-01-01T00:00:00Z", "2026-01-01T08:00:00Z"), p("open", "2026-01-01T00:00:00Z")])).toBe(6);
  });
  it("groupOf", () => {
    expect(groupOf({ tool: "gitleaks" })).toBe("secrets");
    expect(groupOf({ tool: "x", secret: true })).toBe("secrets");
    expect(groupOf({ tool: "checkov" })).toBe("iac");
    expect(groupOf({ tool: "trivy-image" })).toBe("image");
    expect(groupOf({ tool: "osv-scanner" })).toBe("dependencies");
    expect(groupOf({ tool: "semgrep" })).toBe("code");
    expect(groupOf({ tool: "mystery" })).toBe("other");
  });
});

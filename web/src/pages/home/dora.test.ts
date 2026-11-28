import { describe, expect, it } from "vitest";
import type { InsightDelivery } from "../../insightsApi";
import { measures, rateFailure, rateFrequency, rateLead, rateRestore, span } from "./dora";

const d = (o: Partial<InsightDelivery> = {}): InsightDelivery => ({ launches: 10, failures: 1, frequency_per_week: 2.5, lead_time_median_s: 7200, change_failure_rate: 0.1, time_to_restore_median_s: 1800, unrestored: 0, series: [], ...o });

describe("the DORA bands", () => {
  it("rate each measure", () => {
    expect([rateFrequency(10), rateFrequency(2), rateFrequency(0.5), rateFrequency(0.1)]).toEqual(["Elite", "High", "Medium", "Low"]);
    expect([rateLead(3600), rateLead(3 * 86400), rateLead(20 * 86400), rateLead(40 * 86400)]).toEqual(["Elite", "High", "Medium", "Low"]);
    expect([rateFailure(0.02), rateFailure(0.08), rateFailure(0.12), rateFailure(0.4)]).toEqual(["Elite", "High", "Medium", "Low"]);
    expect([rateRestore(600), rateRestore(7200), rateRestore(3 * 86400), rateRestore(9 * 86400)]).toEqual(["Elite", "High", "Medium", "Low"]);
  });
  it("write a time with its unit", () => {
    expect(span(45)).toEqual({ value: "45", unit: "s" });
    expect(span(1800)).toEqual({ value: "30", unit: "min" });
    expect(span(7200)).toEqual({ value: "2", unit: "h" });
    expect(span(3 * 86400)).toEqual({ value: "3", unit: "days" });
  });
});

describe("the four measures", () => {
  it("say not enough data instead of hiding when nothing was launched", () => {
    expect(measures(d({ launches: 0 }), null).map((m) => m.missing)).toEqual(Array(4).fill("Not enough data yet"));
    expect(measures(undefined, null)).toHaveLength(4);
  });
  it("show a value, a rating and a trend against the period before", () => {
    const [f, l, c, r] = measures(d(), d({ frequency_per_week: 1, lead_time_median_s: 3600, change_failure_rate: 0.2, time_to_restore_median_s: 1800 }));
    expect([f.value, f.unit, f.rating, f.trend]).toEqual(["2.5", "a week", "High", "better"]);
    expect([l.value, l.unit, l.rating, l.trend]).toEqual(["2", "h", "Elite", "worse"]);
    expect([c.value, c.unit, c.rating, c.trend]).toEqual(["10", "%", "High", "better"]);
    expect([r.rating, r.trend]).toEqual(["Elite", "same"]);
  });
  it("calls a fall to zero a change, not a lack of one", () => {
    expect(measures(d({ change_failure_rate: 0 }), d({ change_failure_rate: 0.2 }))[2].trend).toBe("better");
    expect(measures(d({ change_failure_rate: 0.2 }), d({ change_failure_rate: 0 }))[2].trend).toBe("worse");
    expect(measures(d({ change_failure_rate: 0 }), d({ change_failure_rate: 0 }))[2].trend).toBe("same");
  });
  it("label what needs change and incident records", () => {
    const r = measures(d({ time_to_restore_median_s: 0, failures: 2 }), null)[3];
    expect(r.value).toBe("");
    expect(r.missing).toMatch(/change and incident records/);
    expect(measures(d(), null)[0].trend).toBe("");
  });
  it("use the share of changes when records link them", () => {
    const c = measures(d(), null, 0.02)[2];
    expect([c.value, c.rating]).toEqual(["2", "Elite"]);
  });
});

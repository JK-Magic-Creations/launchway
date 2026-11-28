import type { InsightDelivery } from "../../insightsApi";

/** A delivery answer; the series is optional (a Project's page has the measures without it). */
export type DeliveryLike = Omit<InsightDelivery, "series" | "scope"> & { series?: InsightDelivery["series"]; scope?: InsightDelivery["scope"] };

// The four DORA measures of delivery, with the rating each falls in and how it moved against the period before. Plain
// functions, tested. The bands are the DORA research's: elite, high, medium, low.

export type Rating = "Elite" | "High" | "Medium" | "Low";
export type MeasureId = "frequency" | "lead" | "failure" | "restore";
export interface Measure {
  id: MeasureId; label: string; value: string; unit: string;
  /** Empty when there is not enough to rate. */
  rating: Rating | ""; trend: "better" | "worse" | "same" | "";
  /** What is missing, when the measure cannot be shown. */
  missing: string; how: string; series: number[];
}

const HOUR = 3600, DAY = 86400;
const pick = <T,>(v: number, bands: [number, T][], last: T): T => (bands.find(([max]) => v < max) ?? [0, last])[1];

export const rateFrequency = (perWeek: number): Rating => (perWeek >= 7 ? "Elite" : perWeek >= 1 ? "High" : perWeek >= 0.23 ? "Medium" : "Low");
export const rateLead = (s: number): Rating => pick<Rating>(s, [[DAY, "Elite"], [7 * DAY, "High"], [30 * DAY, "Medium"]], "Low");
export const rateFailure = (rate: number): Rating => (rate <= 0.05 ? "Elite" : rate <= 0.1 ? "High" : rate <= 0.15 ? "Medium" : "Low");
export const rateRestore = (s: number): Rating => pick<Rating>(s, [[HOUR, "Elite"], [DAY, "High"], [7 * DAY, "Medium"]], "Low");

/** A time in seconds as a short phrase with its unit: 42 min, 3.5 h, 2.1 days. */
export function span(s: number): { value: string; unit: string } {
  if (s < 90) return { value: String(Math.round(s)), unit: "s" };
  if (s < 90 * 60) return { value: String(Math.round(s / 60)), unit: "min" };
  if (s < 48 * HOUR) return { value: (Math.round((s / HOUR) * 10) / 10).toString(), unit: "h" };
  return { value: (Math.round((s / DAY) * 10) / 10).toString(), unit: "days" };
}

function trendOf(now: number, before: number | undefined, higherIsBetter: boolean): Measure["trend"] {
  if (before === undefined) return "";
  if (now === before) return "same";
  // A small move is noise, but only a ratio of two real numbers can say so: 20% to 0% is better, whatever the ratio.
  if (now !== 0 && before !== 0 && Math.abs(now - before) / before < 0.05) return "same";
  return (now > before) === higherIsBetter ? "better" : "worse";
}

const HOW_NOW: Record<MeasureId, string> = { frequency: "", lead: "", failure: "", restore: "" };
const HOW: Record<MeasureId, string> = {
  frequency: "How often Launches reach an environment: the number of Launches in the period, divided by the weeks in it.",
  lead: "How long a change takes from its commit to a Launch: the middle value over the Launches in the period.",
  failure: "The share of Launches that failed or were rolled back, out of the Launches in the period.",
  restore: "How long it takes to be healthy again after a failed Launch: the middle time from the failure to the next good Launch.",
};

/** The four measures of a delivery answer. `linked` is the share of changes that failed, when change records say so
 * (the changes and incidents records); without them the share of Launches that failed stands in, and is said so. */
export function measures(d: DeliveryLike | undefined | null, prev: DeliveryLike | undefined | null, linked?: number): Measure[] {
  const none = !d || d.launches === 0;
  const hasPrev = !!prev && prev.launches > 0;
  const base = (id: MeasureId, label: string, series: number[]): Measure => ({ id, label, value: "", unit: "", rating: "", trend: "", missing: "", how: HOW_NOW[id], series });
  const pts = d?.series ?? [];
  const which = d?.scope === "production" ? " Counted for production only: the Launches to protected environments." : d?.scope === "all environments" ? " Counted for all environments, because this installation has no protected environment." : "";
  for (const k of Object.keys(HOW) as MeasureId[]) HOW_NOW[k] = HOW[k] + which;
  const f = base("frequency", "{Deploy} frequency", pts.map((p) => p.launches));
  const l = base("lead", "Lead time for changes", pts.map((p) => p.lead_time_median_s));
  const c = base("failure", "Change failure rate", pts.map((p) => (p.launches ? p.failures / p.launches : 0)));
  const r = base("restore", "Time to restore", pts.map((p) => p.time_to_restore_median_s));
  if (!d || none) { for (const m of [f, l, c, r]) m.missing = "Not enough data yet"; return [f, l, c, r]; }
  f.value = String(Math.round(d.frequency_per_week * 10) / 10); f.unit = "a week"; f.rating = rateFrequency(d.frequency_per_week);
  f.trend = trendOf(d.frequency_per_week, hasPrev ? prev!.frequency_per_week : undefined, true);
  if (d.lead_time_median_s > 0) {
    ({ value: l.value, unit: l.unit } = span(d.lead_time_median_s)); l.rating = rateLead(d.lead_time_median_s);
    l.trend = trendOf(d.lead_time_median_s, hasPrev ? prev!.lead_time_median_s : undefined, false);
  } else l.missing = "Not enough data yet";
  const rate = linked ?? d.change_failure_rate;
  c.value = String(Math.round(rate * 100)); c.unit = "%"; c.rating = rateFailure(rate);
  c.trend = trendOf(rate, linked === undefined && hasPrev ? prev!.change_failure_rate : undefined, false);
  if (linked === undefined) c.how += " Counted from Launches until change records link changes to Launches; then it is the share of changes that caused a failure.";
  if (d.time_to_restore_median_s > 0) {
    ({ value: r.value, unit: r.unit } = span(d.time_to_restore_median_s)); r.rating = rateRestore(d.time_to_restore_median_s);
    r.trend = trendOf(d.time_to_restore_median_s, hasPrev ? prev!.time_to_restore_median_s : undefined, false);
  } else r.missing = d.failures > 0 ? "No restore recorded yet: needs change and incident records" : "No failure to restore from yet";
  return [f, l, c, r];
}

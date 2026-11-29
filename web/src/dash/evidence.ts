import type { RunSummary } from "../api";

/** The evidence a Flight already holds, in a few words: tests and findings. */
export function evidenceOf(r: Pick<RunSummary, "tests" | "findings"> | undefined): string[] {
  if (!r) return [];
  const out: string[] = [];
  if (r.tests) out.push(`tests ${r.tests.passed} passed, ${r.tests.failed + r.tests.errored} failed${r.tests.flaky ? `, ${r.tests.flaky} flaky` : ""}`);
  if (r.findings) {
    const bad = r.findings.critical + r.findings.high;
    out.push(bad > 0 ? `${bad} critical or high ${bad === 1 ? "finding" : "findings"}` : "no critical or high findings");
  }
  return out;
}

import { describe, expect, it } from "vitest";
import type { Approval, Me } from "../../api";
import { evidenceOf, tapsFor } from "./oneTap";

const me = { user: "ann", groups: ["devs"], roles: { web: "operator" }, admin: false } as unknown as Me;
const ap = (o: Partial<Approval> = {}): Approval => ({ run_id: "r1", project: "web", run_number: 4, step_id: "ok", message: "", started_by: "bob", commit_subject: "", short_sha: "", branch: "main", waiting_since: 1, deadline: 0, ...o });
const open = { allow_self: false, sign_in: true };

describe("one tap on a Clearance", () => {
  it("is on for an operator who did not start the Flight", () => {
    expect(tapsFor(ap(), me, open, 100)).toEqual({ clear: "", hold: "", quorum: "" });
  });
  it("turns Clear off for the person who started it, but leaves Hold", () => {
    const t = tapsFor(ap({ started_by: "ann" }), me, open, 100);
    expect(t.clear).not.toBe("");
    expect(t.hold).toBe("");
  });
  it("allows the person who started it where the installation allows that", () => {
    expect(tapsFor(ap({ started_by: "ann" }), me, { allow_self: true, sign_in: true }, 100).clear).toBe("");
  });
  it("turns both off after the deadline, and for someone who may not operate there", () => {
    expect(tapsFor(ap({ deadline: 50 }), me, open, 100).hold).toMatch(/expired/);
    const viewer = { ...me, roles: { web: "viewer" } } as unknown as Me;
    const t = tapsFor(ap(), viewer, open, 100);
    expect(t.clear).not.toBe("");
    expect(t.hold).not.toBe("");
  });
  it("respects named approvers, and a second approval from the same person", () => {
    const t = tapsFor(ap({ approvers: { users: ["cy"], count: 1 } }), me, open, 100);
    expect(t.clear).toMatch(/named/);
    const named = tapsFor(ap({ approvers: { groups: ["devs"], count: 1 } }), me, open, 100);
    expect(named.clear).toBe("");
    const twice = tapsFor(ap({ approvals_needed: 2, approvals: [{ actor: "ann", at: 1 }] }), me, open, 100);
    expect(twice.clear).toMatch(/already/);
    expect(twice.hold).toBe("");
    expect(twice.quorum).toBe("1 of 2 approved");
  });
  it("says what evidence the Flight holds", () => {
    expect(evidenceOf(undefined)).toEqual([]);
    expect(evidenceOf({ tests: { total: 5, passed: 4, failed: 1, errored: 0, skipped: 0, flaky: 0, duration_ms: 0 }, findings: { total: 2, critical: 0, high: 1, medium: 1, low: 0, unknown: 0 } } as never))
      .toEqual(["tests 4 passed, 1 failed", "1 critical or high finding"]);
  });
});

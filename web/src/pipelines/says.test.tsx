import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Flight, FlightStep } from "./reads.ts";
import { verdictOf } from "./says.tsx";

const flight = (status: Flight["status"]): Flight => ({
  id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a10",
  pipeline_id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a80",
  number: 7,
  status,
  ref: "main",
  trigger: "push",
  started_by: { kind: "person", id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60" },
  cancel_requested: false,
  allowed_failures: 0,
  deadline: "2027-01-01T00:00:00Z",
  created_at: "2026-03-01T10:00:00Z",
  started_at: "2026-03-01T10:00:05Z",
  ...(status === "succeeded" ? { finished_at: "2026-03-01T10:02:10Z" } : {}),
});

const step = (name: string, status: FlightStep["status"], extra: Partial<FlightStep> = {}): FlightStep => ({
  id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4aa1",
  step: name,
  attempt: 1,
  status,
  needs: [],
  has_log: true,
  log_bytes: 10,
  log_complete: true,
  artifacts: 0,
  ...extra,
});

function said(status: Flight["status"], steps: readonly FlightStep[]): string {
  const { says, next } = verdictOf(flight(status), steps);
  return (
    render(
      <p>
        {says}. {next}
      </p>,
    ).container.textContent ?? ""
  );
}

describe("what a run's page says first", () => {
  it.each([
    ["failed", [step("test", "failed", { exit_code: 2 })], "test failed with exit code 2. Its log is below."],
    ["failed", [step("test", "failed")], "test failed. Its log is below."],
    ["failed", [], "This run failed. No step of it failed"],
    ["running", [step("test", "succeeded"), step("scan", "running")], "scan is running. 1 of 2 steps have ended."],
    ["running", [step("test", "pending")], "Running. 0 of 1 steps have ended."],
    ["succeeded", [step("test", "succeeded")], "Every step passed. It took 2 min 5 s."],
    [
      "succeeded",
      [step("test", "succeeded"), step("scan", "skipped")],
      "This run passed. 1 of 2 steps passed. It took",
    ],
    ["succeeded", [], "This run passed. It had no steps."],
    ["queued", [], "Waiting to start. This run has no steps yet"],
    ["queued", [step("test", "pending")], "Waiting to start. It starts when a Station is free."],
    ["canceled", [], "This run was canceled. Start a new run"],
  ] as const)("says how a run that is %s with these steps stands", (status, steps, want) => {
    expect(said(status, steps)).toContain(want);
  });
});

import type { ReactNode } from "react";
import { formatTime } from "../kit/Time.tsx";
import { Name } from "../repositories/Name.tsx";
import type { Flight, FlightStep } from "./reads.ts";
import { flightTook, stepEnded } from "./words.ts";

/** What the head of a run's page says: how it stands, and what comes next. */
type Said = { readonly says: ReactNode; readonly next: ReactNode };

function failed(step: FlightStep | undefined): Said {
  if (step === undefined) {
    return { says: "This run failed", next: "No step of it failed: why it ended is said beside its facts, below." };
  }
  return {
    says: (
      <>
        <Name>{step.step}</Name> failed{step.exit_code === undefined ? "" : ` with exit code ${step.exit_code}`}
      </>
    ),
    next: "Its log is below. Fix the cause and push, or start a new run.",
  };
}

function running(steps: readonly FlightStep[]): Said {
  const now = steps.find((s) => s.status === "running");
  const ended = steps.filter((s) => stepEnded(s.status)).length;
  return {
    says:
      now === undefined ? (
        "Running"
      ) : (
        <>
          <Name>{now.step}</Name> is running
        </>
      ),
    next: `${ended} of ${steps.length} steps have ended. This page follows the run by itself.`,
  };
}

function passed(flight: Flight, steps: readonly FlightStep[]): Said {
  const count = steps.filter((s) => s.status === "succeeded").length;
  const took = flightTook(flight);
  const time = took === null ? "" : `It took ${took}.`;
  if (count === steps.length && count > 0) {
    return { says: "Every step passed", next: time };
  }
  const rest = count === steps.length ? "It had no steps." : `${count} of ${steps.length} steps passed.`;
  const allowed = flight.allowed_failures;
  const failures = allowed === 0 ? "" : `${allowed} failed, which the pipeline allows.`;
  return { says: "This run passed", next: [rest, failures, time].filter((w) => w !== "").join(" ") };
}

function canceled(flight: Flight): Said {
  return {
    says: "This run was canceled",
    next:
      flight.replaced_by === undefined
        ? flight.cancel_cause === "deadline"
          ? "It had not ended at its deadline."
          : "Start a new run when you are ready."
        : `A newer push to the branch replaced it: see run ${flight.replaced_by.number}.`,
  };
}

/** verdictOf says how a run stands and what comes next, from what the server answered and nothing else. */
export function verdictOf(flight: Flight, steps: readonly FlightStep[]): Said {
  switch (flight.status) {
    case "failed":
      return failed(steps.find((s) => s.status === "failed" && !s.failure_allowed));
    case "running":
      return flight.stopping === true
        ? {
            says: "This run is being stopped",
            next:
              flight.clean_up === undefined
                ? "It was canceled. It ends when the Stations have stopped its steps."
                : `It was canceled. The steps that run always clean up once the rest has stopped, until ${formatTime(flight.clean_up.ends_at)} at the latest.`,
          }
        : running(steps);
    case "succeeded":
      return passed(flight, steps);
    case "queued":
      if (flight.wait_reason === "older_stopping") {
        return {
          says: "Waiting for an older run to stop",
          next: "A step of an older push may still be running. This run starts when it can no longer run.",
        };
      }
      return {
        says: "Waiting to start",
        next:
          steps.length === 0
            ? "This run has no steps yet: a Station reads the pipeline file at the ref first, and then the steps appear here."
            : "It starts when a Station is free. This page follows it by itself.",
      };
    default:
      return canceled(flight);
  }
}

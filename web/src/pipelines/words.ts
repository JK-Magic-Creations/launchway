import type { LightState } from "../kit/Runway.tsx";
import type { Flight, FlightStep } from "./reads.ts";

export const flightWords: Readonly<Record<Flight["status"], string>> = {
  queued: "Waiting to start",
  running: "Running",
  succeeded: "Passed",
  failed: "Failed",
  canceled: "Canceled",
};

/** stateWords is the state of a run, with the failures its pipeline allowed: a run that passed with one is never shown as a plain success. */
export function stateWords(f: Pick<Flight, "status" | "allowed_failures">): string {
  return f.allowed_failures === 0
    ? flightWords[f.status]
    : `${flightWords[f.status]}, ${f.allowed_failures} failed (allowed)`;
}

/** The light of a Flight, beside its state in words. */
export const flightLights: Readonly<Record<Flight["status"], LightState>> = {
  queued: "waiting",
  running: "running",
  succeeded: "ok",
  failed: "failed",
  canceled: "skipped",
};

export const stepWords: Readonly<Record<FlightStep["status"], string>> = {
  pending: "Waiting",
  queued: "Waiting for a Station",
  claimed: "Starting",
  running: "Running",
  succeeded: "Passed",
  failed: "Failed",
  skipped: "Skipped",
  canceled: "Canceled",
};

const principals: Readonly<Record<Flight["started_by"]["kind"], string>> = {
  person: "a person",
  service: "a service",
  agent: "an agent",
  system: "the system",
  operator: "the operator",
};

/** startedBy says who started a Flight, as far as the server tells: the kind of principal, never a name it does not give. */
export function startedBy(flight: Flight): string {
  return `Started by ${principals[flight.started_by.kind]}`;
}

/** A step that has ended, or is no longer going to run. */
export function stepEnded(status: FlightStep["status"]): boolean {
  return status === "succeeded" || status === "failed" || status === "skipped" || status === "canceled";
}

/** A step that has begun, so that its log can be read. */
export function stepBegun(status: FlightStep["status"]): boolean {
  return status === "running" || status === "succeeded" || status === "failed" || status === "canceled";
}

export function flightEnded(status: Flight["status"]): boolean {
  return status === "succeeded" || status === "failed" || status === "canceled";
}

/** took writes how long something lasted, in the two largest units that matter: "3 s", "2 min 5 s", "1 h 4 min". A time that is not
 * one, or an end before the start, gives nothing. */
export function took(from: string | undefined, to: string | undefined): string | null {
  if (from === undefined || to === undefined) {
    return null;
  }
  const ms = new Date(to).getTime() - new Date(from).getTime();
  if (!Number.isFinite(ms) || ms < 0) {
    return null;
  }
  const s = Math.round(ms / 1000);
  if (s < 60) {
    return `${s} s`;
  }
  const m = Math.floor(s / 60);
  if (m < 60) {
    return `${m} min ${s % 60} s`;
  }
  return `${Math.floor(m / 60)} h ${m % 60} min`;
}

/** secondsOf is how long a run that ended took, from its first step to its end; null while it has not. */
export function secondsOf(f: Flight): number | null {
  const s = (new Date(f.finished_at ?? "").getTime() - new Date(f.started_at ?? "").getTime()) / 1000;
  return Number.isFinite(s) && s >= 0 ? s : null;
}

/** The start of a Flight for a duration: the first step began, else it was made. */
export function flightTook(f: Flight): string | null {
  return took(f.started_at ?? f.created_at, f.finished_at);
}

/** shortCommit is the first characters of a commit id, the way a person reads one. */
export function shortCommit(id: string): string {
  return id.slice(0, 8);
}

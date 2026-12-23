// What the pages of one pipeline and one run read: each is one operation of the server, for one Organization. The ids that come from
// an address are checked against the contract's own patterns before anything is asked (a test keeps these the same as the contract's).
import { csrf, memberCall } from "../access/operatorCall.ts";
import { operations, type Schemas } from "../api/contract.gen.ts";
import { address } from "../api/http.ts";
import type { Validate } from "./useChecked.ts";

export type Pipeline = Schemas["Pipeline"];
export type Flight = Schemas["Flight"];
export type FlightStep = Schemas["FlightStep"];
type Artifact = Schemas["Artifact"];
export type LogText = Schemas["LogText"];

/** What the contract allows as the name of a pipeline or a step, and as the id of a Flight (api/openapi.yaml). */
export const namePattern = /^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$/;
export const idPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
/** The number of a Flight in an address: a whole number from one, small enough to be exact. */
export const numberPattern = /^[1-9][0-9]{0,14}$/;

/** repositoryNameOf is the name a repository has on this server, taken from the address a pipeline was given: the last part, without
 * ".git". The pipeline says only the address, so a repository kept elsewhere has a name that no repository here has. */
export function repositoryNameOf(address: string): string {
  return (
    address
      .replace(/\/+$/, "")
      .split("/")
      .pop()
      ?.replace(/\.git$/, "") ?? address
  );
}

/** repositoryToRead is the name to look a pipeline's repository up by, or nothing when the address gives no name the contract allows (it
 * ends in "..", or holds a space): such a name is never sent, since the call would refuse it before it left. The pipeline names its
 * repository by id as well, but the server has no operation that reads a repository by id, so the name is what is looked up. */
export function repositoryToRead(address: string): string | null {
  const name = repositoryNameOf(address);
  return namePattern.test(name) ? name : null;
}

/** checkDefinition asks the server what it makes of the text of a pipeline file. It reads no repository and keeps nothing. */
export function checkDefinition(organization: string, path: string, pipeline: string): Validate {
  return async (definition, signal) =>
    (
      await memberCall(
        "pipelinesValidateDefinition",
        // The server refuses a key on a check, which keeps nothing.
        {
          path: { organization },
          headers: { ...csrf, "Idempotency-Key": "" },
          body: { definition, path, pipeline },
        },
        signal,
      )
    ).data;
}

/** A page of a list as the server gives it. */
type Paged<T> = { readonly items: readonly T[]; readonly next: string | undefined };

/** The most bytes the page asks of a log at once; the server gives at most this much of the text form. */
export const logChunk = 65536;

type LogQuery = { readonly tail: number } | { readonly offset: number; readonly length: number };

/** The ref a run is started at is checked against what the contract allows (FlightStart.ref) before it is sent. */
export const refPattern = /^[A-Za-z0-9][A-Za-z0-9._/@+-]{0,255}$/;

/** Which steps of a run are run again: all when neither is said. */
export type Repeat = Schemas["FlightRerun"];

export type PipelineSource = {
  readonly pipeline: (signal: AbortSignal) => Promise<Pipeline>;
  /** The runs of the pipeline, newest first. */
  readonly flights: (cursor: string | undefined, limit: number, signal: AbortSignal) => Promise<Paged<Flight>>;
  /** The run with the number a person sees, whether or not the list of runs holds it. */
  readonly numbered: (number: number, signal: AbortSignal) => Promise<Flight>;
  readonly flight: (id: string, signal: AbortSignal) => Promise<Flight>;
  /** The latest attempt of every step: the pages of the list are read in turn, up to a bound. */
  readonly steps: (flight: string, signal: AbortSignal) => Promise<{ items: readonly FlightStep[]; more: boolean }>;
  readonly artifacts: (flight: string, cursor: string | undefined, signal: AbortSignal) => Promise<Paged<Artifact>>;
  readonly log: (
    flight: string,
    step: string,
    attempt: number,
    query: LogQuery,
    signal: AbortSignal,
  ) => Promise<LogText>;
  /** The pipeline's file at a ref of its repository. */
  readonly file: (repository: string, ref: string, path: string, signal: AbortSignal) => Promise<Schemas["GitBlob"]>;
  /** The file as a Station last read it, for a repository the page cannot read itself. */
  readonly readByStation: (signal: AbortSignal) => Promise<Schemas["PipelineFile"]>;
  /** The file a run was planned from, with the commit it was read at. */
  readonly fileOfRun: (number: number, signal: AbortSignal) => Promise<Schemas["PipelineFile"]>;
  /** Cancels a run that is open, with a reason or none. */
  readonly cancel: (
    flight: string,
    reason: string,
    key: string,
    signal: AbortSignal,
    /** Ends a canceled run although a Station does not answer. It takes no reason. */
    force?: boolean,
  ) => Promise<Flight>;
  /** What running a run again would run and take over; it starts nothing. */
  readonly plan: (flight: string, repeat: Repeat, signal: AbortSignal) => Promise<Schemas["FlightRerunPlan"]>;
  /** Runs a run that ended again, as a new run of the same commit. */
  readonly rerun: (flight: string, repeat: Repeat, key: string, signal: AbortSignal) => Promise<Flight>;
  /** Starts a run. The key names the start intended: sent again, it makes no second run. */
  readonly start: (ref: string | undefined, key: string, signal: AbortSignal) => Promise<Flight>;
};

/** The pages of steps read at most: a Flight of more attempts than this says so. */
const stepPages = 5;

/** serverPipeline reads one pipeline of an Organization through the server's own operations. */
export function serverPipeline(organization: string, pipeline: string): PipelineSource {
  const path = { organization, pipeline };
  return {
    pipeline: async (signal) => (await memberCall("pipelinesGetPipeline", { path }, signal)).data,
    flights: async (cursor, limit, signal) => {
      const { data } = await memberCall(
        "pipelinesListFlights",
        {
          path,
          query: { limit, ...(cursor === undefined ? {} : { cursor }) },
        },
        signal,
      );
      return { items: data.items, next: data.next_cursor };
    },
    flight: async (id, signal) =>
      (await memberCall("pipelinesGetFlight", { path: { organization, flight: id } }, signal)).data,
    numbered: async (number, signal) =>
      (await memberCall("pipelinesGetFlightByNumber", { path: { ...path, number: String(number) } }, signal)).data,
    steps: async (flight, signal) => {
      const all: FlightStep[] = [];
      let cursor: string | undefined;
      for (let page = 0; page < stepPages; page += 1) {
        const { data } = await memberCall(
          "pipelinesListFlightSteps",
          { path: { organization, flight }, query: { limit: 200, ...(cursor === undefined ? {} : { cursor }) } },
          signal,
        );
        all.push(...data.items);
        cursor = data.next_cursor;
        if (cursor === undefined) {
          return { items: all, more: false };
        }
      }
      return { items: all, more: true };
    },
    artifacts: async (flight, cursor, signal) => {
      const { data } = await memberCall(
        "pipelinesListFlightArtifacts",
        { path: { organization, flight }, query: { limit: 50, ...(cursor === undefined ? {} : { cursor }) } },
        signal,
      );
      return { items: data.items, next: data.next_cursor };
    },
    log: async (flight, step, attempt, query, signal) =>
      (
        await memberCall(
          "pipelinesReadStepLogText",
          { path: { organization, flight, step }, query: { attempt, ...query } },
          signal,
        )
      ).data,
    file: async (repository, ref, file, signal) =>
      (await memberCall("gitGetBlob", { path: { organization, repository }, query: { ref, path: file } }, signal)).data,
    readByStation: async (signal) => (await memberCall("pipelinesGetPipelineFile", { path, query: {} }, signal)).data,
    fileOfRun: async (number, signal) =>
      (await memberCall("pipelinesGetPipelineFile", { path, query: { flight: String(number) } }, signal)).data,
    cancel: async (flight, reason, key, signal, force) =>
      (
        await memberCall(
          "pipelinesCancelFlight",
          {
            path: { organization, flight },
            headers: { ...csrf, "Idempotency-Key": key },
            body: force === true ? { force } : reason === "" ? {} : { reason },
          },
          signal,
        )
      ).data,
    plan: async (flight, { failed, steps }, signal) =>
      (
        await memberCall(
          "pipelinesPlanRerun",
          {
            path: { organization, flight },
            query: {
              ...(failed === undefined ? {} : { failed }),
              ...(steps === undefined ? {} : { steps: steps.join(",") }),
            },
          },
          signal,
        )
      ).data,
    rerun: async (flight, repeat, key, signal) =>
      (
        await memberCall(
          "pipelinesRerunFlight",
          { path: { organization, flight }, headers: { ...csrf, "Idempotency-Key": key }, body: repeat },
          signal,
        )
      ).data,
    start: async (ref, key, signal) =>
      (
        await memberCall(
          "pipelinesStartFlight",
          { path, headers: { ...csrf, "Idempotency-Key": key }, body: ref === undefined ? {} : { ref } },
          signal,
        )
      ).data,
  };
}

/** artifactAddress is where a browser downloads an artifact: the contract's own address for the download. The browser sends its
 * session cookie to its own origin; nothing that authorizes the download is ever put in the address. */
export function artifactAddress(organization: string, flight: string, artifact: string): string {
  return address(operations.pipelinesDownloadArtifact.path, { path: { organization, flight, artifact } });
}

/** Every attempt of the step of the latest one given, the latest first. */
export function triesOf(steps: readonly FlightStep[], latest: FlightStep): readonly [FlightStep, ...FlightStep[]] {
  const earlier = steps.filter((s) => s.step === latest.step && s.attempt < latest.attempt);
  return [latest, ...earlier.sort((a, b) => b.attempt - a.attempt)];
}

/** The latest attempt of each step, in the order the server listed the steps. */
export function latestAttempts(steps: readonly FlightStep[]): readonly FlightStep[] {
  const latest = new Map<string, FlightStep>();
  for (const s of steps) {
    const held = latest.get(s.step);
    if (held === undefined || s.attempt > held.attempt) {
      latest.set(s.step, s);
    }
  }
  return [...latest.values()];
}

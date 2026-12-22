import { useCallback } from "react";
import { memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { useRead } from "../app/useRead.ts";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Loading } from "../kit/Loading.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { Time } from "../kit/Time.tsx";
import { runAddress } from "../pipelines/addresses.ts";
import { flightLights, flightWords } from "../pipelines/words.ts";
import { Failed } from "./Failed.tsx";

type Flight = Schemas["Flight"];

/** The most pipelines whose runs are read for one pull request. */
const mostPipelines = 8;

/** Whether a run is of the head: at its commit, or asked for the branch and not yet read by a Station. */
const ofHead = (f: Flight, head: string, branch: string): boolean =>
  f.commit === head || (f.commit === undefined && f.ref === branch);

type Runs = { readonly rows: readonly (readonly [string, Flight])[]; readonly unread: boolean; readonly none: boolean };

/** runsOf reads the pipelines linked to the repository and their newest runs, and keeps those of the head. */
async function runsOf(
  organization: string,
  repository: string,
  head: string,
  branch: string,
  most: number,
  signal: AbortSignal,
): Promise<Runs> {
  const { data } = await memberCall(
    "pipelinesListPipelines",
    { path: { organization }, query: { limit: 100 } },
    signal,
  );
  const linked = data.items.filter((p) => p.repository_id === repository);
  const read = await Promise.all(
    linked.slice(0, most).map(async (p) => {
      const flights = await memberCall(
        "pipelinesListFlights",
        { path: { organization, pipeline: p.name }, query: { limit: 20 } },
        signal,
      );
      return flights.data.items.filter((f) => ofHead(f, head, branch)).map((f) => [p.name, f] as const);
    }),
  );
  return {
    rows: read.flat(),
    unread: linked.length > most || data.next_cursor !== undefined,
    none: linked.length === 0,
  };
}

function rowOf([pipeline, f]: readonly [string, Flight]): ListRow {
  return {
    id: f.id,
    light: flightLights[f.status],
    title: `${pipeline}, run ${f.number}`,
    detail: flightWords[f.status],
    code: false,
    end: <Time at={f.created_at} relative={true} />,
    to: runAddress(pipeline, f.number, f.id),
  };
}

/** PullRuns is the runs of the pipelines of this repository at the head of a pull request. */
export function PullRuns({
  organization,
  repository,
  head,
  branch,
  most = mostPipelines,
}: {
  readonly organization: string;
  /** The repository's id, as a pipeline names it. */
  readonly repository: string;
  readonly head: string;
  readonly branch: string;
  /** The most pipelines whose runs are read here. */
  readonly most?: number;
}) {
  const read = useRead(
    useCallback(
      (signal: AbortSignal) => runsOf(organization, repository, head, branch, most, signal),
      [organization, repository, head, branch, most],
    ),
  );
  if (read.state === "loading") {
    return <Loading what="the runs" />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what="The list of runs" />;
  }
  const { rows, unread, none } = read.value;
  return (
    <>
      {rows.length === 0 ? (
        <EmptyState title={none ? "No pipeline is linked to this repository" : "No run of the newest commit"}>
          {none
            ? "A run shows here once a pipeline of this repository starts one."
            : "No pipeline's latest runs are at the head of this pull request."}
        </EmptyState>
      ) : (
        <RowList label="Runs of the head" rows={rows.map(rowOf)} />
      )}
      {unread ? (
        <p role="note" className="muted">
          There are more pipelines than were read: see Pipelines for the rest.
        </p>
      ) : null}
    </>
  );
}

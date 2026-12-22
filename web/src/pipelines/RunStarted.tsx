import { useEffect, useState } from "react";
import { memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { Link } from "../kit/Link.tsx";
import { Name } from "../repositories/Name.tsx";
import { runAddress } from "./addresses.ts";
import type { Committed } from "./CommitForm.tsx";
import type { Flight, PipelineSource } from "./reads.ts";

/** How often, and how many times, the page looks for the run of a commit before it says that there is none. */
const watch = { every: 1500, times: 14 };

type Found =
  | { readonly state: "looking"; readonly run?: Flight }
  | { readonly state: "run"; readonly run: Flight }
  | { readonly state: "none"; readonly reason: string | null };

type Watched = {
  readonly organization: string;
  readonly pipeline: string;
  readonly pipelineId: string;
  readonly source: PipelineSource;
  readonly committed: Committed;
  /** The number of the newest run before the commit was made. */
  readonly before: number;
};

/** The run a push of this commit started: newer than the runs seen before, of this branch, and of this commit once it says one. */
function runOf(runs: readonly Flight[], before: number, branch: string, commit: string): Flight | undefined {
  return runs.find(
    (f) =>
      f.number > before && f.trigger === "push" && f.ref === branch && (f.commit === undefined || f.commit === commit),
  );
}

/** Whether the run has told all it will about whether the file wanted the push: it has read the file, or it has ended. */
const decided = (f: Flight): boolean => f.commit !== undefined || (f.status !== "queued" && f.status !== "running");

/** The words of a decision: the reason without the code it starts with. */
const plain = (reason: string): string => reason.replace(/^[a-z_]+: /, "");

const factOf = (entry: Schemas["AuditEntry"], name: string): string => {
  const value = entry.facts.find((f) => f.name === name)?.value;
  return typeof value === "string" ? value : "";
};

/** whyNone reads from the trail why a push started no run of the pipeline, or nothing when the trail does not say or may not be
 * read. */
async function whyNone(of: Watched, signal: AbortSignal): Promise<string | null> {
  try {
    const { data } = await memberCall(
      "listAuditTrail",
      { path: { organization: of.organization }, query: { target: of.pipelineId, limit: 20 } },
      signal,
    );
    const since = of.committed.at - 60_000;
    const entry = data.items.find(
      (e) =>
        e.kind === "pipelines.trigger_decided" &&
        factOf(e, "ref") === of.committed.made.branch &&
        Date.parse(e.recorded_at) >= since,
    );
    return entry === undefined ? null : plain(factOf(entry, "reason"));
  } catch {
    return null;
  }
}

/** What one look says: the run and whether there is more to wait for. */
async function lookOnce(of: Watched, last: boolean, signal: AbortSignal): Promise<Found> {
  const { branch, commit } = of.committed.made;
  const run = await of.source.flights(undefined, 20, signal).then(
    (page) => runOf(page.items, of.before, branch, commit),
    () => undefined,
  );
  if (run !== undefined && (decided(run) || last)) {
    return { state: "run", run };
  }
  if (last) {
    return { state: "none", reason: await whyNone(of, signal) };
  }
  return run === undefined ? { state: "looking" } : { state: "looking", run };
}

function useRunOf(of: Watched): Found {
  const [found, setFound] = useState<Found>({ state: "looking" });
  // What was asked when the panel was first drawn: it is drawn anew for another commit.
  const [asked] = useState(of);
  useEffect(() => {
    const stop = new AbortController();
    let timer = 0;
    let looked = 0;
    const look = async () => {
      looked += 1;
      const next = await lookOnce(asked, looked >= watch.times, stop.signal);
      if (!stop.signal.aborted) {
        setFound(next);
        if (next.state === "looking") {
          timer = window.setTimeout(() => void look(), watch.every);
        }
      }
    };
    void look();
    return () => {
      stop.abort();
      window.clearTimeout(timer);
    };
  }, [asked]);
  return found;
}

function RunLink({ pipeline, run }: { readonly pipeline: string; readonly run: Flight }) {
  return <Link to={runAddress(pipeline, run.number, run.id)}>run #{run.number}</Link>;
}

/** RunStarted says which run the commit started, or why none did. */
export function RunStarted(of: Watched) {
  const found = useRunOf(of);
  const run = found.state === "none" ? undefined : found.run;
  if (run?.cause === "not_triggered") {
    return (
      <p>
        No run of this commit: the file's <code>on</code> does not ask for a push to <Name>{run.ref}</Name> (
        <RunLink pipeline={of.pipeline} run={run} /> says so).
      </p>
    );
  }
  if (run !== undefined) {
    return (
      <p>
        It started <RunLink pipeline={of.pipeline} run={run} />.
      </p>
    );
  }
  if (found.state === "looking") {
    return <p className="muted">Looking for the run it starts…</p>;
  }
  return (
    <p>
      {found.state === "none" && found.reason !== null
        ? `No run started: ${found.reason}.`
        : "No run has started. A push starts one only when the file's on.push asks for it; the Runs tab shows one that starts late."}
    </p>
  );
}

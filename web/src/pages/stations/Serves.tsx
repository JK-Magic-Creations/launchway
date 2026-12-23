import { useCallback, useState } from "react";
import { Failure } from "../../access/Failure.tsx";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useAction } from "../../app/useAction.ts";
import { useRead } from "../../app/useRead.ts";
import { Button } from "../../kit/Button.tsx";
import { Card } from "../../kit/Card.tsx";
import { FocusHere } from "../../kit/FocusHere.tsx";
import { Loading } from "../../kit/Loading.tsx";

type Pool = Schemas["StationPool"];

/** What may have started work, as a pool names it. */
const starts = [
  { value: "push", label: "A push" },
  { value: "pull_request", label: "A pull request" },
  { value: "manual", label: "A person, the API or a repeat" },
] as const;

/** The first pipelines of the Organization, to choose from by name. */
const mostListed = 100;

function toggled(set: readonly string[], value: string): readonly string[] {
  return set.includes(value) ? set.filter((v) => v !== value) : [...set, value];
}

type Listed = Schemas["StationPoolPipeline"];
type Pipeline = Schemas["Pipeline"];

/** A pipeline as a pool lists it: what it reads from now. The listing ends when that changes. */
function seenNow(p: Pipeline): Listed {
  const { id, repository_url, repository_id, definition_path, default_branch } = p;
  return {
    id,
    repository_url,
    definition_path,
    default_branch,
    ...(repository_id === undefined ? {} : { repository_id }),
  };
}

function hasEnded(listed: Listed, now: Pipeline): boolean {
  const seen = seenNow(now);
  return (
    listed.repository_url !== seen.repository_url ||
    listed.repository_id !== seen.repository_id ||
    listed.definition_path !== seen.definition_path ||
    listed.default_branch !== seen.default_branch
  );
}

function Choices({
  slug,
  pool,
  onSaved,
}: {
  readonly slug: string;
  readonly pool: Pool;
  readonly onSaved: () => void;
}) {
  const read = useRead(
    useCallback(
      async (signal: AbortSignal) =>
        (
          await memberCall(
            "pipelinesListPipelines",
            { path: { organization: slug }, query: { limit: mostListed } },
            signal,
          )
        ).data,
      [slug],
    ),
  );
  const [pipelines, setPipelines] = useState<readonly Listed[]>(pool.serves_pipelines);
  const [repositories, setRepositories] = useState<readonly string[]>(pool.serves_repositories);
  const [events, setEvents] = useState<readonly string[]>(pool.serves_events);
  const [open, setOpen] = useState(false);
  const action = useAction();
  if (read.state === "loading") {
    return <Loading what="the pipelines" />;
  }
  if (read.state === "failed") {
    return <Failure error={read.error} />;
  }
  const known = read.value.items;
  const nothing = pipelines.length === 0 && repositories.length === 0;
  // What is listed and not on this page of pipelines stays listed, as it was seen, unless it is taken out.
  const others = pool.serves_pipelines.filter((l) => !known.some((p) => p.id === l.id));
  const tick = (p: Listed) =>
    setPipelines(pipelines.some((l) => l.id === p.id) ? pipelines.filter((l) => l.id !== p.id) : [...pipelines, p]);
  const save = () =>
    void action.run(async (signal) => {
      await memberCall(
        "setStationPoolServes",
        {
          path: { organization: slug, pool: pool.id },
          headers: csrf,
          body: {
            serves_pipelines: [...pipelines],
            serves_repositories: [...repositories],
            serves_events: [...events],
            ...(open && nothing ? { limited: false } : {}),
          },
        },
        signal,
      );
      onSaved();
    });
  return (
    <>
      <fieldset className="repo-pick">
        <legend>Pipelines it takes work of</legend>
        <p className="hint">
          A pipeline is listed as it reads now: its address, repository, file and default branch. Its own pool, which
          reads its file, is trusted with it too, and whoever may push a branch of the repository can send a step here.
        </p>
        {known.length === 0 ? <p className="muted">There is no pipeline yet.</p> : null}
        {known.map((p) => {
          const listed = pipelines.find((l) => l.id === p.id);
          return (
            <label key={p.id}>
              <input type="checkbox" checked={listed !== undefined} onChange={() => tick(seenNow(p))} /> {p.name}
              {listed !== undefined && hasEnded(listed, p) ? (
                <span className="muted"> (changed since it was listed: untick and tick it to list it again)</span>
              ) : null}
            </label>
          );
        })}
        {others.map((l) => (
          <label key={l.id}>
            <input type="checkbox" checked={pipelines.some((p) => p.id === l.id)} onChange={() => tick(l)} /> Listed
            pipeline: <code>{l.repository_url}</code>
          </label>
        ))}
        {pool.serves_repositories.map((id) => (
          <label key={id}>
            <input
              type="checkbox"
              checked={repositories.includes(id)}
              onChange={() => setRepositories(toggled(repositories, id))}
            />{" "}
            Listed repository: <code>{id}</code>
          </label>
        ))}
        {read.value.next_cursor === undefined || read.value.next_cursor === null ? null : (
          <p className="muted">Only the first {mostListed} pipelines are listed here. The CLI and the API take any.</p>
        )}
        {nothing && pool.limited ? (
          <label>
            <input type="checkbox" checked={open} onChange={() => setOpen(!open)} /> Open the pool again to any pipeline
            that chooses it as its own
          </label>
        ) : null}
      </fieldset>
      <fieldset className="repo-pick">
        <legend>Started by (none ticked: anything)</legend>
        {starts.map((s) => (
          <label key={s.value}>
            <input
              type="checkbox"
              checked={events.includes(s.value)}
              onChange={() => setEvents(toggled(events, s.value))}
            />{" "}
            {s.label}
          </label>
        ))}
      </fieldset>
      <p className="hint">You may be asked for your passkey first.</p>
      <div className="actions">
        <Button kind="primary" onClick={save} busy={action.busy}>
          Save what the pool serves
        </Button>
      </div>
      {action.error === null ? null : (
        <FocusHere>
          <Failure error={action.error} />
        </FocusHere>
      )}
    </>
  );
}

function summary(pool: Pool): string {
  const listed = pool.serves_pipelines.length + pool.serves_repositories.length;
  const whose = !pool.limited
    ? "It takes the work of the pipelines that chose it as their own pool. No pipeline file can send a step here from elsewhere."
    : `It takes the work of the ${listed} listed here and of no other, and their files can send steps to it.`;
  const what = pool.serves_events.length === 0 ? "" : ` Only work started by: ${pool.serves_events.join(", ")}.`;
  return `${whose}${what}`;
}

/** Serves says whose work a pool takes, and lets a person who manages Stations change it. */
export function Serves({
  slug,
  pool,
  manage,
  onSaved,
}: {
  readonly slug: string;
  readonly pool: Pool;
  readonly manage: boolean;
  readonly onSaved: () => void;
}) {
  const [open, setOpen] = useState(false);
  return (
    <Card title={`What ${pool.name} serves`}>
      <p className="muted">{summary(pool)}</p>
      {manage && !open ? (
        <div className="actions">
          <Button onClick={() => setOpen(true)}>Change what it serves</Button>
        </div>
      ) : null}
      {open ? <Choices slug={slug} pool={pool} onSaved={onSaved} /> : null}
    </Card>
  );
}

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
  { value: "manual", label: "A person, the API or a repeat" },
] as const;

/** The first pipelines of the Organization, to choose from by name. */
const mostListed = 100;

function toggled(set: readonly string[], value: string): readonly string[] {
  return set.includes(value) ? set.filter((v) => v !== value) : [...set, value];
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
  const [serves, setServes] = useState<readonly string[]>(pool.serves);
  const [events, setEvents] = useState<readonly string[]>(pool.serves_events);
  const action = useAction();
  if (read.state === "loading") {
    return <Loading what="the pipelines" />;
  }
  if (read.state === "failed") {
    return <Failure error={read.error} />;
  }
  const known = read.value.items;
  // What is listed and not on this page of pipelines, such as a repository listed over the API, stays listed unless it is taken out.
  const others = pool.serves.filter((id) => !known.some((p) => p.id === id));
  const save = () =>
    void action.run(async (signal) => {
      await memberCall(
        "setStationPoolServes",
        {
          path: { organization: slug, pool: pool.id },
          headers: csrf,
          body: { serves: [...serves], serves_events: [...events] },
        },
        signal,
      );
      onSaved();
    });
  return (
    <>
      <fieldset className="repo-pick">
        <legend>Pipelines it takes work of</legend>
        {known.length === 0 ? <p className="muted">There is no pipeline yet.</p> : null}
        {known.map((p) => (
          <label key={p.id}>
            <input type="checkbox" checked={serves.includes(p.id)} onChange={() => setServes(toggled(serves, p.id))} />{" "}
            {p.name}
          </label>
        ))}
        {others.map((id) => (
          <label key={id}>
            <input type="checkbox" checked={serves.includes(id)} onChange={() => setServes(toggled(serves, id))} />{" "}
            Listed by its id: <code>{id}</code>
          </label>
        ))}
        {read.value.next_cursor === undefined || read.value.next_cursor === null ? null : (
          <p className="muted">Only the first {mostListed} pipelines are listed here. The CLI and the API take any.</p>
        )}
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
  const whose =
    pool.serves.length === 0
      ? "It takes the work of the pipelines that chose it as their own pool. No pipeline file can send a step here from elsewhere."
      : `It takes the work of the ${pool.serves.length} listed here and of no other, and their files can send steps to it.`;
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

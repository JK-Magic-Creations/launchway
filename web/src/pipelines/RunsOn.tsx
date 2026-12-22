import { useCallback } from "react";
import { memberCall } from "../access/operatorCall.ts";
import { memberSession } from "../access/memberSession.ts";
import { useRead } from "../app/useRead.ts";
import { SelectField } from "../kit/SelectField.tsx";
import type { Station } from "./outline.ts";

/** The pools of Stations and the labels the Stations of the chosen one declare. A person who may not list them sees what the file says. */
async function offered(slug: string, pool: string, signal: AbortSignal) {
  const path = { organization: slug };
  const pools = await memberCall("listStationPools", { path, query: { limit: 100 } }, signal);
  const chosen = pools.data.items.find((p) => p.name === pool);
  const stations =
    chosen === undefined
      ? []
      : (await memberCall("listStations", { path: { ...path, pool: chosen.id }, query: { limit: 100 } }, signal)).data
          .items;
  return {
    pools: pools.data.items.map((p) => p.name),
    labels: stations.filter((s) => s.revoked_at === undefined).flatMap((s) => s.labels),
  };
}

function Choose({
  slug,
  station,
  onChange,
}: {
  readonly slug: string;
  readonly station: Station;
  readonly onChange: (next: Station) => void;
}) {
  const read = useRead(useCallback((signal: AbortSignal) => offered(slug, station.pool, signal), [slug, station.pool]));
  const known = read.state === "done" ? read.value : { pools: [], labels: [] };
  const pools = [...new Set([...known.pools, ...(station.pool === "" ? [] : [station.pool])])];
  const labels = [...new Set([...known.labels, ...station.labels])].sort();
  return (
    <fieldset className="repo-pick">
      <legend>Where it runs</legend>
      <SelectField
        label="Pool of Stations"
        value={station.pool}
        onChange={(pool) => onChange({ pool, labels: station.labels })}
        choices={[{ value: "", label: "As the file says" }, ...pools.map((p) => ({ value: p, label: p }))]}
        {...(read.state === "failed" ? { hint: "The pools could not be read." } : {})}
      />
      {labels.length === 0 ? (
        <p className="hint">
          {station.pool === ""
            ? "Choose a pool to see the labels of its Stations."
            : "No Station of this pool has a label."}
        </p>
      ) : (
        <>
          <p className="hint">Only a Station with every label ticked here takes the step.</p>
          {labels.map((l) => (
            <label key={l}>
              <input
                type="checkbox"
                checked={station.labels.includes(l)}
                onChange={() =>
                  onChange({
                    pool: station.pool,
                    labels: station.labels.includes(l)
                      ? station.labels.filter((x) => x !== l)
                      : [...station.labels, l],
                  })
                }
              />{" "}
              {l}
            </label>
          ))}
        </>
      )}
    </fieldset>
  );
}

/** RunsOn chooses the pool and labels of a step from those that exist. */
export function RunsOn({
  station,
  onChange,
}: {
  readonly station: Station;
  readonly onChange: (next: Station) => void;
}) {
  const session = memberSession.useSession();
  return session.state === "signed-in" ? (
    <Choose slug={session.me.organization.slug} station={station} onChange={onChange} />
  ) : null;
}

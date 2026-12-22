import { Listed, Name } from "./Name.tsx";
import type { PullChanges } from "./pulls.ts";

export function Owners({ owners }: { readonly owners: PullChanges["owners"] }) {
  if (!owners.present) {
    return null;
  }
  return (
    <section aria-label="Owners of what changed">
      {owners.all.length === 0 ? (
        <p className="muted">No line of {owners.file} names an owner of these files.</p>
      ) : (
        <p>
          Owners of what changed:{" "}
          <Listed>
            {owners.all.map((o) => (
              <Name key={o}>{o}</Name>
            ))}
          </Listed>
        </p>
      )}
      {owners.complete ? null : <p role="note">This list is not complete. {owners.reason}</p>}
      {owners.problems.map((p) => (
        <p role="note" key={`${p.line} ${p.message}`}>
          {owners.file}
          {p.line === 0 ? "" : `, line ${p.line}`}: {p.message}
        </p>
      ))}
    </section>
  );
}

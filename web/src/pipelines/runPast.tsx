// What a run says of its history: who canceled it and why, which run it repeats, which repeat it, which newer run took its
// place, and why a repeat is given no secret.
import { Link } from "../kit/Link.tsx";
import { Time } from "../kit/Time.tsx";
import { Listed, Name } from "../repositories/Name.tsx";
import { runAddress } from "./addresses.ts";
import type { Flight } from "./reads.ts";
import { cancelCause, who, withheldWords } from "./words.ts";

type Ref = NonNullable<Flight["rerun_of"]>;

function RunLink({ pipeline, run }: { readonly pipeline: string; readonly run: Ref }) {
  return <Link to={runAddress(pipeline, run.number, run.id)}>Run {run.number}</Link>;
}

/** The facts of a run's history, among its other facts. */
export function pastFacts(flight: Flight, pipeline: string, me: string | null) {
  const link = (run: Ref) => <RunLink pipeline={pipeline} run={run} />;
  return [
    ...(flight.rerun_of === undefined ? [] : [{ name: "Repeats", value: link(flight.rerun_of) }]),
    ...(flight.reruns === undefined || flight.reruns.length === 0
      ? []
      : [
          {
            name: "Run again as",
            value: (
              <Listed>
                {flight.reruns.map((r) => (
                  <RunLink key={r.id} pipeline={pipeline} run={r} />
                ))}
              </Listed>
            ),
          },
        ]),
    ...(flight.replaced_by === undefined ? [] : [{ name: "Replaced by", value: link(flight.replaced_by) }]),
    ...(flight.canceled_by === undefined
      ? []
      : [
          {
            name: "Canceled by",
            value: (
              <>
                {who(flight.canceled_by, me)}
                {flight.cancel_requested_at === undefined ? null : (
                  <>
                    {" "}
                    <Time at={flight.cancel_requested_at} relative={true} />
                  </>
                )}
              </>
            ),
          },
        ]),
    ...(flight.cancel_cause === undefined ? [] : [{ name: "Why canceled", value: cancelCause(flight.cancel_cause) }]),
    // The words of the person who canceled it: shown as text, never drawn as anything else.
    ...(flight.cancel_reason === undefined
      ? []
      : [{ name: "Their reason", value: <Name>{flight.cancel_reason}</Name> }]),
  ];
}

export function PastNotes({ flight }: { readonly flight: Flight }) {
  return (
    <>
      {flight.cancel_requested && flight.canceled_by === undefined ? <p>A cancel was asked for.</p> : null}
      {flight.secrets_withheld === undefined ? null : (
        <p role="note">No step of this repeat is given a secret: {withheldWords(flight.secrets_withheld)}.</p>
      )}
    </>
  );
}

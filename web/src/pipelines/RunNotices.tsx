// What a run says when a Station does not answer, and the way out when its machine is gone. Loaded when that is so.
import { useState } from "react";
import { Failure } from "../access/Failure.tsx";
import { useAction } from "../app/useAction.ts";
import { Button } from "../kit/Button.tsx";
import { Dialog } from "../kit/Dialog.tsx";
import { Time } from "../kit/Time.tsx";
import { Name } from "../repositories/Name.tsx";
import type { Flight, FlightStep, PipelineSource } from "./reads.ts";

function Silent({ step }: { readonly step: FlightStep }) {
  const { station_silent_since: since, may_run_until: until } = step;
  // A time that has passed is no longer news: the Station ends the step by its own clock then.
  const still = until !== undefined && Date.parse(until) > Date.now() ? until : null;
  if (since === undefined && still === null) {
    return null;
  }
  return (
    <p role="note">
      <Name>{step.step}</Name>:{" "}
      {since === undefined ? (
        "its Station"
      ) : (
        <>
          the Station has not answered since <Time at={since} />
        </>
      )}
      {still === null ? (
        "."
      ) : (
        <>
          {since === undefined ? "" : " and"} may still run this step until <Time at={still} />.
        </>
      )}
    </p>
  );
}

/** ForceDialog ends a canceled run that a Station keeps open by not answering, after saying what that leaves behind. */
function ForceDialog({
  source,
  flight,
  onDone,
  onClose,
}: {
  readonly source: PipelineSource;
  readonly flight: Flight;
  readonly onDone: () => void;
  readonly onClose: () => void;
}) {
  const [key] = useState(() => crypto.randomUUID());
  const action = useAction();
  const send = () =>
    action.run(async (signal) => {
      await source.cancel(flight.id, "", key, signal, true);
      onDone();
    });
  return (
    <Dialog title={`End run ${flight.number} without its Station?`} onClose={onClose}>
      <p>
        The step may still be running on a machine nobody can reach, until the time shown for it. Do this only when you
        know that machine is gone: a run you start anew does not wait, and may run beside it. Who forced it is recorded.
      </p>
      {action.error === null ? null : <Failure error={action.error} />}
      <div className="actions foot">
        <Button kind="danger" busy={action.busy} onClick={send}>
          End the run now
        </Button>
        <Button onClick={onClose}>Keep waiting</Button>
      </div>
    </Dialog>
  );
}

/** StopCleanUp stops the steps that run always of a run that was canceled: a second cancel. */
function StopCleanUp({
  source,
  flight,
  onDone,
}: {
  readonly source: PipelineSource;
  readonly flight: Flight;
  readonly onDone: () => void;
}) {
  const [key] = useState(() => crypto.randomUUID());
  const action = useAction();
  const send = () =>
    action.run(async (signal) => {
      await source.cancel(flight.id, "", key, signal);
      onDone();
    });
  return (
    <>
      {action.error === null ? null : <Failure error={action.error} />}
      <div className="actions">
        <Button kind="danger" busy={action.busy} onClick={send}>
          Stop the clean-up too
        </Button>
      </div>
    </>
  );
}

export function RunNotices({
  source,
  flight,
  steps,
  mayStop,
  onForced,
}: {
  readonly source: PipelineSource;
  readonly flight: Flight;
  readonly steps: readonly FlightStep[];
  readonly mayStop: boolean;
  readonly onForced: () => void;
}) {
  const [asking, setAsking] = useState(false);
  const force = mayStop && flight.stopping === true && steps.some((s) => s.station_silent_since !== undefined);
  return (
    <>
      {steps.map((s) => (
        <Silent key={s.step} step={s} />
      ))}
      {mayStop && flight.clean_up !== undefined ? (
        <StopCleanUp source={source} flight={flight} onDone={onForced} />
      ) : null}
      {force ? (
        <div className="actions">
          <Button kind="danger" onClick={() => setAsking(true)}>
            End it without the Station…
          </Button>
        </div>
      ) : null}
      {asking && force ? (
        <ForceDialog
          source={source}
          flight={flight}
          onClose={() => setAsking(false)}
          onDone={() => {
            setAsking(false);
            onForced();
          }}
        />
      ) : null}
    </>
  );
}

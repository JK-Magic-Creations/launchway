// What a person may do to a run: cancel one that is open, and run one that ended again, whole, from what failed, or from a step.
// This is loaded when it is first asked for.
import { useCallback, useState } from "react";
import { Failure } from "../access/Failure.tsx";
import { settled } from "../api/http.ts";
import { useAction } from "../app/useAction.ts";
import { useRead } from "../app/useRead.ts";
import { Button } from "../kit/Button.tsx";
import { Dialog } from "../kit/Dialog.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Stack } from "../kit/layout.tsx";
import { SelectField } from "../kit/SelectField.tsx";
import { TextField } from "../kit/TextField.tsx";
import { Listed, Name } from "../repositories/Name.tsx";
import type { Flight, FlightStep, PipelineSource, Repeat } from "./reads.ts";
import { withheldWords } from "./words.ts";

/** One key for one thing asked: kept until the server says yes or no, so that a press after no answer does it once. */
function useOnce() {
  const [key, setKey] = useState(() => crypto.randomUUID());
  return async <T,>(send: (key: string) => Promise<T>): Promise<T> => {
    try {
      return await send(key);
    } catch (err) {
      if (settled(err)) {
        setKey(crypto.randomUUID());
      }
      throw err;
    }
  };
}

/** CancelDialog asks before a run is canceled, and why, in words the run keeps. */
export function CancelDialog({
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
  const [reason, setReason] = useState("");
  const action = useAction();
  const once = useOnce();
  const send = () =>
    action.run(async (signal) => {
      await once((key) => source.cancel(flight.id, reason.trim(), key, signal));
      onDone();
    });
  return (
    <Dialog title={`Cancel run ${flight.number}?`} onClose={onClose}>
      <Stack>
        <p>
          Steps that wait end at once. A running step is asked to stop, and ended if it has not after 10 seconds. What
          ran keeps its log.
        </p>
        <TextField
          label="Why (optional)"
          hint="Kept with the run, for the people who read it."
          value={reason}
          onChange={setReason}
          maxLength={200}
        />
        {action.error === null ? null : <Failure error={action.error} />}
        <div className="actions foot">
          <Button kind="danger" busy={action.busy} onClick={send}>
            Cancel the run
          </Button>
          <Button onClick={onClose}>Keep it running</Button>
        </div>
      </Stack>
    </Dialog>
  );
}

type What = "all" | "failed" | "from";

const choiceWords: Readonly<Record<What, string>> = {
  all: "Every step",
  failed: "The steps that failed or were canceled",
  from: "From one step: it and every step that needs it",
};

function Names({ names }: { readonly names: readonly string[] }) {
  return (
    <Listed>
      {names.map((n) => (
        <Name key={n}>{n}</Name>
      ))}
    </Listed>
  );
}

/** Plan says what a repeat would run and what it would take over, as the server answers, and starts it. */
function Plan({
  source,
  flight,
  repeat,
  onStarted,
  onClose,
}: {
  readonly source: PipelineSource;
  readonly flight: Flight;
  readonly repeat: Repeat;
  readonly onStarted: (made: Flight) => void;
  readonly onClose: () => void;
}) {
  const read = useRead(
    useCallback((signal: AbortSignal) => source.plan(flight.id, repeat, signal), [source, flight.id, repeat]),
  );
  const action = useAction();
  const once = useOnce();
  const send = () =>
    action.run(async (signal) => {
      onStarted(await once((key) => source.rerun(flight.id, repeat, key, signal)));
    });
  const plan = read.state === "done" ? read.value : null;
  return (
    <>
      {read.state === "loading" ? <Loading what="what would run" /> : null}
      {read.state === "failed" ? <Failure error={read.error} /> : null}
      {plan === null ? null : (
        <section aria-label="What would run">
          {plan.reads_definition ? (
            <p>This run ended before it had steps: the pipeline file is read again, at the same commit.</p>
          ) : (
            <p>
              Runs <Names names={plan.runs} />.
            </p>
          )}
          {plan.taken.length === 0 ? null : (
            <p>
              Taken over as they ended, with their logs and files: <Names names={plan.taken.map((t) => t.step)} />.
            </p>
          )}
          {(plan.notes ?? []).map((n) => (
            <p role="note" key={n}>
              <Name>{n}</Name>
            </p>
          ))}
          {plan.secrets_withheld === undefined ? null : (
            <p role="note">No step would be given a secret: {withheldWords(plan.secrets_withheld)}.</p>
          )}
        </section>
      )}
      {action.error === null ? null : <Failure error={action.error} />}
      <div className="actions foot">
        <Button kind="primary" busy={action.busy} disabled={plan === null} onClick={send}>
          Run again
        </Button>
        <Button onClick={onClose}>Not now</Button>
      </div>
    </>
  );
}

/** RepeatDialog runs a run that ended again, at its own commit: every step, those that did not pass, or from one step. */
export function RepeatDialog({
  source,
  flight,
  steps,
  from,
  onStarted,
  onClose,
}: {
  readonly source: PipelineSource;
  readonly flight: Flight;
  /** The newest try of each step of the run. */
  readonly steps: readonly FlightStep[];
  /** The step it was asked from, when it was asked from one. */
  readonly from: string | null;
  readonly onStarted: (made: Flight) => void;
  readonly onClose: () => void;
}) {
  const failed = steps.some((s) => s.status === "failed" || s.status === "canceled");
  const offered: readonly What[] = [
    "all",
    ...(failed ? (["failed"] as const) : []),
    ...(steps.length > 1 ? (["from"] as const) : []),
  ];
  const [what, setWhat] = useState<What>(from !== null && steps.length > 1 ? "from" : failed ? "failed" : "all");
  const [step, setStep] = useState(from ?? steps[0]?.step ?? "");
  // The choice is one value, so that what would run is read again only when it changes.
  const chosen = what === "from" ? `from ${step}` : what;
  const [held, setHeld] = useState<{ readonly chosen: string; readonly repeat: Repeat } | null>(null);
  const repeat = what === "failed" ? { failed: true } : what === "from" ? { steps: [step] } : {};
  if (held?.chosen !== chosen) {
    setHeld({ chosen, repeat });
  }
  return (
    <Dialog title={`Run ${flight.number} again`} onClose={onClose}>
      <Stack>
        <p>A new run of the same commit, with the next number. This one stays as it is.</p>
        <SelectField<What>
          label="What to run"
          value={what}
          onChange={setWhat}
          choices={offered.map((value) => ({ value, label: choiceWords[value] }))}
        />
        {what === "from" ? (
          <SelectField
            label="Step"
            value={step}
            onChange={setStep}
            choices={steps.map((s) => ({ value: s.step, label: s.step }))}
          />
        ) : null}
        {held === null ? null : (
          <Plan
            key={held.chosen}
            source={source}
            flight={flight}
            repeat={held.repeat}
            onStarted={onStarted}
            onClose={onClose}
          />
        )}
      </Stack>
    </Dialog>
  );
}

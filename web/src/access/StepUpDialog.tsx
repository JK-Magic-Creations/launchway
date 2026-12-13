import { useEffect, useRef, useState } from "react";
import { Button } from "../kit/Button.tsx";
import { Dialog } from "../kit/Dialog.tsx";
import type { Step } from "../webauthn/ceremony.ts";
import { PasskeyError, passkeysAvailable } from "../webauthn/passkeys.ts";
import { stepUpOperator } from "./ceremony.ts";
import { Failure } from "./Failure.tsx";
import { CeremonyProgress } from "./progress.tsx";
import { recheckSession, useSession } from "./session.ts";
import { settleStepUp, useStepUpAsked } from "./stepUp.ts";

function Ask() {
  const [step, setStep] = useState<Step | null>(null);
  const [error, setError] = useState<unknown>(null);
  const stop = useRef<AbortController | null>(null);
  useEffect(() => () => stop.current?.abort(), []);

  const confirm = () => {
    const controller = new AbortController();
    stop.current = controller;
    setError(null);
    stepUpOperator(setStep, controller.signal).then(
      () => {
        settleStepUp(true);
        // The session's time of the last passkey changed: what shows it is read again.
        void recheckSession();
      },
      (err: unknown) => {
        if (!controller.signal.aborted) {
          setStep(null);
          setError(err);
        }
      },
    );
  };
  const cancel = () => {
    stop.current?.abort();
    settleStepUp(false);
  };

  return (
    <Dialog title="Confirm it is you" onClose={cancel}>
      <p>
        This change needs your passkey again, because it was last used more than five minutes ago. Nothing changes until
        you confirm.
      </p>
      <CeremonyProgress step={step} done={null} />
      {error === null ? null : <Failure error={error} />}
      <div className="actions">
        {passkeysAvailable() ? (
          <Button kind="primary" onClick={confirm} busy={step !== null}>
            Use your passkey
          </Button>
        ) : (
          <Failure error={new PasskeyError("unsupported")} />
        )}
        <Button onClick={cancel}>Cancel</Button>
      </div>
    </Dialog>
  );
}

/** StepUpDialog asks the operator to use their passkey again whenever an operation answered that it needs a recent one. A
 * session that ends meanwhile declines it, so the waiting request ends too and the frame can send the browser to sign in. */
export function StepUpDialog() {
  const asked = useStepUpAsked();
  const session = useSession();
  const ended = session.state === "signed-out";
  useEffect(() => {
    if (asked && ended) {
      settleStepUp(false);
    }
  }, [asked, ended]);
  return asked && !ended ? <Ask /> : null;
}

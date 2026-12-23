import { useEffect, useRef, useState } from "react";
import type { Who } from "../app/define.ts";
import { Button } from "../kit/Button.tsx";
import { Dialog } from "../kit/Dialog.tsx";
import { navigate } from "../kit/Link.tsx";
import type { Step } from "../webauthn/ceremony.ts";
import { PasskeyError, passkeysAvailable } from "../webauthn/passkeys.ts";
import { stepUpMember, stepUpOperator } from "./ceremony.ts";
import { Failure } from "./Failure.tsx";
import { memberSession } from "./memberSession.ts";
import { ProviderStepUp } from "./ProviderStepUp.tsx";
import { CeremonyProgress } from "./progress.tsx";
import { operatorSession } from "./session.ts";
import { settleStepUp, usePasskeyOnly, useStepUpFor } from "./stepUp.ts";

/** How long the server takes a proof for a change, less a little for the way there. */
const proofLife = 4.5 * 60_000;

const ceremonyOf: Readonly<Record<Who, (step: (s: Step) => void, signal?: AbortSignal) => Promise<void>>> = {
  operator: stepUpOperator,
  member: stepUpMember,
};

const sessionOf = { operator: operatorSession, member: memberSession } as const;

function Ask({ who }: { readonly who: Who }) {
  const [step, setStep] = useState<Step | null>(null);
  const [error, setError] = useState<unknown>(null);
  const member = memberSession.useSession();
  const person = who === "member" && member.state === "signed-in" ? member.me : null;
  const byProvider = person?.proved_by === "provider";
  const withoutPasskey = person?.passkeys === 0;
  const passkeyOnly = usePasskeyOnly();
  const stop = useRef<AbortController | null>(null);
  useEffect(() => () => stop.current?.abort(), []);

  const confirm = () => {
    const controller = new AbortController();
    stop.current = controller;
    setError(null);
    ceremonyOf[who](setStep, controller.signal).then(
      () => {
        settleStepUp(true);
        // The session's time of the last passkey changed: what shows it is read again.
        void sessionOf[who].recheck();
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

  if (withoutPasskey && passkeyOnly !== null) {
    const toAccount = () => {
      cancel();
      navigate("/account");
    };
    return (
      <Dialog title="Add a passkey first" onClose={cancel}>
        <p>{passkeyOnly}</p>
        <p>
          Nothing was changed. Add a passkey under your account, then make the change again. If your account does not
          let you add one, ask the operator for a recovery code.
        </p>
        <div className="actions">
          <Button kind="primary" onClick={toAccount}>
            Go to your account
          </Button>
          <Button onClick={cancel}>Cancel</Button>
        </div>
      </Dialog>
    );
  }
  if (withoutPasskey) {
    return (
      <Dialog title="Confirm it is you" onClose={cancel}>
        {byProvider && Date.now() - Date.parse(person?.authenticated_at ?? "") < proofLife ? (
          <p>
            This change needs a passkey, and you have none. Your provider confirmed you just now, but it speaks for one
            Organization and you belong to more. Ask the operator for a recovery code, which registers your first
            passkey.
          </p>
        ) : (
          <ProviderStepUp />
        )}
        <div className="actions">
          <Button onClick={cancel}>Cancel</Button>
        </div>
      </Dialog>
    );
  }
  return (
    <Dialog title="Confirm it is you" onClose={cancel}>
      <p>
        {byProvider
          ? "This change needs your passkey: a sign-in through an identity provider is not enough for it, or was more than five minutes ago."
          : "This change needs your passkey again, because it was last used more than five minutes ago."}{" "}
        Nothing changes until you confirm.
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

/** StepUpDialog asks for a passkey again whenever an operation answered that it needs a recent one: the operator's or the
 * signed-in person's, whoever made the call. A session that ends meanwhile declines it, so the waiting request ends too and the
 * frame can send the browser to sign in. */
export function StepUpDialog() {
  const who = useStepUpFor();
  const operator = operatorSession.useSession();
  const member = memberSession.useSession();
  const ended = (who === "member" ? member : operator).state === "signed-out";
  useEffect(() => {
    if (who !== null && ended) {
      settleStepUp(false);
    }
  }, [who, ended]);
  return who !== null && !ended ? <Ask who={who} /> : null;
}

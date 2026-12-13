import { useEffect, useRef, useState } from "react";
import { type Step, signInOperator } from "../access/ceremony.ts";
import { Failure, type Wording } from "../access/Failure.tsx";
import { CeremonyProgress } from "../access/progress.tsx";
import { returnPath } from "../access/returnPath.ts";
import { readSession, type Session, useSession } from "../access/session.ts";
import { usePath } from "../app/router.ts";
import { Button } from "../kit/Button.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { Link, navigate } from "../kit/Link.tsx";
import { PageHeader } from "../kit/PageHeader.tsx";
import { PasskeyError, passkeysAvailable } from "../webauthn/passkeys.ts";

const wording: Wording = {
  unauthenticated: {
    title: "That passkey was not accepted",
    advice:
      "Use a passkey registered for this installation's operator. If you have lost every one, use a code from the host below.",
  },
  rate_limited: {
    title: "Too many refused sign-ins from this address",
    advice: "The server is slowing them down. Wait, then try again.",
  },
};

const home = "/operator/account";

function Why({ session }: { readonly session: Session }) {
  if (session.state !== "signed-out" || session.why === "not_yet") {
    return null;
  }
  return (
    <p className="callout">
      {session.why === "ended"
        ? "Your session ended, so you were signed out. Sign in again to go back to the page you were on."
        : "You signed out."}
    </p>
  );
}

/** SignIn signs the installation's operator in with a passkey, and then goes back to the page that sent them here. */
export function SignIn() {
  usePath();
  const session = useSession();
  const next = returnPath(new URLSearchParams(window.location.search).get("next")) ?? home;
  const [step, setStep] = useState<Step | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [notKept, setNotKept] = useState(false);
  const stop = useRef<AbortController | null>(null);
  useEffect(() => () => stop.current?.abort(), []);

  const signIn = async () => {
    const controller = new AbortController();
    stop.current = controller;
    setError(null);
    setNotKept(false);
    try {
      await signInOperator(setStep, controller.signal);
      const s = await readSession(controller.signal);
      // Only a session the server names leaves this page: a browser that did not keep the cookie stays here and says so,
      // rather than going to a page that would send it straight back.
      if (s.state === "signed-in") {
        navigate(next, true);
      } else if (s.state === "signed-out") {
        setNotKept(true);
      }
    } catch (err) {
      if (!controller.signal.aborted) {
        setError(err);
      }
    } finally {
      setStep(null);
    }
  };

  const header = <PageHeader title="Sign in" lead="Sign in as this installation's operator, with your passkey." />;
  if (session.state === "signed-in" && step === null) {
    return (
      <>
        {header}
        <section className="section">
          <p>You are signed in as this installation's operator.</p>
          <p>
            <Link to={next}>Continue</Link>
          </p>
        </section>
      </>
    );
  }
  return (
    <>
      {header}
      <Why session={session} />
      <section className="section panel">
        <h2>Use your passkey</h2>
        <p>Your browser offers the passkeys it holds for this installation. No name or password is asked.</p>
        {passkeysAvailable() ? (
          <div className="actions">
            <Button kind="primary" onClick={() => void signIn()} busy={step !== null}>
              Sign in with a passkey
            </Button>
          </div>
        ) : (
          <Failure error={new PasskeyError("unsupported")} />
        )}
        <CeremonyProgress step={step} done={null} />
        {error === null ? null : <Failure error={error} wording={wording} />}
        {notKept ? (
          <div className="state error" role="alert">
            <h2>This browser did not keep the session</h2>
            <p>
              The passkey was accepted, but the browser did not keep the sign-in. Allow cookies for this site, then sign
              in again.
            </p>
          </div>
        ) : null}
        {session.state === "failed" && step === null && error === null ? <ErrorState error={session.error} /> : null}
      </section>
      <section className="section">
        <h2>First time here, or lost every passkey?</h2>
        <p>
          A one-time code printed on the server's host registers the first passkey, or replaces lost ones.{" "}
          <Link to="/setup">Use a code from the host</Link>
        </p>
      </section>
    </>
  );
}

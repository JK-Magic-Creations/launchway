import { type FormEvent, useEffect, useRef, useState } from "react";
import { type Step, setUpOperator } from "../access/ceremony.ts";
import { Failure, type Wording } from "../access/Failure.tsx";
import { CeremonyProgress } from "../access/progress.tsx";
import { readSession, useSession } from "../access/session.ts";
import { Button } from "../kit/Button.tsx";
import { Link, navigate } from "../kit/Link.tsx";
import { PageHeader } from "../kit/PageHeader.tsx";
import { TextField } from "../kit/TextField.tsx";
import { PasskeyError, passkeysAvailable } from "../webauthn/passkeys.ts";

/** The longest code the contract takes. */
const longest = 80;

/** What each refusal means, by the step it came at: the code is checked when the registration starts, the passkey when it
 * finishes. */
const wordingAt: Readonly<Record<"starting" | "finishing", Wording>> = {
  starting: {
    unauthenticated: {
      title: "The code was not accepted",
      advice:
        "It may be mistyped, used already, replaced by a newer code, or more than ten minutes old. Check it, or print a new one on the host.",
    },
    rate_limited: {
      title: "Tries from this address are being slowed",
      advice:
        "After five tries the server takes one every ten seconds from the same address. The code still works: wait, then try again.",
    },
  },
  finishing: {
    unauthenticated: {
      title: "The registration was not accepted",
      advice:
        "It took longer than five minutes, or the code was used meanwhile. Enter the code again, or print a new one on the host.",
    },
    conflict: {
      title: "This passkey is registered already",
      advice: "Use another authenticator, or sign in with this one.",
    },
    rate_limited: {
      title: "Too many refused steps from this address",
      advice: "The server is slowing them down. Wait, then try again.",
    },
  },
};

function Commands() {
  return (
    <ol className="steps">
      <li>
        On the server's host, print a code: <code>server setup-code</code> for the first operator, or{" "}
        <code>server recovery-code -operator ID -reason "…"</code> when every passkey is lost. Use the same database,
        keyring and origin flags the server runs with. A code works once, for ten minutes.
      </li>
      <li>Paste it below. It is sent to the server once and kept nowhere.</li>
      <li>Register a passkey when your browser asks: on this device, a phone or a security key.</li>
    </ol>
  );
}

/** Setup registers the operator's passkey with a one-time code the host printed: the installation's first, or one that
 * replaces lost ones. It ends signed in. */
export function Setup() {
  const session = useSession();
  const [code, setCode] = useState("");
  const [missing, setMissing] = useState(false);
  const [notKept, setNotKept] = useState(false);
  const [step, setStep] = useState<Step | null>(null);
  const [failure, setFailure] = useState<{ readonly error: unknown; readonly at: Step } | null>(null);
  const stop = useRef<AbortController | null>(null);
  const reached = useRef<Step>("starting");
  useEffect(() => () => stop.current?.abort(), []);

  const onStep = (s: Step) => {
    reached.current = s;
    setStep(s);
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const typed = code.trim();
    setFailure(null);
    setNotKept(false);
    if (typed === "") {
      setMissing(true);
      return;
    }
    setMissing(false);
    const controller = new AbortController();
    stop.current = controller;
    try {
      await setUpOperator(typed, onStep, controller.signal);
      setCode("");
      const s = await readSession(controller.signal);
      if (s.state === "signed-in") {
        navigate("/operator/account", true);
      } else if (s.state === "signed-out") {
        setNotKept(true);
      }
    } catch (err) {
      if (!controller.signal.aborted) {
        setFailure({ error: err, at: reached.current });
      }
    } finally {
      setStep(null);
    }
  };

  const header = (
    <PageHeader
      title="Set up with a host code"
      lead="The operator runs this installation: they create its Organizations and look after the server, and belong to none of them. You become the operator by registering a passkey with a one-time code printed on the server's host."
    />
  );
  if (session.state === "signed-in" && step === null) {
    return (
      <>
        {header}
        <section className="section">
          <p>
            You are signed in as the operator. A host code is needed only for the first passkey, or after losing every
            passkey. To add another passkey, go to <Link to="/operator/account">your account</Link>.
          </p>
        </section>
      </>
    );
  }
  const wording = failure !== null && failure.at !== "waiting" ? wordingAt[failure.at] : undefined;
  return (
    <>
      {header}
      <section className="section">
        <h2>How it works</h2>
        <Commands />
      </section>
      <section className="section panel">
        {passkeysAvailable() ? (
          <form onSubmit={(e) => void submit(e)} noValidate={true}>
            <TextField
              label="Code from the host"
              hint="It starts with lwc_. Dashes, spaces and capital letters do not matter."
              value={code}
              onChange={setCode}
              maxLength={longest}
              secret={true}
              {...(missing ? { error: "Enter the code the host printed." } : {})}
            />
            <div className="actions">
              <Button kind="primary" submit={true} busy={step !== null}>
                Register a passkey
              </Button>
            </div>
          </form>
        ) : (
          <Failure error={new PasskeyError("unsupported")} />
        )}
        <CeremonyProgress step={step} done={null} />
        {failure === null ? null : <Failure error={failure.error} {...(wording === undefined ? {} : { wording })} />}
        {notKept ? (
          <div className="state error" role="alert">
            <h2>This browser did not keep the session</h2>
            <p>
              The passkey is registered, but the browser did not keep the sign-in. Allow cookies for this site, then{" "}
              <Link to="/sign-in">sign in</Link> with the passkey.
            </p>
          </div>
        ) : null}
      </section>
      <p>
        Already have a passkey? <Link to="/sign-in">Sign in</Link>
      </p>
    </>
  );
}

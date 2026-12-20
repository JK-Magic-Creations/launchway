import { type FormEvent, useEffect, useRef, useState } from "react";
import { setUpOperator } from "../access/ceremony.ts";
import { Failure, type Wording } from "../access/Failure.tsx";
import { operatorCall } from "../access/operatorCall.ts";
import { CeremonyProgress } from "../access/progress.tsx";
import { readSession, useSession } from "../access/session.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { Button } from "../kit/Button.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link, navigate } from "../kit/Link.tsx";
import { Page } from "../kit/layout.tsx";
import { type Secret, SecretField } from "../kit/SecretField.tsx";
import type { Step } from "../webauthn/ceremony.ts";
import { PasskeyError, passkeysAvailable } from "../webauthn/passkeys.ts";
import { CreateForm, Handover } from "./operator/NewOrganization.tsx";

/** The longest code the contract takes. */
const longest = 80;

/** What each refusal means, by the step it came at: the code is checked when the registration starts, the passkey when it
 * finishes. */
const wordingAt: Readonly<Record<"starting" | "finishing", Wording>> = {
  starting: {
    unauthenticated: {
      title: "The code was not accepted",
      advice:
        "It may be mistyped, used already, replaced by a newer code, or more than ten minutes old. Check it, or print a new one on the server's host.",
    },
    rate_limited: {
      title: "Tries from this address are being slowed",
      advice:
        "After five tries the server takes one every ten seconds from the same address. Waiting does not void the code: wait, then try again.",
    },
  },
  finishing: {
    unauthenticated: {
      title: "The registration was not accepted",
      advice:
        "It took longer than five minutes, or the code was used meanwhile. Enter the code again, or print a new one on the server's host.",
    },
    conflict: {
      title: "This passkey is registered already",
      advice: "Use another device or security key, or sign in with this one.",
    },
    rate_limited: {
      title: "Too many refused steps from this address",
      advice: "The server is slowing them down. Wait, then try again.",
    },
  },
};

function WhereFrom() {
  return (
    <details className="disclosure">
      <summary>Where do I get a code?</summary>
      <p>
        The operator runs this installation and belongs to no Organization. The first one gets in with a code printed on
        the server's host, by someone who can run commands there:
      </p>
      <pre className="command">
        <code>server setup-code</code>
      </pre>
      <p>
        Run it with the same flags the server runs with. It prints one line that starts with <code>lwc_</code>. The code
        works once, for ten minutes. Paste it here, then register a passkey on this device, a phone or a security key.
      </p>
    </details>
  );
}

function Lost() {
  return (
    <details className="disclosure">
      <summary>Lost every passkey?</summary>
      <p>Someone who can run commands on the server's host prints a recovery code for you:</p>
      <pre className="command">
        <code>server recovery-code -operator ID -reason "lost every passkey"</code>
      </pre>
      <p>
        Paste it in the same box. Every passkey you had is removed and every session ends, so a lost passkey signs in no
        more. Add a second passkey afterwards.
      </p>
    </details>
  );
}

/** firstRun says whether the installation has no Organization yet, which is when the operator who just set it up is guided on to
 * its first one. A failure to ask says nothing about it: the operator goes on to their account, and creates one from there. */
async function firstRun(signal: AbortSignal): Promise<boolean> {
  try {
    return (await operatorCall("listOrganizations", { query: { limit: 1 } }, signal)).data.items.length === 0;
  } catch (err) {
    if (signal.aborted) {
      throw err;
    }
    return false;
  }
}

/** FirstOrganization is the second half of the first run: the operator creates the installation's first Organization and hands
 * it to its first Owner, who may be themself, with a second passkey that is a person's and not the operator's. */
function FirstOrganization() {
  const [created, setCreated] = useState<Schemas["CreatedOrganization"] | null>(null);
  return (
    <div className="auth guided">
      <div className="auth-head">
        <Icon name="logo" large={true} />
        <Page
          title="Create the first Organization"
          lead="Your operator passkey is registered and you are signed in. Next, the first Organization: where a team's work lives."
        />
      </div>
      <p className="muted">
        As the operator you run the installation and stay outside its Organizations. Its first Owner, you or someone
        else, runs it from the inside with a passkey of their own.
      </p>
      {created === null ? <CreateForm onCreated={setCreated} /> : <Handover created={created} />}
      <p className="auth-foot">
        {created === null ? "Not now? " : "Done here? "}
        <Link to="/operator/account">Go to your account</Link>
      </p>
    </div>
  );
}

/** Setup registers the operator's passkey with a one-time code the host printed: the installation's first, or one that
 * replaces lost ones. It ends signed in, and on an installation with no Organization yet it goes on to create the first one. The
 * page never holds the code: it is read from the box when it is sent, and the box is emptied once the code cannot be used again
 * from here. */
export function Setup() {
  const session = useSession();
  const code = useRef<Secret | null>(null);
  const [missing, setMissing] = useState(false);
  const [notKept, setNotKept] = useState(false);
  const [step, setStep] = useState<Step | null>(null);
  const [failure, setFailure] = useState<{ readonly error: unknown; readonly at: Step } | null>(null);
  const [guided, setGuided] = useState(false);
  const stop = useRef<AbortController | null>(null);
  const reached = useRef<Step>("starting");
  useEffect(() => () => stop.current?.abort(), []);

  const onStep = (s: Step) => {
    reached.current = s;
    setStep(s);
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const typed = code.current?.read().trim() ?? "";
    setFailure(null);
    setNotKept(false);
    setMissing(typed === "");
    if (typed === "") {
      // The error is read with the box when the focus reaches it.
      code.current?.focus();
    } else {
      void register(typed);
    }
  };

  const register = async (typed: string) => {
    const controller = new AbortController();
    stop.current = controller;
    try {
      await setUpOperator(typed, onStep, controller.signal);
      code.current?.clear();
      const s = await readSession(controller.signal);
      if (s.state === "signed-in") {
        if (await firstRun(controller.signal)) {
          setGuided(true);
        } else {
          navigate("/operator/account", true);
        }
      } else if (s.state === "signed-out") {
        setNotKept(true);
      }
    } catch (err) {
      if (reached.current === "finishing") {
        // The server checked the code when the registration started: it is spent, or the registration must start again.
        code.current?.clear();
      }
      if (!controller.signal.aborted) {
        setFailure({ error: err, at: reached.current });
      }
    } finally {
      setStep(null);
    }
  };

  const header = (
    <div className="auth-head">
      <Icon name="logo" large={true} />
      <Page
        title="Set up with a host code"
        lead="Paste the one-time code printed on the server's host to register your passkey."
      />
    </div>
  );
  if (guided) {
    return <FirstOrganization />;
  }
  if (session.state === "signed-in" && step === null) {
    return (
      <div className="auth" data-kit="focal" data-focal="" data-weight="focal">
        {header}
        <p>
          You are signed in as the operator. A host code is needed only for the first passkey, or after losing every
          passkey. To add another passkey, go to <Link to="/operator/account">your account</Link>.
        </p>
      </div>
    );
  }
  const wording = failure !== null && failure.at !== "waiting" ? wordingAt[failure.at] : undefined;
  return (
    <div className="auth" data-kit="focal" data-focal="" data-weight="focal">
      {header}
      {passkeysAvailable() ? (
        <form onSubmit={submit} noValidate={true}>
          <SecretField
            label="Code from the host"
            hint="It starts with lwc_. Dashes, spaces and capital letters do not matter."
            handle={code}
            maxLength={longest}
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
      <WhereFrom />
      <Lost />
      <p className="auth-foot">
        Already have a passkey? <Link to="/sign-in">Sign in</Link>
      </p>
    </div>
  );
}

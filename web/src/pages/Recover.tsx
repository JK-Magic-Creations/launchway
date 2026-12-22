import { type FormEvent, useRef, useState } from "react";
import { recoverMember } from "../access/ceremony.ts";
import { Failure, type Wording } from "../access/Failure.tsx";
import { memberSession } from "../access/memberSession.ts";
import { CeremonyProgress } from "../access/progress.tsx";
import { useCeremony } from "../access/useCeremony.ts";
import { Button } from "../kit/Button.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link, navigate } from "../kit/Link.tsx";
import { Page } from "../kit/layout.tsx";
import { type Secret, SecretField } from "../kit/SecretField.tsx";
import { PasskeyError, passkeysAvailable } from "../webauthn/passkeys.ts";
import { keepSlug } from "./slug.ts";

/** The longest code the contract takes. */
const longest = 80;

const wordingAt: Readonly<Record<"starting" | "finishing", Wording>> = {
  starting: {
    unauthenticated: {
      title: "The code was not accepted",
      advice:
        "It may be mistyped, used already, replaced by a newer code, or more than ten minutes old. Check it, or ask for a new one.",
    },
    rate_limited: {
      title: "Tries of this code are being slowed",
      advice: "Waiting does not void the code: wait, then try again.",
    },
  },
  finishing: {
    unauthenticated: {
      title: "The registration was not accepted",
      advice:
        "It took longer than five minutes, or the code was used meanwhile. Enter the code again, or ask for a new one.",
    },
    conflict: {
      title: "This passkey is registered already",
      advice: "Use another device or security key.",
    },
    rate_limited: {
      title: "Too many refused steps from this address",
      advice: "The server is slowing them down. Wait, then try again.",
    },
  },
};

/** Recover registers a new passkey for a person who lost every one, with a recovery code printed on the server's host for their
 * member. Every passkey and session they had ends. The page never holds the code: it is read from the box when it is sent, and
 * the box is emptied once the code cannot be used again from here. */
export function Recover() {
  const code = useRef<Secret | null>(null);
  const [missing, setMissing] = useState(false);
  const [notKept, setNotKept] = useState(false);
  const ceremony = useCeremony();
  const person = memberSession.useSession();

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const typed = code.current?.read().trim() ?? "";
    setMissing(typed === "");
    if (typed === "") {
      code.current?.focus();
      return;
    }
    void ceremony.run(async (step, signal) => {
      setNotKept(false);
      let reached = "starting";
      try {
        await recoverMember(
          typed,
          (s) => {
            reached = s;
            step(s);
          },
          signal,
        );
      } catch (err) {
        if (reached === "finishing") {
          // The server checked the code when the registration started: it is spent, or the registration must start again.
          code.current?.clear();
        }
        throw err;
      }
      code.current?.clear();
      const s = await memberSession.read(signal);
      if (s.state === "signed-in") {
        keepSlug(s.me.organization.slug);
        navigate("/account", true);
      } else if (s.state === "signed-out") {
        setNotKept(true);
      }
    });
  };

  const at = ceremony.stopped?.at;
  return (
    <div className="auth" data-kit="focal" data-focal="" data-weight="focal">
      <div className="auth-head">
        <Icon name="logo" large={true} />
        <Page
          title="Recover access with a host code"
          lead="Lost every passkey? Paste the recovery code printed for you on the server's host."
        />
      </div>
      {person.state === "signed-in" ? (
        <p className="callout">
          You are signed in to an Organization in this browser already. Recovering ends that session here.
        </p>
      ) : null}
      {passkeysAvailable() ? (
        <form onSubmit={submit} noValidate={true}>
          <SecretField
            label="Recovery code"
            hint="It starts with lwc_. Dashes, spaces and capital letters do not matter."
            handle={code}
            maxLength={longest}
            {...(missing ? { error: "Enter the code the host printed." } : {})}
          />
          <div className="actions">
            <Button kind="primary" submit={true} busy={ceremony.step !== null}>
              Register a new passkey
            </Button>
          </div>
        </form>
      ) : (
        <Failure error={new PasskeyError("unsupported")} />
      )}
      <CeremonyProgress step={ceremony.step} done={null} />
      {ceremony.stopped === null ? null : (
        <Failure
          error={ceremony.stopped.error}
          {...(at === "starting" || at === "finishing" ? { wording: wordingAt[at] } : {})}
        />
      )}
      {notKept ? (
        <div className="state error" role="alert">
          <h2>This browser did not keep the session</h2>
          <p>
            The passkey is registered, but the browser did not keep the sign-in. Allow cookies for this site, then{" "}
            <Link to="/organization/sign-in">sign in</Link> with the passkey.
          </p>
        </div>
      ) : null}
      <details className="disclosure">
        <summary>Where do I get a code?</summary>
        <p>
          Someone who can run commands on the server's host prints one for your member in the Organization, with the
          flags the server runs with:
        </p>
        <pre className="command">
          <code>server recovery-code -organization SLUG -member MEMBER_ID -reason lost_passkeys</code>
        </pre>
        <p>
          While the Organization has one Owner, <code>-owner</code> can stand for the member id. The code works once,
          for ten minutes. Every passkey you had is removed and every session of yours ends, so a lost passkey signs in
          no more. Add a second passkey afterwards.
        </p>
      </details>
      <p className="auth-foot">
        Still have a passkey? <Link to="/organization/sign-in">Sign in to an Organization</Link>
      </p>
    </div>
  );
}

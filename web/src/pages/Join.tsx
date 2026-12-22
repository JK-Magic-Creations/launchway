import { useEffect, useRef, useState } from "react";
import { acceptInvitation } from "../access/ceremony.ts";
import { Failure } from "../access/Failure.tsx";
import { memberSession } from "../access/memberSession.ts";
import { CeremonyProgress } from "../access/progress.tsx";
import { useCeremony } from "../access/useCeremony.ts";
import { Button } from "../kit/Button.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link, navigate } from "../kit/Link.tsx";
import { Page } from "../kit/layout.tsx";
import { PasskeyError, passkeysAvailable } from "../webauthn/passkeys.ts";
import { acceptWording, invitationIn } from "./invitation.ts";
import { keepSlug } from "./slug.ts";

/** takeInvitation reads the invitation from the part of the address after #, once, and takes it out of the address, so it is
 * kept neither in the address bar nor in the history once this page has it. */
function takeInvitation(): string | null {
  const found = invitationIn(window.location.hash);
  if (window.location.hash !== "") {
    window.history.replaceState(window.history.state, "", `${window.location.pathname}${window.location.search}`);
  }
  return found;
}

/** Join accepts an invitation to an Organization: the person registers a passkey, becomes the member the invitation names, and
 * is signed in. The invitation travels in the link after #, which no browser sends to a server; the page sends it once, in the
 * body, and keeps it only in memory, never in its markup, the address or the browser's storage. */
export function Join() {
  const [invitation] = useState(takeInvitation);
  const held = useRef(invitation);
  const [notKept, setNotKept] = useState(false);
  const ceremony = useCeremony();
  const person = memberSession.useSession();
  useEffect(
    () => () => {
      held.current = null;
    },
    [],
  );

  const accept = () => {
    const text = held.current;
    if (text === null) {
      return;
    }
    void ceremony.run(async (step, signal) => {
      setNotKept(false);
      await acceptInvitation(text, step, signal);
      held.current = null;
      const s = await memberSession.read(signal);
      if (s.state === "signed-in") {
        keepSlug(s.me.organization.slug);
        navigate("/account", true);
      } else if (s.state === "signed-out") {
        setNotKept(true);
      }
    });
  };

  const header = (
    <div className="auth-head">
      <Icon name="logo" large={true} />
      <Page title="Join an Organization" lead="Accept your invitation with a passkey on this device." />
    </div>
  );
  if (invitation === null) {
    return (
      <div className="auth" data-kit="focal" data-focal="" data-weight="focal">
        {header}
        <div className="state empty">
          <h2>This address holds no invitation</h2>
          <p>
            Open the link exactly as you received it: the invitation is the long part after the # sign. If the link was
            cut, ask whoever sent it to send it again.
          </p>
        </div>
        <p className="auth-foot">
          A member already? <Link to="/organization/sign-in">Sign in to an Organization</Link>
        </p>
      </div>
    );
  }
  const at = ceremony.stopped?.at;
  return (
    <div className="auth" data-kit="focal" data-focal="" data-weight="focal">
      {header}
      <p>
        You are invited to be a member of an Organization of this installation. Accepting registers a passkey for you
        here: this device's lock, a phone or a security key. It signs you in, and you sign in with it from then on. No
        name or password is asked.
      </p>
      {person.state === "signed-in" ? (
        <p className="callout">
          You are signed in to an Organization in this browser already. Accepting ends that session here.
        </p>
      ) : null}
      {passkeysAvailable() ? (
        <div className="actions">
          <Button kind="primary" onClick={accept} busy={ceremony.step !== null}>
            Accept and register a passkey
          </Button>
        </div>
      ) : (
        <Failure error={new PasskeyError("unsupported")} />
      )}
      <CeremonyProgress step={ceremony.step} done={null} />
      {ceremony.stopped === null ? null : (
        <Failure
          error={ceremony.stopped.error}
          {...(at === "starting" || at === "finishing" ? { wording: acceptWording[at] } : {})}
        />
      )}
      {notKept ? (
        <div className="state error" role="alert">
          <h2>This browser did not keep the session</h2>
          <p>
            You are a member now, but the browser did not keep the sign-in. Allow cookies for this site, then{" "}
            <Link to="/organization/sign-in">sign in to the Organization</Link>.
          </p>
        </div>
      ) : null}
      <p className="auth-foot">The link works once. If someone else opened it first, ask for a new one.</p>
    </div>
  );
}

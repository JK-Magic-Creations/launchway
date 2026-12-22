import { useCallback, useState } from "react";
import { acceptInvitation, acceptWithPasskey } from "../access/ceremony.ts";
import { Failure } from "../access/Failure.tsx";
import { memberSession } from "../access/memberSession.ts";
import { ProviderChoices } from "../access/ProviderChoices.tsx";
import { CeremonyProgress } from "../access/progress.tsx";
import { joinThrough } from "../access/providerTrip.ts";
import { useCeremony } from "../access/useCeremony.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { call } from "../api/http.ts";
import { useAction } from "../app/useAction.ts";
import { useRead } from "../app/useRead.ts";
import { Button } from "../kit/Button.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link, navigate } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Page } from "../kit/layout.tsx";
import { Time } from "../kit/Time.tsx";
import type { Step } from "../webauthn/ceremony.ts";
import { PasskeyError, passkeysAvailable } from "../webauthn/passkeys.ts";
import { acceptWording, heldWording, invitationIn } from "./invitation.ts";
import { roleWords } from "./organization/words.ts";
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

type Ceremony = (invitation: string, step: (s: Step) => void, signal?: AbortSignal) => Promise<void>;

/** Accept offers the ways to accept an invitation that is open: a new passkey, one the person has, or their account at a provider the
 * Organization signs its members in through. */
function Accept({ invitation, open }: { readonly invitation: string; readonly open: Schemas["OpenInvitation"] }) {
  const [notKept, setNotKept] = useState(false);
  const [way, setWay] = useState<Ceremony>(() => acceptInvitation);
  const ceremony = useCeremony();
  const trip = useAction();
  const person = memberSession.useSession();
  const accept = (by: Ceremony) => {
    setWay(() => by);
    trip.clear();
    void ceremony.run(async (step, signal) => {
      setNotKept(false);
      await by(invitation, step, signal);
      const s = await memberSession.read(signal);
      if (s.state === "signed-in") {
        keepSlug(s.me.organization.slug);
        navigate("/account", true);
      } else if (s.state === "signed-out") {
        setNotKept(true);
      }
    });
  };
  const busy = ceremony.step !== null || trip.busy;
  const at = ceremony.stopped?.at;
  const finishing = way === acceptWithPasskey ? heldWording : acceptWording.finishing;
  return (
    <>
      <p>
        You are invited to be {open.role === "owner" ? "an" : "a"} {roleWords[open.role]} of{" "}
        <strong>{open.organization}</strong>
        {open.name === undefined ? null : (
          <>
            , as <strong>{open.name}</strong>
          </>
        )}
        . The invitation works once, until <Time at={open.expires_at} />.
      </p>
      {person.state === "signed-in" ? (
        <p className="callout">
          You are signed in to an Organization in this browser already. Accepting ends that session here.
        </p>
      ) : null}
      {passkeysAvailable() ? (
        <>
          <p>
            A passkey is this device's lock, a phone or a security key. It signs you in from then on: there is no
            password.
          </p>
          <div className="actions">
            <Button kind="primary" onClick={() => accept(acceptInvitation)} busy={busy}>
              Accept and register a passkey
            </Button>
            <Button onClick={() => accept(acceptWithPasskey)} busy={busy}>
              Use a passkey I have here
            </Button>
          </div>
        </>
      ) : (
        <Failure error={new PasskeyError("unsupported")} />
      )}
      {open.providers.length === 0 ? null : (
        <>
          <p>Or accept with your account at a provider {open.organization} uses.</p>
          <ProviderChoices
            providers={open.providers}
            busy={busy}
            onPick={(connection) => {
              ceremony.clear();
              void trip.run((signal) => joinThrough(invitation, connection, "/account", signal));
            }}
          />
        </>
      )}
      <CeremonyProgress step={ceremony.step} done={null} />
      {ceremony.stopped === null ? null : (
        <Failure
          error={ceremony.stopped.error}
          {...(at === "starting" ? { wording: acceptWording.starting } : {})}
          {...(at === "finishing" ? { wording: finishing } : {})}
        />
      )}
      {trip.error === null ? null : <Failure error={trip.error} wording={acceptWording.starting} />}
      {notKept ? (
        <div className="state error" role="alert">
          <h2>This browser did not keep the session</h2>
          <p>
            You are a member now, but the browser did not keep the sign-in. Allow cookies for this site, then{" "}
            <Link to="/organization/sign-in">sign in to the Organization</Link>.
          </p>
        </div>
      ) : null}
    </>
  );
}

/** Opened reads what the invitation is for, then offers the ways to accept it. The server answers the same for every invitation that
 * cannot be used, and so does this. */
function Opened({ invitation }: { readonly invitation: string }) {
  const [round, setRound] = useState(0);
  const read = useRead(
    useCallback(
      async (signal: AbortSignal) => {
        const { data } = await call("readInvitation", { body: { invitation } }, signal);
        return { round, open: data };
      },
      [invitation, round],
    ),
  );
  if (read.state === "loading") {
    return <Loading what="your invitation" />;
  }
  if (read.state === "failed") {
    return (
      <>
        <Failure error={read.error} wording={acceptWording.starting} />
        {read.error.kind === "unauthenticated" ? null : (
          <div className="actions">
            <Button onClick={() => setRound(round + 1)}>Try again</Button>
          </div>
        )}
      </>
    );
  }
  return <Accept invitation={invitation} open={read.value.open} />;
}

/** Join accepts an invitation to an Organization: the person sees which one, as what and until when, becomes the member the invitation
 * names, and is signed in. The invitation travels in the link after #, which no browser sends to a server; the page sends it in the
 * body, and keeps it only in memory, never in its markup, the address or the browser's storage. */
export function Join() {
  const [invitation] = useState(takeInvitation);
  return (
    <div className="auth" data-kit="focal" data-focal="" data-weight="focal">
      <div className="auth-head">
        <Icon name="logo" large={true} />
        <Page title="Join an Organization" lead="Accept your invitation, and choose how you sign in." />
      </div>
      {invitation === null ? (
        <>
          <div className="state empty">
            <h2>This address holds no invitation</h2>
            <p>
              Open the link exactly as you received it: the invitation is the long part after the # sign. If the link
              was cut, ask whoever sent it to send it again.
            </p>
          </div>
          <p className="auth-foot">
            A member already? <Link to="/organization/sign-in">Sign in to an Organization</Link>
          </p>
        </>
      ) : (
        <>
          <Opened invitation={invitation} />
          <p className="auth-foot">The link works once. If someone else used it first, ask for a new one.</p>
        </>
      )}
    </div>
  );
}

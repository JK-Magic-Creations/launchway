import { useState } from "react";
import { memberSession, rememberOrganization, useOrganizationSlug } from "../access/memberSession.ts";
import { csrf } from "../access/operatorCall.ts";
import { operatorSession } from "../access/session.ts";
import type { SessionStore } from "../access/sessionStore.ts";
import { ApiError, call } from "../api/http.ts";
import { Button } from "../kit/Button.tsx";
import { errorTitle } from "../kit/ErrorState.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link, navigate } from "../kit/Link.tsx";
import { roleWords } from "../pages/organization/words.ts";
import type { Who } from "./define.ts";

const signOutOf: Readonly<Record<Who, () => Promise<unknown>>> = {
  operator: () => call("signOutOperator", { headers: csrf, body: {} }),
  member: () => call("signOutMember", { headers: csrf, body: {} }),
};

const storeOf: Readonly<Record<Who, SessionStore<unknown>>> = { operator: operatorSession, member: memberSession };
const after: Readonly<Record<Who, string>> = { operator: "/sign-in", member: "/organization/sign-in" };

/** SignOut ends one session of this browser: the operator's or the person's. The server answers 401 both for a session that had
 * ended and for a sign-out it refuses as sent from another address, so the session is read again: only a session the server no
 * longer names is signed out here. */
function SignOut({ who, label }: { readonly who: Who; readonly label: string }) {
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState<ApiError | null>(null);
  const [refusedHere, setRefusedHere] = useState(false);
  const store = storeOf[who];

  // refused says why a sign-out the server refused did not sign out, once the session was read again; null when it did.
  const refused = async (err: unknown): Promise<"here" | ApiError | null> => {
    if (!(err instanceof ApiError)) {
      throw err;
    }
    const now = err.kind === "unauthenticated" ? (await store.read()).state : null;
    if (now === "signed-out") {
      return null;
    }
    return now === "signed-in" ? "here" : err;
  };

  const signOut = async () => {
    setBusy(true);
    setFailed(null);
    setRefusedHere(false);
    const why = await signOutOf[who]().then(
      () => null,
      (err: unknown) => refused(err),
    );
    if (why !== null) {
      setRefusedHere(why === "here");
      setFailed(why === "here" ? null : why);
      setBusy(false);
      return;
    }
    if (who === "member") {
      rememberOrganization(null);
    }
    navigate(after[who]);
    store.signedOut();
  };

  return (
    <>
      <Button kind="quiet" onClick={() => void signOut()} busy={busy}>
        <Icon name="signOut" />
        <span>{label}</span>
      </Button>
      {refusedHere ? (
        <p className="side-error" role="alert">
          Not signed out: the sign-out was refused from this address, and you are still signed in. Open the installation
          at the address it was set up with, and sign out there.
        </p>
      ) : null}
      {failed === null ? null : (
        <p className="side-error" role="alert">
          Not signed out: {errorTitle(failed)}. Try again.
          {failed.requestId === null ? null : (
            <>
              {" "}
              Request id: <code>{failed.requestId}</code>
            </>
          )}
        </p>
      )}
    </>
  );
}

/** SessionMenu is the foot of the navigation: who is signed in, as the operator and as a person in an Organization, each with
 * the way to sign out; and the ways to sign in that are left. */
export function SessionMenu({ path }: { readonly path: string }) {
  const operator = operatorSession.useSession();
  const member = memberSession.useSession();
  const slug = useOrganizationSlug();
  const asOperator = operator.state === "signed-in";
  const asMember = member.state === "signed-in";

  return (
    <>
      {asOperator ? (
        <div className="side-identity">
          <p className="side-who">
            <Icon name="user" />
            <span>Signed in as the operator</span>
          </p>
          <SignOut who="operator" label="Sign out" />
        </div>
      ) : (
        <Link to="/sign-in" current={path === "/sign-in"}>
          <Icon name="user" />
          <span>Sign in</span>
        </Link>
      )}
      {asMember ? (
        <div className="side-identity">
          <p className="side-who">
            <Icon name="building" />
            <span>
              {roleWords[member.me.role]} of {slug === null ? "an Organization" : slug}
            </span>
          </p>
          <SignOut who="member" label={asOperator ? "Sign out of the Organization" : "Sign out"} />
        </div>
      ) : (
        <Link to="/organization/sign-in" current={path === "/organization/sign-in"}>
          <Icon name="building" />
          <span>Sign in to an Organization</span>
        </Link>
      )}
    </>
  );
}

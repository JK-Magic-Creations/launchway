import { useState } from "react";
import { memberSession } from "../access/memberSession.ts";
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

/** refused says why a sign-out the server refused did not sign out, once the session was read again; null when it did. The
 * server answers 401 both for a session that had ended and for a sign-out it refuses as sent from another address, so only a
 * session the server no longer names is signed out here. */
async function refused(err: unknown, who: Who): Promise<"here" | ApiError | null> {
  if (!(err instanceof ApiError)) {
    throw err;
  }
  const now = err.kind === "unauthenticated" ? (await storeOf[who].read()).state : null;
  if (now === "signed-out") {
    return null;
  }
  return now === "signed-in" ? "here" : err;
}

/** SignOut ends sessions of this browser, in order: the operator's, the person's, or both. It stops at the first that did not
 * end, and says why. */
function SignOut({ who, label }: { readonly who: readonly Who[]; readonly label: string }) {
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState<ApiError | null>(null);
  const [refusedHere, setRefusedHere] = useState(false);

  const signOut = async () => {
    setBusy(true);
    setFailed(null);
    setRefusedHere(false);
    for (const one of who) {
      const why = await signOutOf[one]().then(
        () => null,
        (err: unknown) => refused(err, one),
      );
      if (why !== null) {
        setRefusedHere(why === "here");
        setFailed(why === "here" ? null : why);
        setBusy(false);
        return;
      }
    }
    navigate(after[who[0] ?? "operator"]);
    for (const one of who) {
      storeOf[one].signedOut();
    }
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

/** Who is signed in here, in one block: the person in an Organization and the operator, each with the way to sign out, and the way to sign
 * out of both. */
function Identity() {
  const operator = operatorSession.useSession().state === "signed-in";
  const member = memberSession.useSession();
  const slug = member.state === "signed-in" ? member.me.organization.slug : null;
  if (!operator && slug === null) {
    return null;
  }
  return (
    <div className="side-identity">
      {member.state === "signed-in" ? (
        <>
          <p className="side-who">
            <Icon name="building" />
            <span>
              {roleWords[member.me.role]} of {slug}
            </span>
          </p>
          <SignOut who={["member"]} label={operator ? `Sign out of ${slug}` : "Sign out"} />
        </>
      ) : null}
      {operator ? (
        <>
          <p className="side-who">
            <Icon name="user" />
            <span>Signed in as the operator</span>
          </p>
          <SignOut who={["operator"]} label={slug === null ? "Sign out" : "Sign out as the operator"} />
        </>
      ) : null}
      {operator && slug !== null ? <SignOut who={["operator", "member"]} label="Sign out of both" /> : null}
    </div>
  );
}

/** SessionMenu is the foot of the navigation: who is signed in, as the operator and as a person in an Organization, and the ways to sign
 * in that are left. A way to sign in is offered only once the server has said that session is signed out, never while it has not
 * answered. */
export function SessionMenu({ path }: { readonly path: string }) {
  const operator = operatorSession.useSession();
  const member = memberSession.useSession();
  return (
    <>
      <Identity />
      {operator.state === "signed-out" && member.state === "signed-out" ? (
        <Link to="/sign-in" current={path === "/sign-in"}>
          <Icon name="user" />
          <span>Sign in</span>
        </Link>
      ) : null}
      {member.state === "signed-out" ? (
        <Link to="/organization/sign-in" current={path === "/organization/sign-in"}>
          <Icon name="building" />
          <span>Sign in to an Organization</span>
        </Link>
      ) : null}
    </>
  );
}

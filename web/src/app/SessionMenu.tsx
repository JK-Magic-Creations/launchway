import { useState } from "react";
import { csrf } from "../access/operatorCall.ts";
import { readSession, signedOut, useSession } from "../access/session.ts";
import { ApiError, call } from "../api/http.ts";
import { Button } from "../kit/Button.tsx";
import { errorTitle } from "../kit/ErrorState.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link, navigate } from "../kit/Link.tsx";

/** SessionMenu is the foot of the navigation: who is signed in, with the way to sign out, or the way to sign in. */
export function SessionMenu({ path }: { readonly path: string }) {
  const session = useSession();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState<ApiError | null>(null);
  const [refusedHere, setRefusedHere] = useState(false);

  if (session.state !== "signed-in") {
    return (
      <Link to="/sign-in" current={path === "/sign-in"}>
        <Icon name="user" />
        <span>Sign in</span>
      </Link>
    );
  }

  // The server answers 401 both for a session that had ended and for a sign-out it refuses as sent from another address, so
  // the session is read again: only a session the server no longer names is signed out here.
  const signOut = async () => {
    setBusy(true);
    setFailed(null);
    setRefusedHere(false);
    try {
      await call("signOutOperator", { headers: csrf, body: {} });
    } catch (err) {
      if (!(err instanceof ApiError)) {
        throw err;
      }
      const now = err.kind === "unauthenticated" ? (await readSession()).state : null;
      if (now !== "signed-out") {
        setRefusedHere(now === "signed-in");
        setFailed(now === "signed-in" ? null : err);
        setBusy(false);
        return;
      }
    }
    navigate("/sign-in");
    signedOut();
  };

  return (
    <>
      <p className="side-who">
        <Icon name="user" />
        <span>Signed in as the operator</span>
      </p>
      <Button kind="quiet" onClick={() => void signOut()} busy={busy}>
        <Icon name="signOut" />
        <span>Sign out</span>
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

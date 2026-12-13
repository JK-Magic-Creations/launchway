import { useState } from "react";
import { csrf } from "../access/operatorCall.ts";
import { signedOut, useSession } from "../access/session.ts";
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

  if (session.state !== "signed-in") {
    return (
      <Link to="/sign-in" current={path === "/sign-in"}>
        <Icon name="user" />
        <span>Sign in</span>
      </Link>
    );
  }

  // A session the server no longer accepts is signed out already: the outcome is the same as a sign-out that worked.
  const signOut = async () => {
    setBusy(true);
    setFailed(null);
    try {
      await call("signOutOperator", { headers: csrf, body: {} });
    } catch (err) {
      if (!(err instanceof ApiError)) {
        throw err;
      }
      if (err.kind !== "unauthenticated") {
        setFailed(err);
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

import { type ReactNode, useEffect } from "react";
import { Button } from "../kit/Button.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { navigate } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { PageHeader } from "../kit/PageHeader.tsx";
import { signInAddress } from "./returnPath.ts";
import { readSession, useSession } from "./session.ts";

/** OperatorOnly draws a page of the operator's only for a signed-in operator. A browser that is signed out, or whose session
 * the server stops accepting on any call, goes to the sign-in page, which comes back here afterwards. Going there replaces
 * this address in the history, so the back button does not return to a page that would send it away again. */
export function OperatorOnly({ title, children }: { readonly title: string; readonly children: ReactNode }) {
  const session = useSession();
  const signedOut = session.state === "signed-out";
  useEffect(() => {
    if (signedOut) {
      const { pathname, search, hash } = window.location;
      navigate(signInAddress(`${pathname}${search}${hash}`), true);
    }
  }, [signedOut]);

  if (session.state === "signed-in") {
    return children;
  }
  return (
    <>
      <PageHeader title={title} />
      {session.state === "failed" ? (
        <ErrorState
          error={session.error}
          wording={{
            title: "Your session could not be checked",
            advice: "The server did not say whether you are signed in. Try again.",
          }}
          action={<Button onClick={() => void readSession()}>Try again</Button>}
        />
      ) : (
        <Loading what="your session" />
      )}
    </>
  );
}

import { type ReactNode, useEffect } from "react";
import type { Who } from "../app/define.ts";
import { Button } from "../kit/Button.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { navigate } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { PageHeader } from "../kit/PageHeader.tsx";
import { memberSession } from "./memberSession.ts";
import { signInAddress } from "./returnPath.ts";
import { operatorSession } from "./session.ts";

const sessionOf = { operator: operatorSession, member: memberSession } as const;
const signInPage: Readonly<Record<Who, string>> = { operator: "/sign-in", member: "/organization/sign-in" };

/** SignedInOnly draws a page only for who may open it: a signed-in operator, or a person signed in to an Organization. A browser
 * that is signed out that way, or whose session the server stops accepting on any call, goes to the matching sign-in page,
 * which comes back here afterwards. Going there replaces this address in the history, so the back button does not return to a
 * page that would send it away again. */
export function SignedInOnly({
  who,
  title,
  children,
}: {
  readonly who: Who;
  readonly title: string;
  readonly children: ReactNode;
}) {
  const session = sessionOf[who].useSession();
  const signedOut = session.state === "signed-out";
  useEffect(() => {
    if (signedOut) {
      const { pathname, search, hash } = window.location;
      navigate(signInAddress(`${pathname}${search}${hash}`, signInPage[who]), true);
    }
  }, [signedOut, who]);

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
          action={<Button onClick={() => void sessionOf[who].read()}>Try again</Button>}
        />
      ) : (
        <Loading what="your session" />
      )}
    </>
  );
}

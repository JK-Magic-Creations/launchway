import { useEffect, useState } from "react";
import { Failure, type Wording } from "../access/Failure.tsx";
import { memberSession } from "../access/memberSession.ts";
import { finishReturn, providerSaidNo } from "../access/providerReturn.ts";
import { Icon } from "../kit/Icon.tsx";
import { Link, navigate } from "../kit/Link.tsx";
import { Page } from "../kit/layout.tsx";
import { nextFor } from "./afterSignIn.ts";
import { keepSlug } from "./slug.ts";

const wording: Wording = {
  unauthenticated: {
    title: "The sign-in was not accepted",
    advice:
      "It took too long, was used already, began in another browser, or the account is not linked to a member of the Organization. Start again. If you never linked your account, sign in with your passkey and link it in your account.",
  },
  conflict: {
    title: "That account cannot be linked",
    advice: "It is linked already, or you have an account at this provider linked. Unlink that one first.",
  },
  unprocessable: {
    title: "The provider did not ask you to sign in again",
    advice:
      "This needs a new sign-in there, and the provider did not show one. Sign out at the provider, then try again. If it keeps happening, ask an Owner: the provider must send auth_time.",
  },
  rate_limited: {
    title: "Too many refused sign-ins from this address",
    advice: "The server is slowing them down. Wait, then try again.",
  },
  unavailable: {
    title: "The identity provider did not answer",
    advice: "Try again, or sign in with your passkey.",
  },
};

/** What a refused return means when the provider itself sent the person back without a sign-in. */
const saidNoWording: Wording = {
  ...wording,
  unauthenticated: {
    title: "Your identity provider did not sign you in",
    advice:
      "You may have cancelled there, or your account may not be allowed to use Launchway. Try again, sign in with your passkey, or ask whoever runs the provider to give your account access.",
  },
};

type State = "working" | "nothing" | "not-kept" | { readonly error: unknown };

/** ProviderReturn is the page a browser comes back to from an identity provider. What the provider sent was taken out of the address
 * before this was drawn; the page has it sent once, and goes on to where the trip began. */
export function ProviderReturn() {
  const [state, setState] = useState<State>("working");
  useEffect(() => {
    let left = false;
    const show = (s: State) => {
      if (!left) {
        setState(s);
      }
    };
    const finish = async () => {
      const done = finishReturn();
      if (done === null) {
        show("nothing");
        return;
      }
      const { return_to } = await done;
      const s = await memberSession.read();
      if (left) {
        return;
      }
      if (s.state === "signed-in") {
        keepSlug(s.me.organization.slug);
        navigate(nextFor(return_to, s.me.organization.slug), true);
      } else {
        show(s.state === "failed" ? { error: s.error } : "not-kept");
      }
    };
    finish().catch((error: unknown) => show({ error }));
    return () => {
      left = true;
    };
  }, []);

  return (
    <div className="auth" data-kit="focal" data-focal="" data-weight="focal">
      <div className="auth-head">
        <Icon name="logo" large={true} />
        <Page title="Back from your identity provider" lead="The server checks what the provider sent." />
      </div>
      <p className="progress" role="status" aria-live="polite">
        {state === "working" ? "Checking the sign-in…" : ""}
      </p>
      {typeof state === "object" ? (
        <Failure error={state.error} wording={providerSaidNo() ? saidNoWording : wording} />
      ) : null}
      {state === "nothing" ? (
        <div className="state empty">
          <h2>Nothing to finish here</h2>
          <p>
            This page is only a stop on the way back from a provider, and works once. If you were signing in, start
            again.
          </p>
        </div>
      ) : null}
      {state === "not-kept" ? (
        <div className="state error" role="alert">
          <h2>This browser did not keep the session</h2>
          <p>The sign-in was accepted, but the browser did not keep it. Allow cookies for this site, then try again.</p>
        </div>
      ) : null}
      {state === "working" ? null : (
        <p className="auth-foot">
          <Link to="/organization/sign-in">Sign in to an Organization</Link> or go to{" "}
          <Link to="/account">your account</Link>
        </p>
      )}
    </div>
  );
}

import { type FormEvent, useState } from "react";
import { signInMember } from "../access/ceremony.ts";
import { Failure, type Wording } from "../access/Failure.tsx";
import { memberSession } from "../access/memberSession.ts";
import { CeremonyProgress } from "../access/progress.tsx";
import { returnPath } from "../access/returnPath.ts";
import { useCeremony } from "../access/useCeremony.ts";
import { pageAt } from "../app/registry.ts";
import { usePath } from "../app/router.ts";
import { Button } from "../kit/Button.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link, navigate } from "../kit/Link.tsx";
import { Page } from "../kit/layout.tsx";
import { TextField } from "../kit/TextField.tsx";
import { PasskeyError, passkeysAvailable } from "../webauthn/passkeys.ts";
import { keepSlug, lastSlug, slugError } from "./slug.ts";

const wording: Readonly<Record<"starting" | "finishing", Wording>> = {
  starting: {
    rate_limited: {
      title: "Too many sign-ins from this address",
      advice: "The server is slowing them down. Wait, then try again.",
    },
  },
  finishing: {
    unauthenticated: {
      title: "That passkey was not accepted here",
      advice:
        "Use a passkey of a member of this Organization, and check its slug. A slug no Organization has, a passkey of someone who is not its member and an Organization that is being deleted are all refused the same way.",
    },
    rate_limited: {
      title: "Too many refused sign-ins from this address",
      advice: "The server is slowing them down. Wait, then try again.",
    },
  },
};

/** slugOfPath is the slug an address inside an Organization names, or an empty text. */
function slugOfPath(path: string | null): string {
  const m = path === null ? null : /^\/o\/([^/?#]+)\//.exec(path);
  return m?.[1] ?? "";
}

/** nextFor is where the browser goes after signing in to the Organization of the slug: back to the page that sent it here when it
 * is a page a person may open and, if it names an Organization, names this one; otherwise Home. A path back to another
 * Organization, or to an operator's page, would only meet a refusal. */
function nextFor(next: string | null, slug: string): string {
  // A slash after an address names the same page, and no page is defined with one.
  const back = next?.replace(/(?<=[^/])\/+(?=$|[?#])/, "") ?? null;
  const page = pageAt(back?.split(/[?#]/)[0] ?? "")?.page;
  const named = slugOfPath(back);
  return back !== null && page !== undefined && page.access !== "operator" && (named === "" || named === slug)
    ? back
    : "/";
}

/** OrganizationSignIn signs a person in to an Organization, named by its slug, with their passkey, and then goes back to the page
 * that sent them here, or Home. */
export function OrganizationSignIn() {
  usePath();
  const session = memberSession.useSession();
  const next = returnPath(new URLSearchParams(window.location.search).get("next"));
  const [slug, setSlug] = useState(() => slugOfPath(next) || lastSlug());
  const [checked, setChecked] = useState(false);
  const [notKept, setNotKept] = useState(false);
  const ceremony = useCeremony();
  const bad = slugError(slug);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    setChecked(true);
    if (bad !== null) {
      return;
    }
    void ceremony.run(async (step, signal) => {
      setNotKept(false);
      await signInMember(slug, step, signal);
      // Only a session the server names leaves this page: a browser that did not keep the cookie stays and says so.
      const s = await memberSession.read(signal);
      if (s.state === "signed-in") {
        keepSlug(slug);
        navigate(nextFor(next, slug), true);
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
        <Page title="Sign in to an Organization" lead="Name the Organization, then use your passkey." />
      </div>
      {session.state === "signed-in" ? (
        <p className="callout">
          You are signed in to an Organization already. Signing in again, to it or to another, ends that session in this
          browser.
        </p>
      ) : null}
      {session.state === "signed-out" && session.why === "ended" ? (
        <p className="callout">Your session ended, so you were signed out. Sign in again to go back where you were.</p>
      ) : null}
      {passkeysAvailable() ? (
        <form onSubmit={submit} noValidate={true}>
          <TextField
            label="Organization"
            hint="Its slug: the short name in its addresses, such as the one its Owner or operator gave you."
            value={slug}
            onChange={(v) => setSlug(v.trim().toLowerCase())}
            maxLength={40}
            {...(checked && bad !== null ? { error: bad } : {})}
          />
          <div className="actions">
            <Button kind="primary" submit={true} busy={ceremony.step !== null}>
              Sign in with a passkey
            </Button>
          </div>
        </form>
      ) : (
        <Failure error={new PasskeyError("unsupported")} />
      )}
      <p className="muted">
        Your browser offers the passkeys it holds for this installation. No name or password is asked.
      </p>
      <CeremonyProgress step={ceremony.step} done={null} />
      {ceremony.stopped === null ? null : (
        <Failure
          error={ceremony.stopped.error}
          {...(at === "starting" || at === "finishing" ? { wording: wording[at] } : {})}
        />
      )}
      {notKept ? (
        <div className="state error" role="alert">
          <h2>This browser did not keep the session</h2>
          <p>
            The passkey was accepted, but the browser did not keep the sign-in. Allow cookies for this site, then try
            again.
          </p>
        </div>
      ) : null}
      {session.state === "failed" && ceremony.step === null && ceremony.stopped === null ? (
        <ErrorState error={session.error} />
      ) : null}
      <p className="auth-foot">
        Lost every passkey? <Link to="/recover">Use a code from the server's host</Link>
      </p>
      <p className="auth-foot">
        Running this installation? <Link to="/sign-in">Sign in as its operator</Link>
      </p>
    </div>
  );
}

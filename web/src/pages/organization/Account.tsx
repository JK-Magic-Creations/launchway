import { useId } from "react";
import { memberSession } from "../../access/memberSession.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { Link } from "../../kit/Link.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import { Time } from "../../kit/Time.tsx";
import { Identities } from "../account/Identities.tsx";
import { memberAccount } from "../account/ops.ts";
import { Passkeys } from "../account/Passkeys.tsx";
import { Sessions } from "../account/Sessions.tsx";
import { MyName } from "./MyName.tsx";
import { roleWords } from "./words.ts";

function Details({ me }: { readonly me: Schemas["MemberMe"] }) {
  return (
    <details className="section disclosure">
      <summary>Account details</summary>
      <dl className="details">
        <dt>Signed in as</dt>
        <dd>
          {roleWords[me.role]} of <code>{me.organization.slug}</code>
        </dd>
        <dt>Member id</dt>
        <dd>
          <code>{me.member}</code>
        </dd>
        <dt>Organization id</dt>
        <dd>
          <code>{me.organization.id}</code>
        </dd>
        <dt>{me.proved_by === "passkey" ? "Passkey last used in this browser" : "Last confirmed by your provider"}</dt>
        <dd>
          <Time at={me.authenticated_at} />
        </dd>
      </dl>
    </details>
  );
}

function Recovery({ member, slug }: { readonly member: string; readonly slug: string }) {
  const id = useId();
  return (
    <details className="section disclosure">
      <summary>Lost every passkey?</summary>
      <p id={id}>
        Keep your member id and your Organization's slug somewhere apart from your devices. Someone who can run commands
        on the server's host can then let you back in. On the host, with the flags the server runs with, they run:
      </p>
      <pre className="command" aria-describedby={id}>
        <code>{`server recovery-code -organization ${slug} -member ${member} -reason lost_passkeys`}</code>
      </pre>
      <p>
        Then open <Link to="/recover">Recover access with a host code</Link>, paste the code and register a new passkey.
        The code works once, for ten minutes. Every passkey you had is removed and every session ends, so a lost passkey
        signs in no more.
      </p>
    </details>
  );
}

/** Account is the page of the person signed in to an Organization: their passkeys and sessions first, then the details of their
 * member and the way back in when every passkey is lost. The passkeys are the person's, and serve in every Organization they
 * are a member of; the sessions are those of this Organization. */
export function Account() {
  const session = memberSession.useSession();
  // The frame draws this page only for a signed-in person.
  if (session.state !== "signed-in") {
    return null;
  }
  const { me } = session;
  return (
    <Page
      title="Your account"
      lead="Your passkeys, and where you are signed in to this Organization."
      help="Your passkeys are yours, not the Organization's: they sign you in to every Organization you are a member of. Signing in, adding or removing a passkey and ending a session are recorded in the Organization's ledger."
    >
      <Focal>
        <Passkeys ops={memberAccount} />
      </Focal>
      <Identities />
      <Sessions ops={memberAccount} />
      <MyName name={me.name ?? ""} slug={me.organization.slug} />
      <Details me={me} />
      <Recovery member={me.member} slug={me.organization.slug} />
    </Page>
  );
}

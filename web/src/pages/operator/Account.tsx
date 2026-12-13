import { useId } from "react";
import { operatorCall } from "../../access/operatorCall.ts";
import { useSession } from "../../access/session.ts";
import { useRead } from "../../app/useRead.ts";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { Link } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { PageHeader } from "../../kit/PageHeader.tsx";
import { Time } from "../../kit/Time.tsx";
import { Passkeys } from "./Passkeys.tsx";
import { Sessions } from "./Sessions.tsx";

async function readInstallation(signal: AbortSignal) {
  return (await operatorCall("getInstallation", {}, signal)).data;
}

function Installation() {
  const read = useRead(readInstallation);
  if (read.state === "loading") {
    return <Loading what="the installation" />;
  }
  if (read.state === "failed") {
    return <ErrorState error={read.error} />;
  }
  const n = read.value.operators;
  return (
    <dl className="details">
      <dt>Operators of this installation</dt>
      <dd>{n === 1 ? "1, you" : String(n)}</dd>
      <dt>Answered by the cell</dt>
      <dd>
        <code>{read.value.cell}</code>
      </dd>
    </dl>
  );
}

function Who({ operator, authenticatedAt }: { readonly operator: string; readonly authenticatedAt: string }) {
  const id = useId();
  return (
    <section className="section panel" aria-labelledby={id}>
      <h2 id={id}>Signed in</h2>
      <dl className="details">
        <dt>As</dt>
        <dd>The installation's operator</dd>
        <dt>Operator id</dt>
        <dd>
          <code>{operator}</code>
        </dd>
        <dt>Passkey last used in this session</dt>
        <dd>
          <Time at={authenticatedAt} />
        </dd>
      </dl>
      <Installation />
    </section>
  );
}

function Recovery({ operator }: { readonly operator: string }) {
  const id = useId();
  return (
    <section className="section panel" aria-labelledby={id}>
      <h2 id={id}>If you lose every passkey</h2>
      <p>
        Only someone who can run commands on the server's host can let you back in. On the host, with the database,
        keyring and origin flags the server runs with, run:
      </p>
      <pre className="command">
        <code>{`server recovery-code -operator ${operator} -reason "lost every passkey"`}</code>
      </pre>
      <p>
        Then open <Link to="/setup">Set up with a host code</Link>, paste the code and register a new passkey. The code
        works once, for ten minutes. It removes every passkey you had and ends every session, so a lost passkey signs in
        no more. The reason is kept in the installation's trail.
      </p>
    </section>
  );
}

/** Account is the signed-in operator's own page: who they are signed in as, their passkeys, their sessions, and the way back in
 * when every passkey is lost. */
export function Account() {
  const session = useSession();
  // The frame draws this page only for a signed-in operator.
  if (session.state !== "signed-in") {
    return null;
  }
  const { me } = session;
  return (
    <>
      <PageHeader
        title="Your account"
        lead="The installation operator's passkeys, sessions and way back in."
        help="The operator runs the installation and belongs to no Organization. Signing in, adding or removing a passkey and ending a session are each recorded in the installation's trail."
      />
      <Who operator={me.operator} authenticatedAt={me.authenticated_at} />
      <Passkeys />
      <Sessions />
      <Recovery operator={me.operator} />
    </>
  );
}

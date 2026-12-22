import { useId } from "react";
import { operatorCall } from "../../access/operatorCall.ts";
import { useSession } from "../../access/session.ts";
import { useRead } from "../../app/useRead.ts";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { Link } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import { Time } from "../../kit/Time.tsx";
import { operatorAccount } from "../account/ops.ts";
import { Passkeys } from "../account/Passkeys.tsx";
import { Sessions } from "../account/Sessions.tsx";
import { ForwardingCheck } from "./ForwardingCheck.tsx";

async function readInstallation(signal: AbortSignal) {
  return (await operatorCall("getInstallation", {}, signal)).data;
}

function Operators() {
  const read = useRead(readInstallation);
  if (read.state === "loading") {
    return <Loading what="the number of operators" />;
  }
  if (read.state === "failed") {
    return <ErrorState error={read.error} />;
  }
  const { operators: n, request } = read.value;
  return (
    <>
      <dl className="details">
        <dt>Operators of this installation</dt>
        <dd>{n === 1 ? "1, you" : String(n)}</dd>
        <dt>This server sees you at</dt>
        <dd>
          <code>{request.client}</code>
        </dd>
        <dt>Connected from</dt>
        <dd>
          <code>{request.peer}</code>
        </dd>
        <dt>Forwarded addresses received</dt>
        <dd>
          <code>{request.forwarded_for.join(", ") || "none"}</code>
        </dd>
        <dt>How a forwarded request is read</dt>
        <dd>{request.rule}</dd>
      </dl>
      <ForwardingCheck client={request.client} />
    </>
  );
}

function Details({ operator, authenticatedAt }: { readonly operator: string; readonly authenticatedAt: string }) {
  return (
    <details className="section disclosure">
      <summary>Account details</summary>
      <dl className="details">
        <dt>Signed in as</dt>
        <dd>The installation's operator</dd>
        <dt>Operator id</dt>
        <dd>
          <code>{operator}</code>
        </dd>
        <dt>Passkey last used in this browser</dt>
        <dd>
          <Time at={authenticatedAt} />
        </dd>
      </dl>
      <Operators />
    </details>
  );
}

function Recovery({ operator }: { readonly operator: string }) {
  const id = useId();
  return (
    <details className="section disclosure">
      <summary>Lost every passkey?</summary>
      <p id={id}>
        Someone who can run commands on the server's host can let you back in. On the host, with the flags the server
        runs with, they run:
      </p>
      <pre className="command" aria-describedby={id}>
        <code>{`server recovery-code -operator ${operator} -reason "lost every passkey"`}</code>
      </pre>
      <p>
        Then open <Link to="/setup">Set up with a host code</Link>, paste the code and register a new passkey. The code
        works once, for ten minutes. Every passkey you had is removed and every session ends, so a lost passkey signs in
        no more.
      </p>
    </details>
  );
}

/** Account is the signed-in operator's own page: their passkeys and sessions first, then the details of the account and the
 * way back in when every passkey is lost. */
export function Account() {
  const session = useSession();
  // The frame draws this page only for a signed-in operator.
  if (session.state !== "signed-in") {
    return null;
  }
  const { me } = session;
  return (
    <Page
      title="Your account"
      lead="Your passkeys and where you are signed in."
      help="You run this installation and belong to no Organization. Signing in, adding or removing a passkey and ending a session are each recorded in the installation's trail."
    >
      <Focal>
        <Passkeys ops={operatorAccount} />
      </Focal>
      <Sessions ops={operatorAccount} />
      <Details operator={me.operator} authenticatedAt={me.authenticated_at} />
      <Recovery operator={me.operator} />
    </Page>
  );
}

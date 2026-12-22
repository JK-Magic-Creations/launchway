import { useCallback, useId, useRef, useState } from "react";
import { Failure, type Wording } from "../../access/Failure.tsx";
import { memberSession, membersAddress } from "../../access/memberSession.ts";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useAction } from "../../app/useAction.ts";
import { useRead } from "../../app/useRead.ts";
import { Button } from "../../kit/Button.tsx";
import { Card } from "../../kit/Card.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { FocusHere } from "../../kit/FocusHere.tsx";
import { Link } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { type Secret, SecretField } from "../../kit/SecretField.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { Time } from "../../kit/Time.tsx";
import { ConfirmRemove } from "../keys/ConfirmRemove.tsx";

type Connection = Schemas["IdentityConnection"];

const wording: Wording = {
  already_exists: {
    title: "That name is taken",
    advice: "Another provider of your Organization has it. Choose another.",
  },
  conflict: {
    title: "The Owners would be locked out",
    advice: "Without this provider no Owner could sign in. An Owner adds a passkey first, under Your account.",
  },
  not_found: { title: "This provider is gone already", advice: "Another Owner removed it." },
};

/** Credentials replaces the client id and secret of a provider, as when the secret is renewed there. */
function Credentials({
  slug,
  connection,
  onDone,
}: {
  readonly slug: string;
  readonly connection: Connection;
  readonly onDone: () => void;
}) {
  const [clientId, setClientId] = useState(connection.client_id);
  const secret = useRef<Secret | null>(null);
  const action = useAction();
  const replace = () =>
    void action.run(async (signal) => {
      await memberCall(
        "replaceIdentityConnectionCredentials",
        {
          path: { organization: slug, connection: connection.id },
          headers: csrf,
          body: { client_id: clientId.trim(), client_secret: secret.current?.read() ?? "" },
        },
        signal,
      );
      secret.current?.clear();
      onDone();
    });
  return (
    <details className="disclosure">
      <summary>{`Replace the credentials of ${connection.name}`}</summary>
      <TextField label="New client ID" value={clientId} onChange={setClientId} maxLength={255} />
      <SecretField label="New client secret" handle={secret} maxLength={1024} />
      <div className="actions">
        <Button onClick={replace} busy={action.busy} disabled={clientId.trim() === ""}>
          Replace them
        </Button>
      </div>
      {action.error === null ? null : <Failure error={action.error} wording={wording} />}
    </details>
  );
}

function Row({
  slug,
  connection,
  onChanged,
}: {
  readonly slug: string;
  readonly connection: Connection;
  readonly onChanged: (words: string) => void;
}) {
  const { id, name, state } = connection;
  const action = useAction();
  const at = { path: { organization: slug, connection: id }, headers: csrf } as const;
  const turnOn = () =>
    void action.run(async (signal) => {
      await memberCall("turnOnIdentityConnection", { ...at, body: {} }, signal);
      onChanged(`${name} answered and is on: members can link their accounts and sign in through it.`);
    });
  const turnOff = () =>
    void action.run(async (signal) => {
      await memberCall("turnOffIdentityConnection", { ...at, body: {} }, signal);
      onChanged(`${name} is off. The sessions and API tokens that began with it ended.`);
    });
  const remove = () =>
    void action.run(async (signal) => {
      await memberCall("removeIdentityConnection", at, signal);
      onChanged(`${name} was removed.`);
    });
  return (
    <li className="key-row">
      <div className="key-main">
        <strong>
          {name} <Pill tone={state === "on" ? "ok" : "neutral"}>{state === "on" ? "On" : "Off"}</Pill>
        </strong>
        <span className="branch-line">{connection.issuer}</span>
        <span className="branch-line">
          Return address to register at the provider: <code>{connection.return_address}</code>
        </span>
        <span className="branch-line">
          Connected <Time at={connection.created_at} relative={true} />
          {connection.checked_at === undefined ? " · not checked yet" : " · last checked "}
          {connection.checked_at === undefined ? null : <Time at={connection.checked_at} relative={true} />}
        </span>
        <Credentials slug={slug} connection={connection} onDone={() => onChanged(`${name} has new credentials.`)} />
      </div>
      {state === "off" ? (
        <Button onClick={turnOn} busy={action.busy} label={`Check and turn on ${name}`}>
          Check and turn on
        </Button>
      ) : (
        <ConfirmRemove
          name={name}
          busy={action.busy}
          onRemove={turnOff}
          verb="Turn off"
          detail="Everyone who signed in through it is signed out, and the API tokens made on its word end for good. Links stay, for when you turn it on again."
        />
      )}
      <ConfirmRemove
        name={name}
        busy={action.busy}
        onRemove={remove}
        detail="Every member's link to it goes, and the sessions and API tokens that began with it end."
      />
      {action.error === null ? null : <Failure error={action.error} wording={wording} />}
    </li>
  );
}

function AddForm({ slug, onAdded }: { readonly slug: string; readonly onAdded: (name: string) => void }) {
  const [name, setName] = useState("");
  const [issuer, setIssuer] = useState("");
  const [clientId, setClientId] = useState("");
  const secret = useRef<Secret | null>(null);
  const action = useAction();
  const add = () =>
    void action.run(async (signal) => {
      const { data } = await memberCall(
        "addIdentityConnection",
        {
          path: { organization: slug },
          headers: csrf,
          body: {
            name: name.trim(),
            issuer: issuer.trim(),
            client_id: clientId.trim(),
            client_secret: secret.current?.read() ?? "",
          },
        },
        signal,
      );
      secret.current?.clear();
      setName("");
      setIssuer("");
      setClientId("");
      onAdded(data.name);
    });
  const missing = name.trim() === "" || issuer.trim() === "" || clientId.trim() === "";
  return (
    <Card title="Connect a provider">
      <p>
        Any OpenID Connect provider works, such as Authentik, Keycloak or your company's own. Make an application for
        Launchway there first: it gives you the three values below.
      </p>
      <TextField
        label="Name"
        hint="What members read on the sign-in button."
        value={name}
        onChange={setName}
        maxLength={60}
      />
      <TextField
        label="Issuer"
        hint="The provider's address, exactly as it shows it, with its last slash if it has one."
        value={issuer}
        onChange={setIssuer}
        maxLength={256}
      />
      <TextField label="Client ID" value={clientId} onChange={setClientId} maxLength={255} />
      <SecretField
        label="Client secret"
        hint="Stored encrypted, and never shown again."
        handle={secret}
        maxLength={1024}
      />
      <p className="hint">
        It stays off until you give the provider the return address you get next, and turn it on. You are asked for your
        passkey first.
      </p>
      <div className="actions">
        <Button kind="primary" onClick={add} busy={action.busy} disabled={missing}>
          Connect the provider
        </Button>
      </div>
      {action.error === null ? null : (
        <FocusHere>
          <Failure error={action.error} wording={wording} />
        </FocusHere>
      )}
    </Card>
  );
}

function AfterLeaving({ slug }: { readonly slug: string }) {
  const id = useId();
  return (
    <section className="section" aria-labelledby={id}>
      <h2 id={id}>When someone leaves</h2>
      <p>
        Launchway asks the provider only when a person signs in. Someone you disable there can keep a session they have
        open for up to 8 hours, and an API token they made in it until it expires. To end both now, turn the provider
        off here: it ends every session and token made through it, for all members. You can turn it on again.
      </p>
      <p>
        A passkey or an SSH key they added still lets them in. To end everything at once,{" "}
        <Link to={membersAddress(slug)}>remove them from the members</Link>.
      </p>
    </section>
  );
}

function Loaded({ slug }: { readonly slug: string }) {
  const [round, setRound] = useState(0);
  const [notice, setNotice] = useState<string | null>(null);
  const read = useRead(
    useCallback(
      async (signal: AbortSignal) => {
        const { data } = await memberCall("listIdentityConnections", { path: { organization: slug } }, signal);
        return { round, connections: data.connections };
      },
      [slug, round],
    ),
  );
  const changed = (words: string) => {
    setNotice(words);
    setRound(round + 1);
  };
  const connections = read.state === "done" ? read.value.connections : [];
  return (
    <>
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)}>
          {notice}
        </Notice>
      )}
      {read.state === "loading" ? <Loading what="the identity providers" /> : null}
      {read.state === "failed" ? (
        <ErrorState error={read.error} action={<Button onClick={() => setRound(round + 1)}>Try again</Button>} />
      ) : null}
      {read.state === "done" && connections.length === 0 ? (
        <EmptyState title="No provider yet">
          Members sign in with passkeys. Connect a provider and they can use the account they already have there.
        </EmptyState>
      ) : null}
      {connections.length > 0 ? (
        <Focal>
          <ul className="key-list" aria-label="Identity providers">
            {connections.map((c) => (
              <Row key={c.id} slug={slug} connection={c} onChanged={changed} />
            ))}
          </ul>
        </Focal>
      ) : null}
      <Focal on={read.state === "done" && connections.length === 0}>
        <AddForm slug={slug} onAdded={(n) => changed(`${n} is connected, and off. Give it its return address next.`)} />
      </Focal>
      <AfterLeaving slug={slug} />
    </>
  );
}

/** IdentityProviders lists the OpenID Connect providers of the Organization, connects one, turns one on or off, replaces its
 * credentials and removes it. Only an Owner sees them. */
export function IdentityProviders() {
  const session = memberSession.useSession();
  if (session.state !== "signed-in") {
    return null;
  }
  const { me } = session;
  return (
    <Page
      title="Identity providers"
      lead="Let members sign in with the account they already have at your company, beside their passkeys."
    >
      {me.role === "owner" ? (
        <Loaded slug={me.organization.slug} />
      ) : (
        <EmptyState title="Only an Owner manages identity providers">
          You can link your own account at one in your account. Ask an Owner to connect one.
        </EmptyState>
      )}
    </Page>
  );
}

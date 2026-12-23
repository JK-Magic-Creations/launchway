import { useCallback, useState } from "react";
import { Failure } from "../../access/Failure.tsx";
import { memberSession } from "../../access/memberSession.ts";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useAction } from "../../app/useAction.ts";
import { useKeyset } from "../../app/useKeyset.ts";
import { Button } from "../../kit/Button.tsx";
import { Card } from "../../kit/Card.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { FocusHere } from "../../kit/FocusHere.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { SelectField } from "../../kit/SelectField.tsx";
import { ShowMore } from "../../kit/ShowMore.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { Time } from "../../kit/Time.tsx";
import { CopyText } from "../../repositories/shared.tsx";

type Token = Schemas["TokenInfo"];
type Made = Schemas["CreatedToken"];
type Role = Schemas["NewPersonalToken"]["role"];

const roles: readonly { readonly value: Role; readonly label: string }[] = [
  { value: "viewer", label: "Viewer: read, and clone" },
  { value: "reporter", label: "Reporter" },
  { value: "developer", label: "Developer" },
  { value: "maintainer", label: "Maintainer" },
  { value: "billing", label: "Billing" },
  { value: "auditor", label: "Auditor" },
  { value: "people_admin", label: "People administrator" },
  { value: "owner", label: "Owner: everything you can, pushing included" },
];

const lives = [
  { value: "7", label: "7 days" },
  { value: "30", label: "30 days" },
  { value: "90", label: "90 days" },
  { value: "365", label: "1 year" },
] as const;

function NewToken({
  slug,
  own,
  onMade,
}: {
  readonly slug: string;
  readonly own: Schemas["MemberInfo"]["role"];
  readonly onMade: (made: Made) => void;
}) {
  const [name, setName] = useState("");
  const [role, setRole] = useState<Role>("viewer");
  const [days, setDays] = useState<(typeof lives)[number]["value"]>("90");
  const action = useAction();
  const make = () =>
    void action.run(async (signal) => {
      const { data } = await memberCall(
        "createPersonalToken",
        {
          path: { organization: slug },
          headers: csrf,
          body: { name: name.trim(), role, expires_in_days: Number(days) },
        },
        signal,
      );
      setName("");
      onMade(data);
    });
  return (
    <Card title="Make an access token">
      <TextField
        label="Name"
        hint="What it is for, such as the computer or program that uses it."
        value={name}
        onChange={setName}
        maxLength={60}
      />
      <SelectField
        label="What it may do"
        hint="A token never does more than you can. Pushing with Git needs an Owner token."
        value={role}
        choices={own === "owner" ? roles : roles.slice(0, 1)}
        onChange={setRole}
      />
      <SelectField label="Stops working after" value={days} choices={lives} onChange={setDays} />
      <p className="hint">You are asked for your passkey first. The token is shown once, right after you make it.</p>
      <div className="actions">
        <Button kind="primary" onClick={make} busy={action.busy} disabled={name.trim() === ""}>
          Make the token
        </Button>
      </div>
      {action.error === null ? null : (
        <FocusHere>
          <Failure error={action.error} />
        </FocusHere>
      )}
    </Card>
  );
}

function Shown({ made, onDone }: { readonly made: Made; readonly onDone: () => void }) {
  return (
    <FocusHere>
      <Card title={`Your token ${made.name}`} focal={true}>
        {made.token === undefined ? (
          <p>The server did not send its text again, and cannot. Revoke it below and make another.</p>
        ) : (
          <>
            <p>
              <strong>Copy it now.</strong> It is not kept, and cannot be shown again. When Git asks for a password,
              give this token, with any user name.
            </p>
            <div className="clone-line">
              <code className="clone-address">{made.token}</code>
              <CopyText label="Copy the token" text={made.token} />
            </div>
          </>
        )}
        <div className="actions">
          <Button onClick={onDone}>I have it</Button>
        </div>
      </Card>
    </FocusHere>
  );
}

const ended = { expired: "expired", revoked: "revoked" } as const;

function Row({
  slug,
  token,
  onRevoked,
}: {
  readonly slug: string;
  readonly token: Token;
  readonly onRevoked: (name: string) => void;
}) {
  const [asking, setAsking] = useState(false);
  const action = useAction();
  const revoke = () =>
    void action.run(async (signal) => {
      await memberCall(
        "revokeMyToken",
        { path: { organization: slug, token: token.id }, headers: csrf, body: {} },
        signal,
      );
      onRevoked(token.name);
    });
  return (
    <li className="key-row">
      <div className="key-main">
        <strong>{token.name}</strong>
        <span className="branch-line">
          {token.role} · made <Time at={token.created_at} relative={true} /> ·{" "}
          {token.state === "live" ? (
            <>
              expires <Time at={token.expires_at} relative={true} />
            </>
          ) : (
            ended[token.state]
          )}{" "}
          ·{" "}
          {token.last_used_at === undefined ? (
            "never used"
          ) : (
            <>
              last used <Time at={token.last_used_at} relative={true} />
            </>
          )}
        </span>
      </div>
      {token.state !== "live" ? null : asking ? (
        <fieldset className="confirm quiet">
          <legend>{`Revoke ${token.name}?`}</legend>
          <p>Whatever uses it is refused within seconds, and it cannot be brought back.</p>
          <div className="actions">
            <Button kind="danger" onClick={revoke} busy={action.busy}>
              {`Revoke ${token.name}`}
            </Button>
            <Button onClick={() => setAsking(false)}>Keep it</Button>
          </div>
        </fieldset>
      ) : (
        <Button kind="danger" label={`Revoke the token ${token.name}`} onClick={() => setAsking(true)}>
          Revoke
        </Button>
      )}
      {action.error === null ? null : <Failure error={action.error} />}
    </li>
  );
}

function List({ slug, onRevoked }: { readonly slug: string; readonly onRevoked: (name: string) => void }) {
  const load = useCallback(
    async (cursor: string | undefined, signal: AbortSignal) => {
      const { data } = await memberCall(
        "listMyTokens",
        { path: { organization: slug }, query: { ...(cursor === undefined ? {} : { cursor }), limit: 50 } },
        signal,
      );
      return { items: data.items, next: data.next_cursor };
    },
    [slug],
  );
  const read = useKeyset(load);
  if (read.state === "loading") {
    return <Loading what="your access tokens" />;
  }
  if (read.state === "failed") {
    return <ErrorState error={read.error} />;
  }
  if (read.items.length === 0) {
    return <EmptyState title="No access token yet">Make one above to push or pull over HTTPS.</EmptyState>;
  }
  return (
    <>
      <ul className="key-list" aria-label="Your access tokens">
        {read.items.map((t) => (
          <Row key={t.id} slug={slug} token={t} onRevoked={onRevoked} />
        ))}
      </ul>
      <ShowMore
        shown={read.items.length}
        more={read.more}
        reading={read.reading}
        failed={read.failed}
        onMore={read.readMore}
      />
    </>
  );
}

/** Tokens makes, lists and revokes the person's own access tokens. The text of a token is held by this page only until it is put
 * away or left. Making one asks for the passkey again: the server requires it, and the call asks for it. */
export function Tokens() {
  const session = memberSession.useSession();
  const [round, setRound] = useState(0);
  const [made, setMade] = useState<Made | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  if (session.state !== "signed-in") {
    return null;
  }
  const slug = session.me.organization.slug;
  return (
    <Page title="Access tokens" lead="What Git and your programs sign in with over HTTPS, in place of a password.">
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)}>
          {notice}
        </Notice>
      )}
      {made === null ? null : <Shown made={made} onDone={() => setMade(null)} />}
      <Focal on={made === null}>
        <NewToken
          slug={slug}
          own={session.me.role}
          onMade={(m) => {
            setMade(m);
            setNotice(null);
            setRound(round + 1);
          }}
        />
      </Focal>
      <List
        key={round}
        slug={slug}
        onRevoked={(name) => {
          setNotice(`${name} was revoked.`);
          setRound(round + 1);
        }}
      />
    </Page>
  );
}

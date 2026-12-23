import { useCallback, useState } from "react";
import { Failure } from "../../access/Failure.tsx";
import { memberSession } from "../../access/memberSession.ts";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useAction } from "../../app/useAction.ts";
import { useRead } from "../../app/useRead.ts";
import { Button } from "../../kit/Button.tsx";
import { Card } from "../../kit/Card.tsx";
import { FocusHere } from "../../kit/FocusHere.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import { Time } from "../../kit/Time.tsx";

type Asked = Schemas["NewDelegation"];
type Area = NonNullable<Asked["areas"]>[number];

const areaNames: Readonly<Record<Area, string>> = {
  secrets: "secrets: grants, a pipeline's credential, vault entries",
  stations: "Stations: join codes and revoking",
};

/** secretNamed reads STORE:KEY, or vault/STORE:KEY and kubernetes/STORE:KEY for a vault entry; nothing for anything else, a star
 * included, since a named secret is one secret. */
function secretNamed(written: string) {
  const at = written.indexOf(":");
  if (at < 0 || written.includes("*")) {
    return [];
  }
  const [before, key] = [written.slice(0, at), written.slice(at + 1)];
  const slash = before.indexOf("/");
  const kind = slash < 0 ? undefined : before.slice(0, slash);
  const store = before.slice(slash + 1);
  if (store === "" || key === "" || (kind !== undefined && kind !== "vault" && kind !== "kubernetes")) {
    return [];
  }
  return [kind === undefined ? { store, key } : { kind: kind as "vault" | "kubernetes", store, key }];
}

/** asked reads what the command put into the address. Nothing of it is trusted: the server judges all of it again. A secret that
 * cannot be read makes the link no link: to leave it out would widen what is asked. */
export function asked(search: string): {
  readonly organization: string;
  readonly body: Asked;
  readonly broken: boolean;
} {
  const q = new URLSearchParams(search);
  const on = (name: string) => q.get(name) === "1";
  const areas = q.getAll("area").filter((a): a is Area => a === "secrets" || a === "stations");
  const named = q.getAll("secret");
  const secrets = named.flatMap(secretNamed);
  return {
    organization: q.get("organization") ?? "",
    broken: secrets.length !== named.length || areas.length !== q.getAll("area").length,
    body: {
      token_id: q.get("token_id") ?? "",
      ...(on("everything") ? { everything: true } : { areas }),
      ...(secrets.length > 0 ? { secrets } : {}),
      ...(on("anywhere") ? { anywhere: true } : { networks: q.getAll("network") }),
      irreversible: on("irreversible"),
      expires_in_days: Number(q.get("days") ?? "30"),
    },
  };
}

type Token = { readonly name: string; readonly holder: string; readonly state: string };

type ListPage<T> = { readonly items: readonly T[]; readonly next_cursor?: string };

const limit = 200;
const after = (cursor: string | undefined) => (cursor === undefined ? { limit } : { limit, cursor });

/** first reads a list page by page until one of its items is what is looked for. */
async function first<T>(
  page: (cursor: string | undefined) => Promise<ListPage<T>>,
  look: (item: T) => Promise<Token | null>,
): Promise<Token | null> {
  let cursor: string | undefined;
  do {
    const got: ListPage<T> = await page(cursor);
    for (const item of got.items) {
      const found = await look(item);
      if (found !== null) {
        return found;
      }
    }
    cursor = got.next_cursor;
  } while (cursor !== undefined);
  return null;
}

/** findToken asks the server whose the token is: the caller's own first, then each service account's and agent's. */
async function findToken(slug: string, id: string, signal: AbortSignal): Promise<Token | null> {
  const path = { organization: slug };
  const named = (holder: string) => (t: { id: string; name: string; state: string }) =>
    Promise.resolve(t.id === id ? { name: t.name, state: t.state, holder } : null);
  const own = await first(
    async (c) => (await memberCall("listMyTokens", { path, query: after(c) }, signal)).data,
    named("you"),
  );
  if (own !== null) {
    return own;
  }
  return first(
    async (c) => (await memberCall("listServiceAccounts", { path, query: after(c) }, signal)).data,
    (account) =>
      first(
        async (c) =>
          (
            await memberCall(
              "listServiceAccountTokens",
              { path: { ...path, account: account.id }, query: after(c) },
              signal,
            )
          ).data,
        named(`${account.kind === "agent" ? "the agent" : "the service account"} ${account.name}`),
      ),
  );
}

function Said({ body, token }: { readonly body: Asked; readonly token: Token }) {
  return (
    <dl>
      <dt>The token</dt>
      <dd>{`${token.name}, held by ${token.holder} (${token.state})`}</dd>
      <dd>
        <code>{body.token_id}</code>
      </dd>
      <dt>It may decide</dt>
      <dd>
        {body.everything === true
          ? "everything a delegation can cover, within what you may do at the time"
          : (body.areas ?? []).map((a) => areaNames[a]).join("; ")}
      </dd>
      <dt>Secrets</dt>
      <dd>
        {body.secrets === undefined
          ? "none is named, so it decides about no secret"
          : `only these stores and keys, for every pipeline of the Organization: ${body.secrets.map((s) => `${s.kind === undefined ? "" : `${s.kind} `}${s.store}:${s.key}`).join(", ")}`}
      </dd>
      <dt>What cannot be undone</dt>
      <dd>{body.irreversible === true ? "also allowed" : "not allowed"}</dd>
      <dt>From</dt>
      <dd>
        {body.anywhere === true ? "any address: whoever has the token has this" : (body.networks ?? []).join(", ")}
      </dd>
      <dt>For</dt>
      <dd>{`${body.expires_in_days ?? 30} days. Signing out does not end it.`}</dd>
    </dl>
  );
}

function Ask({ slug, body }: { readonly slug: string; readonly body: Asked }) {
  const load = useCallback((signal: AbortSignal) => findToken(slug, body.token_id, signal), [slug, body.token_id]);
  const read = useRead(load);
  const [made, setMade] = useState<Schemas["Delegation"] | null>(null);
  const action = useAction();
  if (made !== null) {
    return (
      <FocusHere>
        <Card title="Done">
          <p>
            The token may decide for you until <Time at={made.expires_at} />. To end it:{" "}
            <code>launchway access end-all-delegations</code>
          </p>
        </Card>
      </FocusHere>
    );
  }
  if (read.state === "loading") {
    return <p>Looking up the token…</p>;
  }
  if (read.state === "failed") {
    return <Failure error={read.error} />;
  }
  if (read.value === null) {
    return (
      <Card title="There is no such token">
        <p>It is not a token of yours, or of a service account or agent you can see. Nothing was made.</p>
      </Card>
    );
  }
  const confirm = () =>
    void action.run(async (signal) => {
      const { data } = await memberCall(
        "createDelegation",
        { path: { organization: slug }, headers: csrf, body },
        signal,
      );
      setMade(data);
    });
  return (
    <Card title="What you would allow">
      <Said body={body} token={read.value} />
      <p className="hint">
        If you last used your passkey more than 5 minutes ago, you are asked for it before anything is made.
      </p>
      <div className="actions">
        <Button kind="primary" onClick={confirm} busy={action.busy}>
          Allow it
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

/** Delegate is the one page where a person confirms, with a passkey, the delegation a command prepared. */
export function Delegate() {
  const session = memberSession.useSession();
  if (session.state !== "signed-in") {
    return null;
  }
  const slug = session.me.organization.slug;
  const { organization, body, broken } = asked(window.location.search);
  return (
    <Page
      title="Let a token decide for you"
      lead="Read it all. If whatever holds the token is tricked, it can do all of this."
    >
      <Focal on={true}>
        {organization !== slug ? (
          <Card title="This link is for another Organization">
            <p>{`You are signed in to ${slug}. Sign in to ${organization || "the Organization of the link"} and open it again.`}</p>
          </Card>
        ) : broken ? (
          <Card title="This link cannot be read">
            <p>A secret or an area in it is not written as one. Nothing was made. Run the command again.</p>
          </Card>
        ) : (
          <Ask slug={slug} body={body} />
        )}
      </Focal>
    </Page>
  );
}

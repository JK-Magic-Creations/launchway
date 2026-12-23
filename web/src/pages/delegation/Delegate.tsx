import { useState } from "react";
import { Failure } from "../../access/Failure.tsx";
import { memberSession } from "../../access/memberSession.ts";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useAction } from "../../app/useAction.ts";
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

/** asked reads what the command put into the address. Nothing of it is trusted: the server judges all of it again. */
export function asked(search: string): { readonly organization: string; readonly body: Asked } {
  const q = new URLSearchParams(search);
  const on = (name: string) => q.get(name) === "1";
  const areas = q.getAll("area").filter((a): a is Area => a === "secrets" || a === "stations");
  const secrets = q.getAll("secret").flatMap((s) => {
    const at = s.indexOf(":");
    return at > 0 ? [{ store: s.slice(0, at), key: s.slice(at + 1) }] : [];
  });
  return {
    organization: q.get("organization") ?? "",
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

function Said({ body }: { readonly body: Asked }) {
  return (
    <dl>
      <dt>The token</dt>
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
        for every pipeline of the Organization
        {body.secrets === undefined
          ? ", for any secret that is granted already"
          : `, within these stores and keys: ${body.secrets.map((s) => `${s.store}:${s.key}`).join(", ")}`}
      </dd>
      <dt>What cannot be undone</dt>
      <dd>{body.irreversible === true ? "also allowed" : "not allowed"}</dd>
      <dt>From</dt>
      <dd>
        {body.anywhere === true ? "any address: whoever has the token has this" : (body.networks ?? []).join(", ")}
      </dd>
      <dt>For</dt>
      <dd>{`${body.expires_in_days ?? 30} days`}</dd>
    </dl>
  );
}

/** Delegate is the one page where a person confirms, with a passkey, the delegation a command prepared. */
export function Delegate() {
  const session = memberSession.useSession();
  const [made, setMade] = useState<Schemas["Delegation"] | null>(null);
  const action = useAction();
  if (session.state !== "signed-in") {
    return null;
  }
  const slug = session.me.organization.slug;
  const { organization, body } = asked(window.location.search);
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
    <Page
      title="Let a token decide for you"
      lead="Read it all. If whatever holds the token is tricked, it can do all of this."
    >
      <Focal on={true}>
        {organization !== slug ? (
          <Card title="This link is for another Organization">
            <p>{`You are signed in to ${slug}. Sign in to ${organization || "the Organization of the link"} and open it again.`}</p>
          </Card>
        ) : made !== null ? (
          <FocusHere>
            <Card title="Done">
              <p>
                The token may decide for you until <Time at={made.expires_at} />. To end it:{" "}
                <code>launchway access end-all-delegations</code>
              </p>
            </Card>
          </FocusHere>
        ) : (
          <Card title="What you would allow">
            <Said body={body} />
            <p className="hint">You are asked for your passkey before anything is made.</p>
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
        )}
      </Focal>
    </Page>
  );
}

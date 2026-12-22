import { useCallback, useId, useState } from "react";
import { Failure, type Wording } from "../../access/Failure.tsx";
import { memberSession, useOrganizationSlug } from "../../access/memberSession.ts";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import { linkThrough, providersOf } from "../../access/providerTrip.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useAction } from "../../app/useAction.ts";
import { useRead } from "../../app/useRead.ts";
import { Button } from "../../kit/Button.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { Icon } from "../../kit/Icon.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { Time } from "../../kit/Time.tsx";
import { ConfirmRemove } from "../keys/ConfirmRemove.tsx";

type Identity = Schemas["MemberIdentity"];

const unlinkWording: Wording = {
  conflict: {
    title: "This account cannot be unlinked",
    advice: "It is your only way to sign in. Add a passkey first.",
  },
  not_found: { title: "This account is unlinked already", advice: "The server no longer has the link." },
};

function Row({ identity, onUnlinked }: { readonly identity: Identity; readonly onUnlinked: () => void }) {
  const action = useAction();
  const unlink = () =>
    void action.run(async (signal) => {
      await memberCall("removeMemberIdentity", { path: { identity: identity.id }, headers: csrf }, signal);
      onUnlinked();
    });
  return (
    <li className="row">
      <div className="row-line">
        <Icon name="link" />
        <div className="row-main">
          <h3 className="row-title">
            {identity.name} {identity.state === "off" ? <Pill tone="warn">Turned off</Pill> : null}
          </h3>
          <p className="row-meta">
            {identity.issuer} · linked <Time at={identity.linked_at} relative={true} />
          </p>
        </div>
        <ConfirmRemove
          name={identity.name}
          busy={action.busy}
          onRemove={unlink}
          verb="Unlink"
          detail="It signs you in no more. Sessions and API tokens that began with it end, this one too if it did."
        />
      </div>
      {action.error === null ? null : <Failure error={action.error} wording={unlinkWording} />}
    </li>
  );
}

function Linkable({ providers }: { readonly providers: readonly Schemas["SignInProvider"][] }) {
  const action = useAction();
  return (
    <>
      <p>Link your account at a provider to sign in with it too. You sign in there once more to show it is yours.</p>
      <div className="actions">
        {providers.map((p) => (
          <Button
            key={p.connection}
            busy={action.busy}
            onClick={() => void action.run((signal) => linkThrough(p.connection, "/account", signal))}
          >
            {`Link ${p.name}`}
          </Button>
        ))}
      </div>
      {action.error === null ? null : <Failure error={action.error} />}
    </>
  );
}

/** Identities lists the person's accounts at the identity providers of the Organization, links one and unlinks one. It is not drawn
 * while the Organization has no provider and the person no link: there is nothing to do. */
export function Identities() {
  const slug = useOrganizationSlug() ?? "";
  const heading = useId();
  const [round, setRound] = useState(0);
  const [notice, setNotice] = useState<string | null>(null);
  const read = useRead(
    useCallback(
      async (signal: AbortSignal) => {
        const [mine, all] = await Promise.all([
          memberCall("listMemberIdentities", {}, signal),
          providersOf(slug, signal),
        ]);
        const linked = new Set(mine.data.identities.map((i) => i.connection));
        return { round, linked: mine.data.identities, free: all.filter((p) => !linked.has(p.connection)) };
      },
      [slug, round],
    ),
  );
  if (read.state === "done" && read.value.linked.length === 0 && read.value.free.length === 0 && notice === null) {
    return null;
  }
  const unlinked = (name: string) => {
    setNotice(`${name} was unlinked.`);
    setRound(round + 1);
    // The session may have been one that began there.
    void memberSession.recheck();
  };
  return (
    <section className="section" aria-labelledby={heading}>
      <h2 id={heading}>Linked accounts</h2>
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)} focus={true}>
          {notice}
        </Notice>
      )}
      {read.state === "loading" ? <Loading what="your linked accounts" /> : null}
      {read.state === "failed" ? (
        <ErrorState error={read.error} action={<Button onClick={() => setRound(round + 1)}>Try again</Button>} />
      ) : null}
      {read.state === "done" && read.value.linked.length > 0 ? (
        <ul className="rows" aria-label="Linked accounts">
          {read.value.linked.map((i) => (
            <Row key={i.id} identity={i} onUnlinked={() => unlinked(i.name)} />
          ))}
        </ul>
      ) : null}
      {read.state === "done" && read.value.free.length > 0 ? <Linkable providers={read.value.free} /> : null}
    </section>
  );
}

import { useCallback, useId, useState } from "react";
import { Failure, type Wording } from "../../access/Failure.tsx";
import { trailAddress } from "../../access/memberSession.ts";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useAction } from "../../app/useAction.ts";
import { useKeyset } from "../../app/useKeyset.ts";
import { Icon } from "../../kit/Icon.tsx";
import { Link } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { ShowMore } from "../../kit/ShowMore.tsx";
import { Time } from "../../kit/Time.tsx";
import { ConfirmRemove } from "../keys/ConfirmRemove.tsx";

type Former = Schemas["FormerMember"];

const pageSize = 20;

const forgetWording: Wording = {
  organization_suspended: {
    title: "The Organization is suspended",
    advice: "It can be read and not changed until its operator resumes it.",
  },
  not_found: { title: "This name is gone already", advice: "Read the list again." },
};

function Row({ slug, former, onForgotten }: { slug: string; former: Former; onForgotten: () => void }) {
  const action = useAction();
  const forget = () =>
    void action.run(async (signal) => {
      await memberCall(
        "forgetFormerMember",
        { path: { organization: slug, member: former.id }, headers: csrf },
        signal,
      );
      onForgotten();
    });
  return (
    <li className="row">
      <div className="row-line">
        <Icon name="user" />
        <div className="row-main">
          <h3 className="row-title">{former.name}</h3>
          <p className="row-meta">
            Left <Time at={former.left_at} relative={true} />.{" "}
            <Link to={`${trailAddress(slug)}?actor=${former.id}`}>What they did</Link>
          </p>
        </div>
        <div className="row-actions">
          <ConfirmRemove
            name={former.name}
            busy={action.busy}
            onRemove={forget}
            verb="Forget"
            detail="Their name is deleted and cannot be brought back. The audit trail keeps what they did, by their member id."
          />
        </div>
      </div>
      {action.error === null ? null : <Failure error={action.error} wording={forgetWording} />}
    </li>
  );
}

function List({ slug, onForgotten }: { readonly slug: string; readonly onForgotten: () => void }) {
  const list = useKeyset(
    useCallback(
      async (cursor: string | undefined, signal: AbortSignal) => {
        const { data } = await memberCall(
          "listFormerMembers",
          { path: { organization: slug }, query: { ...(cursor === undefined ? {} : { cursor }), limit: pageSize } },
          signal,
        );
        return { items: data.items, next: data.next_cursor };
      },
      [slug],
    ),
  );
  if (list.state === "loading") {
    return <Loading what="the former members" />;
  }
  if (list.state === "failed") {
    return <Failure error={list.error} />;
  }
  if (list.items.length === 0) {
    return <p className="muted">Nobody has left, or the names are gone.</p>;
  }
  return (
    <>
      <ul className="rows" aria-label="Former members">
        {list.items.map((f) => (
          <Row key={f.id} slug={slug} former={f} onForgotten={onForgotten} />
        ))}
      </ul>
      <ShowMore
        shown={list.items.length}
        more={list.more}
        reading={list.reading}
        failed={list.failed}
        onMore={list.readMore}
      />
    </>
  );
}

/** FormerMembers is who left the Organization in the last year, so that an Owner can tell whose work the audit trail names, and where one
 * of them is forgotten sooner. */
export function FormerMembers({ slug }: { readonly slug: string }) {
  const heading = useId();
  const [round, setRound] = useState(0);
  const [notice, setNotice] = useState<string | null>(null);
  return (
    <section className="section" aria-labelledby={heading}>
      <h2 id={heading}>Former members</h2>
      <p className="muted">
        The audit trail names people by their member id. The names of those who left are kept here for 365 days.
      </p>
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)} focus={true}>
          {notice}
        </Notice>
      )}
      <List
        key={round}
        slug={slug}
        onForgotten={() => {
          setNotice("The name is deleted.");
          setRound((r) => r + 1);
        }}
      />
    </section>
  );
}

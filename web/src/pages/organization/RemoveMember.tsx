import { useCallback, useState } from "react";
import { Failure, type Wording } from "../../access/Failure.tsx";
import { trailAddress } from "../../access/memberSession.ts";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useAction } from "../../app/useAction.ts";
import { useKeyset } from "../../app/useKeyset.ts";
import { Button } from "../../kit/Button.tsx";
import { FocusHere } from "../../kit/FocusHere.tsx";
import { Link } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { ShowMore } from "../../kit/ShowMore.tsx";
import { useQuestion } from "./useQuestion.ts";
import { called } from "./words.ts";

type Made = Schemas["Made"];

const pageSize = 20;

const removeWording: Wording = {
  conflict: {
    title: "The Organization needs an Owner who can sign in",
    advice: "Make another member an Owner first, one who has a passkey.",
  },
  organization_suspended: {
    title: "The Organization is suspended",
    advice: "It can be read and not changed until its operator resumes it.",
  },
  not_found: { title: "This member is gone", advice: "Somebody removed them already. Read the list again." },
};

const madeWords: Readonly<Record<Made["kind"], string>> = {
  service_account: "Service account",
  deploy_key: "Deploy key",
  station_pool: "Station pool",
};

/** placeOf is where a person sees the thing: its page, or what the audit trail says of it when it has none. */
function placeOf(slug: string, made: Made): string {
  switch (made.kind) {
    case "deploy_key":
      return "/deploy-keys";
    case "station_pool":
      return "/stations";
    default:
      return `${trailAddress(slug)}?target=${made.id}`;
  }
}

/** Stays lists what the member made, which goes on without them. */
function Stays({ slug, member }: { readonly slug: string; readonly member: string }) {
  const [unrecorded, setUnrecorded] = useState(false);
  const load = useCallback(
    async (cursor: string | undefined, signal: AbortSignal) => {
      const { data } = await memberCall(
        "listMadeByMember",
        {
          path: { organization: slug, member },
          query: { ...(cursor === undefined ? {} : { cursor }), limit: pageSize },
        },
        signal,
      );
      setUnrecorded(data.unrecorded);
      return { items: data.items, next: data.next_cursor };
    },
    [slug, member],
  );
  const list = useKeyset(load);
  if (list.state === "loading") {
    return <Loading what="what they made" />;
  }
  if (list.state === "failed") {
    return <Failure error={list.error} />;
  }
  return (
    <>
      {list.items.length === 0 ? (
        <p>No service account, deploy key or Station pool is recorded as made by them.</p>
      ) : (
        <>
          <p>This stays, and goes on working. Look at each: they may know its secret.</p>
          <ul aria-label="What stays">
            {list.items.map((made) => (
              <li key={made.id}>
                {madeWords[made.kind]} <Link to={placeOf(slug, made)}>{made.name}</Link>
              </li>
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
      )}
      {unrecorded ? (
        <p className="muted">
          For some service accounts or Station pools of {slug} the maker is not recorded.{" "}
          <Link to={`${trailAddress(slug)}?actor=${member}`}>See what they did in the audit trail</Link>.
        </p>
      ) : null}
    </>
  );
}

/** RemoveMember removes a member, after saying what ends, what stays, and what happens to their passkeys. */
export function RemoveMember({
  slug,
  member,
  you,
  onRemoved,
}: {
  readonly slug: string;
  readonly member: Schemas["MemberInfo"];
  readonly you: boolean;
  readonly onRemoved: () => void;
}) {
  const { asking, ask, close, opener } = useQuestion();
  const action = useAction();
  const who = you ? "yourself" : called(member);
  if (!asking) {
    return (
      <div ref={opener}>
        <Button kind="danger" onClick={ask} label={`Remove member ${called(member)}`}>
          Remove
        </Button>
      </div>
    );
  }
  const remove = () =>
    void action.run(async (signal) => {
      await memberCall("removeMember", { path: { organization: slug, member: member.id }, headers: csrf }, signal);
      onRemoved();
    });
  return (
    <FocusHere>
      <fieldset className="confirm quiet">
        <legend>{`Remove ${who} from ${slug}?`}</legend>
        <p>
          At once, on every server: their sessions, API tokens and Git access to {slug} end, over HTTPS and SSH, and so
          do the invitations they made.
        </p>
        <p>
          If they are in no other Organization, their passkeys and SSH keys are deleted after a day. To come back they
          need a new invitation.
        </p>
        <Stays slug={slug} member={member.id} />
        <div className="actions">
          <Button kind="danger" onClick={remove} busy={action.busy}>
            {`Remove ${who}`}
          </Button>
          <Button onClick={close}>No, keep them</Button>
        </div>
        <p className="muted">You may be asked to use your passkey first.</p>
        {action.error === null ? null : (
          <FocusHere>
            <Failure error={action.error} wording={removeWording} />
          </FocusHere>
        )}
      </fieldset>
    </FocusHere>
  );
}

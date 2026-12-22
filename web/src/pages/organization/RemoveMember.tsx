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
import { ConfirmRevoke } from "../stations/ConfirmRevoke.tsx";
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
  service_token: "Token of a service account",
  deploy_key: "Deploy key",
  station_pool: "Station pool",
  station: "Station",
  identity_connection: "Identity provider",
};

/** placeOf is where a person sees the thing: its page, or what the audit trail says of it when it has none. */
function placeOf(slug: string, made: Made): string {
  switch (made.kind) {
    case "deploy_key":
      return "/deploy-keys";
    case "station_pool":
    case "station":
      return "/stations";
    case "identity_connection":
      return "/identity-providers";
    default:
      return `${trailAddress(slug)}?target=${made.id}`;
  }
}

const revokeWording: Wording = {
  not_found: { title: "This Station is gone", advice: "Somebody revoked it already." },
};

/** BroughtStation is a Station that joined with the member's code. It has no name, so its id and its pool are said, and it can be
 * revoked here: it does not stop because they leave. */
function BroughtStation({ slug, station }: { readonly slug: string; readonly station: Made }) {
  const action = useAction();
  const [revoked, setRevoked] = useState(false);
  const revoke = () =>
    void action.run(async (signal) => {
      await memberCall("revokeStation", { path: { organization: slug, station: station.id }, headers: csrf }, signal);
      setRevoked(true);
    });
  return (
    <>
      {madeWords.station} <code>{station.id}</code> in the pool <Link to={placeOf(slug, station)}>{station.name}</Link>{" "}
      {revoked ? (
        <span role="status">It is revoked.</span>
      ) : (
        <ConfirmRevoke station={station.id} busy={action.busy} onRevoke={revoke} />
      )}
      {action.error === null ? null : <Failure error={action.error} wording={revokeWording} />}
    </>
  );
}

const allRecorded = { things: false, codes: false };

/** useMade reads what the member made, a page at a time, and whether the maker of some things was not recorded. */
function useMade(slug: string, member: string) {
  const [unrecorded, setUnrecorded] = useState(allRecorded);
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
      setUnrecorded({ things: data.unrecorded, codes: data.unrecorded_join_codes });
      return { items: data.items, next: data.next_cursor };
    },
    [slug, member],
  );
  return { list: useKeyset(load), unrecorded };
}

/** Stays lists what the member made, which goes on without them. When it could not be read it says so, and offers to go on all the same. */
function Stays({
  slug,
  member,
  made: { list, unrecorded },
  unseen,
  onUnseen,
}: {
  readonly slug: string;
  readonly member: string;
  readonly made: ReturnType<typeof useMade>;
  /** Whether the reader chose to go on without the list. */
  readonly unseen: boolean;
  readonly onUnseen: () => void;
}) {
  if (list.state === "loading") {
    return <Loading what="what they made" />;
  }
  if (list.state === "failed") {
    return (
      <>
        <Failure error={list.error} />
        <p>
          What they made could not be read, so you do not see here what stays and goes on working. They may know its
          secrets.
        </p>
        {unseen ? (
          <p role="status">You go on without the list. Look for what they made afterward.</p>
        ) : (
          <Button onClick={onUnseen}>Go on without the list</Button>
        )}
      </>
    );
  }
  return (
    <>
      {list.items.length === 0 ? (
        <p>Nothing that stays is recorded as made by them.</p>
      ) : (
        <>
          <p>This stays, and goes on working. Look at each: they may know its secret.</p>
          <ul aria-label="What stays">
            {list.items.map((thing) => (
              <li key={thing.id}>
                {thing.kind === "station" ? (
                  <BroughtStation slug={slug} station={thing} />
                ) : (
                  <>
                    {madeWords[thing.kind]} <Link to={placeOf(slug, thing)}>{thing.name}</Link>
                  </>
                )}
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
      {unrecorded.things ? (
        <p className="muted">
          For some service accounts, Station pools or Stations of {slug} the maker is not recorded.{" "}
          <Link to={`${trailAddress(slug)}?actor=${member}`}>See what they did in the audit trail</Link>.
        </p>
      ) : null}
      {unrecorded.codes ? (
        <p className="muted">
          Some join codes that are still open have no recorded maker, so they do not end with this removal. They run out
          within 7 days. Until then check that you know each new <Link to="/stations">Station</Link>.
        </p>
      ) : null}
    </>
  );
}

type Asked = {
  readonly slug: string;
  readonly member: Schemas["MemberInfo"];
  readonly you: boolean;
  readonly onRemoved: () => void;
};

/** RemoveMember removes a member, after saying what ends, what stays, and what happens to their passkeys. */
export function RemoveMember(props: Asked) {
  const { asking, ask, close, opener } = useQuestion();
  if (asking) {
    return <Question {...props} onClose={close} />;
  }
  return (
    <div ref={opener}>
      <Button kind="danger" onClick={ask} label={`Remove member ${called(props.member)}`}>
        Remove
      </Button>
    </div>
  );
}

/** Question asks before the removal. Its button waits until what stays was read, or the reader said to go on without it. */
function Question({ slug, member, you, onRemoved, onClose }: Asked & { readonly onClose: () => void }) {
  const action = useAction();
  const made = useMade(slug, member.id);
  const [unseen, setUnseen] = useState(false);
  const who = you ? "yourself" : called(member);
  const ready = made.list.state === "done" || (made.list.state === "failed" && unseen);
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
          Within two seconds, on every server: their sessions, API tokens and Git access to {slug} end, over HTTPS and
          SSH, and so do the invitations they made and the join codes they issued.
        </p>
        <p>
          Copies they have already cloned stay with them. If they are in no other Organization, their passkeys and SSH
          keys are deleted after a day. To come back they need a new invitation.
        </p>
        <Stays slug={slug} member={member.id} made={made} unseen={unseen} onUnseen={() => setUnseen(true)} />
        <div className="actions">
          <Button kind="danger" onClick={remove} busy={action.busy} disabled={!ready}>
            {`Remove ${who}`}
          </Button>
          <Button onClick={onClose}>No, keep them</Button>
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

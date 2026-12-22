import { useCallback, useEffect, useId, useRef, useState } from "react";
import { Failure, type Wording } from "../../access/Failure.tsx";
import { memberSession, membersAddress } from "../../access/memberSession.ts";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useParam } from "../../app/router.ts";
import { useAction } from "../../app/useAction.ts";
import { useKeyset } from "../../app/useKeyset.ts";
import { Button } from "../../kit/Button.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { FocusHere } from "../../kit/FocusHere.tsx";
import { Icon } from "../../kit/Icon.tsx";
import { Link } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { SelectField } from "../../kit/SelectField.tsx";
import { ShowMore } from "../../kit/ShowMore.tsx";
import { Time } from "../../kit/Time.tsx";
import { FormerMembers } from "./FormerMembers.tsx";
import { Invitations } from "./Invitations.tsx";
import { RemoveMember } from "./RemoveMember.tsx";
import { useQuestion } from "./useQuestion.ts";
import { called, type Role, roles, roleWords } from "./words.ts";

type Member = Schemas["MemberInfo"];

const pageSize = 50;

const originWords: Readonly<Record<Member["origin"], string>> = {
  first_owner: "Accepted the first Owner's invitation",
  invited: "Accepted a member's invitation",
  host: "Made by the host's command",
  invited: "Accepted a member's invitation",
};

const stateWords: Readonly<Record<Member["state"], string>> = { active: "Active" };

const roleWording: Wording = {
  conflict: {
    title: "The last Owner keeps the role",
    advice: "An Organization always has an Owner. Make another member an Owner first.",
  },
  organization_suspended: {
    title: "The Organization is suspended",
    advice: "It can be read and not changed until its operator resumes it.",
  },
  not_found: { title: "This member is gone", advice: "Read the list again." },
};

const listWording: Wording = {
  not_found: {
    title: "No Organization with this slug is open to you",
    advice:
      "You are signed in to another Organization, or the slug is not right. A slug that no Organization has looks the same.",
  },
};

/** ChangeRole gives a member another role, after asking which. */
function ChangeRole({
  slug,
  member,
  onChanged,
}: {
  readonly slug: string;
  readonly member: Member;
  readonly onChanged: (role: Role) => void;
}) {
  const { asking, ask, close, opener } = useQuestion();
  const [role, setRole] = useState<Role>(member.role);
  const action = useAction();
  const choices = useRef<HTMLFieldSetElement>(null);
  useEffect(() => {
    if (asking) {
      choices.current?.querySelector("select")?.focus();
    }
  }, [asking]);

  if (!asking) {
    return (
      <div ref={opener}>
        <Button onClick={ask} label={`Change role of member ${called(member)}`}>
          Change role
        </Button>
      </div>
    );
  }
  const save = () =>
    void action.run(async (signal) => {
      await memberCall(
        "changeMemberRole",
        { path: { organization: slug, member: member.id }, headers: csrf, body: { role } },
        signal,
      );
      onChanged(role);
    });
  return (
    <fieldset className="confirm quiet" ref={choices}>
      <legend>{`Role of member ${called(member)}`}</legend>
      <SelectField label="Role" value={role} choices={roles} onChange={setRole} />
      {member.role === "owner" && role !== "owner" ? (
        <p>
          Their API tokens end, and so do the open invitations they made and the join codes they issued. A new role does
          not bring them back.
        </p>
      ) : null}
      <p>Every server uses the new role within two seconds. You may be asked to use your passkey first.</p>
      <div className="actions">
        <Button kind="primary" onClick={save} busy={action.busy} disabled={role === member.role}>
          Give this role
        </Button>
        <Button onClick={close}>Keep it</Button>
      </div>
      {action.error === null ? null : (
        <FocusHere>
          <Failure error={action.error} wording={roleWording} />
        </FocusHere>
      )}
    </fieldset>
  );
}

function Row({
  slug,
  member,
  you,
  manage,
  onChanged,
  onRemoved,
}: {
  readonly slug: string;
  readonly member: Member;
  readonly you: boolean;
  readonly manage: boolean;
  readonly onChanged: (role: Role) => void;
  readonly onRemoved: () => void;
}) {
  const byHost = member.origin === "host";
  return (
    <li className="row">
      <div className="row-line">
        <Icon name="user" />
        <div className="row-main">
          <h3 className="row-title">{member.name ?? (you ? "You" : "A member")}</h3>
          <p className="row-meta">
            Joined <Time at={member.joined_at} relative={true} />
          </p>
          {manage && byHost ? (
            <p className="row-meta">Made by the host's command: they cannot be removed or given another role here.</p>
          ) : null}
        </div>
        <div className="row-pills">
          {you ? <Pill tone="info">You</Pill> : null}
          <Pill tone={member.role === "owner" ? "ok" : "neutral"}>{roleWords[member.role]}</Pill>
        </div>
        {manage && !byHost ? (
          <div className="row-actions">
            <ChangeRole slug={slug} member={member} onChanged={onChanged} />
            <RemoveMember slug={slug} member={member} you={you} onRemoved={onRemoved} />
          </div>
        ) : null}
      </div>
      <details className="row-details">
        <summary>Details</summary>
        <dl className="details">
          <dt>Member id</dt>
          <dd>
            <code>{member.id}</code>
          </dd>
          <dt>Joined</dt>
          <dd>
            <Time at={member.joined_at} />
          </dd>
          <dt>How</dt>
          <dd>{originWords[member.origin]}</dd>
          <dt>State</dt>
          <dd>{stateWords[member.state]}</dd>
        </dl>
      </details>
    </li>
  );
}

function List({
  slug,
  me,
  onChanged,
}: {
  readonly slug: string;
  readonly me: Schemas["MemberMe"];
  readonly onChanged: (message: string) => void;
}) {
  const load = useCallback(
    async (cursor: string | undefined, signal: AbortSignal) => {
      const { data } = await memberCall(
        "listMembers",
        { path: { organization: slug }, query: { ...(cursor === undefined ? {} : { cursor }), limit: pageSize } },
        signal,
      );
      return { items: data.items, next: data.next_cursor };
    },
    [slug],
  );
  const list = useKeyset(load);
  if (list.state === "loading") {
    return <Loading what="the members" />;
  }
  if (list.state === "failed") {
    return <Failure error={list.error} wording={listWording} />;
  }
  // Only an Owner holds the permission to give roles: the page offers it to them, and the server decides.
  const manage = me.role === "owner";
  return (
    <>
      <ul className="rows">
        {list.items.map((m) => (
          <Row
            key={m.id}
            slug={slug}
            member={m}
            you={m.id === me.member}
            manage={manage}
            onChanged={(role) => onChanged(`${m.name ?? "The member"} is ${roleWords[role]} now.`)}
            onRemoved={() => onChanged(`${m.name ?? "The member"} is removed.`)}
          />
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

/** Members lists the members of the Organization the person is signed in to, a page at a time, each with its role, and lets an
 * Owner give a member another role, remove one and invite others. A member is shown by the name they go by in this Organization only. */
export function Members() {
  const slug = useParam("slug");
  const session = memberSession.useSession();
  const [round, setRound] = useState(0);
  const [notice, setNotice] = useState<string | null>(null);
  const headingId = useId();
  // The frame draws this page only for a signed-in person.
  if (session.state !== "signed-in") {
    return null;
  }
  const mine = session.me.organization.slug;
  return (
    <Page
      title="Members"
      lead={`The members of ${session.me.organization.slug} and their roles.`}
      help="A member is a person's place in this Organization: the same person can be a member of several Organizations with the same passkeys, and no Organization sees the others. An Owner invites people, gives the roles and removes members; the last Owner always stays. Each change is recorded in the Organization's ledger."
    >
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)} focus={true}>
          {notice}
        </Notice>
      )}
      <Focal>
        <section className="section" aria-labelledby={headingId}>
          <h2 id={headingId} className="visually-hidden">
            The members
          </h2>
          {slug !== mine ? (
            <EmptyState title="This is not your Organization">
              You are signed in to {session.me.organization.slug}.{" "}
              <Link to={membersAddress(mine)}>Open its members</Link>.
            </EmptyState>
          ) : (
            <List
              key={round}
              slug={slug}
              me={session.me}
              onChanged={(message) => {
                setNotice(message);
                setRound((r) => r + 1);
                void memberSession.recheck();
              }}
            />
          )}
        </section>
      </Focal>
      {slug === mine && session.me.role === "owner" ? (
        <>
          <Invitations slug={slug} />
          <FormerMembers key={round} slug={slug} />
        </>
      ) : null}
    </Page>
  );
}

import { useCallback, useEffect, useId, useRef, useState } from "react";
import { Failure, type Wording } from "../../access/Failure.tsx";
import {
  forgetOrganization,
  memberSession,
  rememberOrganization,
  useOrganizationSlug,
} from "../../access/memberSession.ts";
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
import { Notice } from "../../kit/Notice.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { type Choice, SelectField } from "../../kit/SelectField.tsx";
import { ShowMore } from "../../kit/ShowMore.tsx";
import { Time } from "../../kit/Time.tsx";
import { slugError } from "../slug.ts";
import { roleWords } from "./words.ts";

type Member = Schemas["MemberInfo"];
type Role = Member["role"];

const pageSize = 50;

const roles: readonly Choice<Role>[] = [
  { value: "owner", label: roleWords.owner },
  { value: "viewer", label: roleWords.viewer },
];

const originWords: Readonly<Record<Member["origin"], string>> = {
  first_owner: "Accepted the first Owner's invitation",
  host: "Made by the host's command",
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
  const [asking, setAsking] = useState(false);
  const [role, setRole] = useState<Role>(member.role);
  const action = useAction();
  const opener = useRef<HTMLDivElement>(null);
  const choices = useRef<HTMLFieldSetElement>(null);
  const asked = useRef(false);
  useEffect(() => {
    // The focus goes into the question when it opens, and back to its opener when it closes.
    if (asking) {
      asked.current = true;
      choices.current?.querySelector("select")?.focus();
    } else if (asked.current) {
      opener.current?.querySelector("button")?.focus();
    }
  }, [asking]);

  if (!asking) {
    return (
      <div ref={opener}>
        <Button onClick={() => setAsking(true)} label={`Change role of member ${member.id}`}>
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
      <legend>{`Role of member ${member.id}`}</legend>
      <SelectField label="Role" value={role} choices={roles} onChange={setRole} />
      <p>Every server uses the new role within two seconds. You may be asked to use your passkey first.</p>
      <div className="actions">
        <Button kind="primary" onClick={save} busy={action.busy} disabled={role === member.role}>
          Give this role
        </Button>
        <Button onClick={() => setAsking(false)}>Keep it</Button>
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
}: {
  readonly slug: string;
  readonly member: Member;
  readonly you: boolean;
  readonly manage: boolean;
  readonly onChanged: (role: Role) => void;
}) {
  return (
    <li className="row">
      <div className="row-line">
        <Icon name="user" />
        <div className="row-main">
          <h3 className="row-title">{you ? "You" : "A member"}</h3>
          <p className="row-meta">
            Joined <Time at={member.joined_at} relative={true} />
          </p>
        </div>
        <div className="row-pills">
          {you ? <Pill tone="info">You</Pill> : null}
          <Pill tone={member.role === "owner" ? "ok" : "neutral"}>{roleWords[member.role]}</Pill>
        </div>
        {manage ? (
          <div className="row-actions">
            <ChangeRole slug={slug} member={member} onChanged={onChanged} />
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
      // The server answered for this slug: it is the Organization of the person's session.
      rememberOrganization(slug);
      return { items: data.items, next: data.next_cursor };
    },
    [slug],
  );
  const list = useKeyset(load);
  const notFound = list.state === "failed" && list.error.kind === "not_found";
  useEffect(() => {
    // A slug the server does not know for this session is not its Organization's: the page asks for it again.
    if (notFound) {
      forgetOrganization(slug);
    }
  }, [notFound, slug]);
  if (list.state === "loading") {
    return <Loading what="the members" />;
  }
  if (list.state === "failed") {
    return (
      <Failure
        error={list.error}
        wording={listWording}
        action={
          list.error.kind === "not_found" ? (
            <p>
              <Link to="/organization">Name your Organization</Link>
            </p>
          ) : null
        }
      />
    );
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
            onChanged={(role) => onChanged(`The member is ${roleWords[role]} now.`)}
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
 * Owner give a member another role. A member is never shown as a person: only its id, role and when it joined. */
export function Members() {
  const slug = useParam("slug");
  const session = memberSession.useSession();
  const confirmed = useOrganizationSlug() === slug;
  const [round, setRound] = useState(0);
  const [notice, setNotice] = useState<string | null>(null);
  const headingId = useId();
  // The frame draws this page only for a signed-in person.
  if (session.state !== "signed-in") {
    return null;
  }
  const bad = slugError(slug) !== null;
  return (
    <Page
      title="Members"
      lead={confirmed ? `The members of ${slug} and their roles.` : "The members of your Organization and their roles."}
      help="A member is a person's place in this Organization: the same person can be a member of several Organizations with the same passkeys, and no Organization sees the others. An Owner gives the roles; the last Owner always keeps theirs. Each change is recorded in the Organization's ledger."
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
          {bad ? (
            <EmptyState title="No Organization has this slug">
              A slug is lower-case letters and digits in words joined by dashes.{" "}
              <Link to="/organization">Name your Organization</Link>.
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
    </Page>
  );
}

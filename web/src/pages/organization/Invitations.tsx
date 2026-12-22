import { type FormEvent, useCallback, useId, useState } from "react";
import { Failure, type Wording } from "../../access/Failure.tsx";
import { csrf, memberCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { useAction } from "../../app/useAction.ts";
import { useRead } from "../../app/useRead.ts";
import { Button } from "../../kit/Button.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { FocusHere } from "../../kit/FocusHere.tsx";
import { Icon } from "../../kit/Icon.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { SelectField } from "../../kit/SelectField.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { Time } from "../../kit/Time.tsx";
import { ConfirmRemove } from "../keys/ConfirmRemove.tsx";
import { ShowLink } from "../ShowLink.tsx";
import { invitee, longestMemberName, type Role, roles, roleWords } from "./words.ts";

type Invitation = Schemas["MemberInvitation"];
type Issued = Schemas["IssuedMemberInvitation"];

const inviteWording: Wording = {
  organization_suspended: {
    title: "The Organization is suspended",
    advice: "It can be read and not changed until its operator resumes it.",
  },
  not_found: {
    title: "This invitation is gone",
    advice: "It was accepted, withdrawn or replaced. Read the page again.",
  },
};

/** InviteForm names a person and their role, and makes the invitation. */
function InviteForm({
  slug,
  onIssued,
  onClose,
}: {
  readonly slug: string;
  readonly onIssued: (issued: Issued) => void;
  readonly onClose: () => void;
}) {
  const [name, setName] = useState("");
  const [role, setRole] = useState<Role>("viewer");
  const [checked, setChecked] = useState(false);
  const action = useAction();
  const heading = useId();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setChecked(true);
    if (name.trim() === "") {
      return;
    }
    void action.run(async (signal) => {
      const { data } = await memberCall(
        "inviteMember",
        { path: { organization: slug }, headers: csrf, body: { name: name.trim(), role } },
        signal,
      );
      onIssued(data);
    });
  };
  return (
    <FocusHere>
      <form onSubmit={submit} noValidate={true} aria-labelledby={heading}>
        <h3 id={heading}>Invite someone</h3>
        <TextField
          label="Name"
          hint="What the other members call them. They can change it."
          value={name}
          onChange={setName}
          maxLength={longestMemberName}
          {...(checked && name.trim() === "" ? { error: "Enter the name." } : {})}
        />
        <SelectField
          label="Role"
          hint="An Owner manages everything, the members too. A Viewer reads."
          value={role}
          choices={roles}
          onChange={setRole}
        />
        <div className="actions">
          <Button kind="primary" submit={true} busy={action.busy}>
            Make the invitation
          </Button>
          <Button onClick={onClose}>Cancel</Button>
        </div>
        <p className="muted">You may be asked to use your passkey first.</p>
        {action.error === null ? null : <Failure error={action.error} wording={inviteWording} />}
      </form>
    </FocusHere>
  );
}

/** Given shows the link of an invitation just made, once. */
function Given({ issued, onDone }: { readonly issued: Issued; readonly onDone: () => void }) {
  const { invitation, link, note } = issued;
  return (
    <FocusHere label={`The link for ${invitee(invitation)}`}>
      <h3>{`Give the link to ${invitee(invitation)}`}</h3>
      <p>
        Give it by a way only they read, such as a call or an end-to-end encrypted message: whoever opens it first can
        join as {roleWords[invitation.role]}. It works once, until <Time at={invitation.expires_at} />.
      </p>
      {link === undefined ? (
        <p>{note}</p>
      ) : (
        <ShowLink link={link}>
          It is not shown again. If it is lost, or reaches anyone else, make a new link below: this one stops working.
        </ShowLink>
      )}
      <div className="actions">
        <Button onClick={onDone}>Done</Button>
      </div>
    </FocusHere>
  );
}

function Row({
  slug,
  invitation,
  onIssued,
  onWithdrawn,
}: {
  readonly slug: string;
  readonly invitation: Invitation;
  readonly onIssued: (issued: Issued) => void;
  readonly onWithdrawn: () => void;
}) {
  const { id, role, expires_at } = invitation;
  const name = invitee(invitation);
  const action = useAction();
  const at = { path: { organization: slug, invitation: id }, headers: csrf } as const;
  const reissue = () =>
    void action.run(async (signal) =>
      onIssued((await memberCall("reissueInvitation", { ...at, body: {} }, signal)).data),
    );
  const withdraw = () =>
    void action.run(async (signal) => {
      await memberCall("withdrawInvitation", at, signal);
      onWithdrawn();
    });
  const over = Date.parse(expires_at) <= Date.now();
  return (
    <li className="row">
      <div className="row-line">
        <Icon name="user" />
        <div className="row-main">
          <h3 className="row-title">{name}</h3>
          <p className="row-meta">
            {over ? "Ended " : "Ends "}
            <Time at={expires_at} relative={true} />
          </p>
        </div>
        <div className="row-pills">
          {over ? <Pill tone="warn">Ended</Pill> : null}
          <Pill tone={role === "owner" ? "ok" : "neutral"}>{roleWords[role]}</Pill>
        </div>
        <div className="row-actions">
          <Button onClick={reissue} busy={action.busy} label={`Make a new link for ${name}`}>
            New link
          </Button>
          <ConfirmRemove
            name={`the invitation of ${name}`}
            busy={action.busy}
            onRemove={withdraw}
            verb="Withdraw"
            detail="Its link stops working. You can invite them again."
          />
        </div>
      </div>
      {action.error === null ? null : <Failure error={action.error} wording={inviteWording} />}
    </li>
  );
}

/** Invitations is where an Owner invites a person, and sees who was invited and has not joined: each with a new link when the first was
 * lost, and a way to withdraw it. */
export function Invitations({ slug }: { readonly slug: string }) {
  const heading = useId();
  const [round, setRound] = useState(0);
  const [asking, setAsking] = useState(false);
  const [issued, setIssued] = useState<Issued | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const read = useRead(
    useCallback(
      async (signal: AbortSignal) => {
        const { data } = await memberCall("listInvitations", { path: { organization: slug } }, signal);
        return { round, invitations: data.invitations };
      },
      [slug, round],
    ),
  );
  const again = () => setRound((r) => r + 1);
  const give = (i: Issued) => {
    setNotice(null);
    setAsking(false);
    setIssued(i);
    again();
  };
  return (
    <section className="section" aria-labelledby={heading}>
      <h2 id={heading}>Invitations</h2>
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)} focus={true}>
          {notice}
        </Notice>
      )}
      {issued === null ? null : <Given key={issued.invitation.id} issued={issued} onDone={() => setIssued(null)} />}
      {asking ? <InviteForm slug={slug} onIssued={give} onClose={() => setAsking(false)} /> : null}
      {asking || issued !== null ? null : (
        <div className="actions">
          <Button kind="primary" onClick={() => setAsking(true)}>
            Invite someone
          </Button>
        </div>
      )}
      {read.state === "loading" ? <Loading what="the invitations" /> : null}
      {read.state === "failed" ? (
        <ErrorState error={read.error} action={<Button onClick={again}>Try again</Button>} />
      ) : null}
      {read.state === "done" && read.value.invitations.length === 0 ? (
        <p className="muted">No invitation is waiting for an answer.</p>
      ) : null}
      {read.state === "done" && read.value.invitations.length > 0 ? (
        <ul className="rows" aria-label="Invitations">
          {read.value.invitations.map((i) => (
            <Row
              key={i.id}
              slug={slug}
              invitation={i}
              onIssued={give}
              onWithdrawn={() => {
                setIssued(null);
                setNotice(`The invitation of ${invitee(i)} is withdrawn: its link works no more.`);
                again();
              }}
            />
          ))}
        </ul>
      ) : null}
    </section>
  );
}

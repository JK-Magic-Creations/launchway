import {
  createContext,
  type FormEvent,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { Failure, type Wording } from "../../access/Failure.tsx";
import { csrf, operatorCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { ApiError } from "../../api/http.ts";
import { useParam } from "../../app/router.ts";
import { useAction } from "../../app/useAction.ts";
import { useRead } from "../../app/useRead.ts";
import { Button } from "../../kit/Button.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { FocusHere } from "../../kit/FocusHere.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { Link } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { PageHeader } from "../../kit/PageHeader.tsx";
import { type Choice, SelectField } from "../../kit/SelectField.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { Time } from "../../kit/Time.tsx";
import { Invitation } from "./NewOrganization.tsx";
import { StatePill } from "./Organizations.tsx";
import { reasonWords } from "./words.ts";

type Info = Schemas["OrganizationInfo"];
type Reason = Schemas["StepReason"]["reason"];

const stateWording: Wording = {
  conflict: {
    title: "Its state does not allow this now",
    advice: "It changed since this page read it, or it is being deleted. Read it again.",
  },
  not_found: { title: "This Organization is gone", advice: "The server no longer has it." },
};

const reissueWording: Wording = {
  has_members: {
    title: "It has a member already",
    advice: "A first Owner's invitation is issued only while it has no member. Its Owners invite the others.",
  },
};

const ownersWording: Wording = {
  conflict: { title: "Its Owners cannot be shown now", advice: "It is being deleted, or is deleted." },
};

const deleteWording: Wording = {
  conflict: { title: "It cannot be deleted from its state", advice: "Its deletion has begun already. Read it again." },
  deletion_refused: {
    title: "The deletion was refused",
    advice: "A part that keeps something of the Organization refused it now. Nothing changed. The detail says why.",
  },
  invalid_request: {
    title: "The slug did not match",
    advice: "The slug typed is not this Organization's. Nothing changed.",
  },
};

const suspendReasons: readonly Choice<Reason>[] = (
  ["billing", "abuse", "security", "legal", "owner_request", "maintenance"] as const
).map((r) => ({ value: r, label: reasonWords[r] }));
const resumeReasons: readonly Choice<Reason>[] = (["resolved", "billing", "owner_request", "maintenance"] as const).map(
  (r) => ({ value: r, label: reasonWords[r] }),
);

/** ReadAgain reads the Organization again, from the server, in place of what the page holds. */
const ReadAgain = createContext<() => void>(() => undefined);

/** Refusal shows why an action did not complete, and takes the focus so that the keyboard goes on from it. When the
 * Organization changed since the page read it, it offers to read it again. */
function Refusal({ error, wording }: { readonly error: unknown; readonly wording: Wording }) {
  const again = useContext(ReadAgain);
  const changed = error instanceof ApiError && error.kind === "conflict";
  return (
    <FocusHere>
      <Failure
        error={error}
        wording={wording}
        action={
          changed ? (
            <div className="actions">
              <Button onClick={again}>Read it again</Button>
            </div>
          ) : null
        }
      />
    </FocusHere>
  );
}

/** Summary is what the operator may know of the Organization. */
function Summary({ organization }: { readonly organization: Info }) {
  return (
    <section className="panel" aria-label="Summary">
      <dl className="details">
        <dt>State</dt>
        <dd>
          <StatePill state={organization.state} />
        </dd>
        <dt>Slug</dt>
        <dd>
          <code>{organization.slug}</code>
        </dd>
        <dt>Created</dt>
        <dd>
          <Time at={organization.created_at} />
        </dd>
      </dl>
      <details className="row-details">
        <summary>Details</summary>
        <dl className="details">
          <dt>Organization id</dt>
          <dd>
            <code>{organization.id}</code>
          </dd>
        </dl>
      </details>
    </section>
  );
}

/** Step suspends an active Organization or resumes a suspended one, for a reason of the contract's closed list. */
function Step({ organization, onChanged }: { readonly organization: Info; readonly onChanged: (o: Info) => void }) {
  const suspending = organization.state === "active";
  const [reason, setReason] = useState<Reason>(suspending ? "billing" : "resolved");
  const action = useAction();
  const headingId = useId();
  const act = () =>
    void action.run(async (signal) => {
      const input = { path: { id: organization.id }, headers: csrf, body: { reason } };
      const { data } = suspending
        ? await operatorCall("suspendOrganization", input, signal)
        : await operatorCall("resumeOrganization", input, signal);
      onChanged(data);
    });
  return (
    <section className="panel" aria-labelledby={headingId}>
      <h2 id={headingId}>{suspending ? "Suspend" : "Resume"}</h2>
      <p className="muted">
        {suspending
          ? "A suspended Organization can be read and not changed. Its members can still sign in and out. It can be resumed."
          : "It is suspended: it can be read and not changed. Resuming lets its members change it again."}
      </p>
      <SelectField
        label="Reason"
        hint="The reason is recorded in the installation's trail and in the Organization's ledger."
        value={reason}
        choices={suspending ? suspendReasons : resumeReasons}
        onChange={setReason}
      />
      <div className="actions">
        <Button onClick={act} busy={action.busy}>
          {suspending ? "Suspend the Organization" : "Resume the Organization"}
        </Button>
      </div>
      {action.error === null ? null : <Refusal error={action.error} wording={stateWording} />}
    </section>
  );
}

/** Reissue voids the first Owner's invitation and issues a new one, while the Organization has no member. */
function Reissue({ organization }: { readonly organization: Info }) {
  const [issued, setIssued] = useState<Schemas["InvitationLink"] | null>(null);
  const action = useAction();
  const headingId = useId();
  const issue = () =>
    void action.run(async (signal) => {
      const { data } = await operatorCall(
        "reissueOwnerInvitation",
        { path: { id: organization.id }, headers: csrf, body: {} },
        signal,
      );
      setIssued(data);
    });
  return (
    <section className="panel" aria-labelledby={headingId}>
      <h2 id={headingId}>First Owner's invitation</h2>
      <p className="muted">
        While it has no member, issue a new invitation if the last one was lost, leaked or ran out. The earlier link
        stops working.
      </p>
      {issued === null ? (
        <div className="actions">
          <Button onClick={issue} busy={action.busy}>
            Issue a new invitation
          </Button>
        </div>
      ) : (
        <FocusHere label="The new invitation">
          <Invitation invitation={issued} slug={organization.slug} />
        </FocusHere>
      )}
      {action.error === null ? null : <Refusal error={action.error} wording={reissueWording} />}
    </section>
  );
}

function OwnerList({ slug, owners }: { readonly slug: string; readonly owners: readonly string[] }) {
  if (owners.length === 0) {
    return <p>It has no Owner yet: nobody has accepted its first Owner's invitation.</p>;
  }
  return (
    <ul className="rows">
      {owners.map((id) => (
        <li key={id} className="row">
          <p className="row-title">
            Owner <code>{id}</code>
          </p>
          <pre className="command">
            <code>{`server recovery-code -organization ${slug} -member ${id} -reason lost_passkeys`}</code>
          </pre>
        </li>
      ))}
    </ul>
  );
}

/** Owners shows the member ids of the Organization's Owners, and nothing else of its members: what the host needs to print a
 * recovery code for an Owner who lost every passkey. Seeing them is recorded in the trail and in the Organization's ledger. */
function Owners({ organization }: { readonly organization: Info }) {
  const [owners, setOwners] = useState<readonly string[] | null>(null);
  const action = useAction();
  const headingId = useId();
  const show = () =>
    void action.run(async (signal) => {
      const { data } = await operatorCall(
        "listOrganizationOwners",
        { path: { id: organization.id }, headers: csrf, body: {} },
        signal,
      );
      setOwners(data.owners);
    });
  return (
    <section className="panel" aria-labelledby={headingId}>
      <h2 id={headingId}>Owners who lost every passkey</h2>
      <p className="muted">
        Only the host gives an Owner back their access: someone who can run commands there prints a recovery code for
        the Owner's member id. Showing the ids is recorded in the installation's trail and in the Organization's ledger.
      </p>
      {owners === null ? (
        <div className="actions">
          <Button onClick={show} busy={action.busy}>
            Show the Owners' member ids
          </Button>
        </div>
      ) : (
        <FocusHere label="The Owners' member ids">
          <OwnerList slug={organization.slug} owners={owners} />
        </FocusHere>
      )}
      <p className="muted">
        The Owner then opens <Link to="/recover">Recover access with a host code</Link>, pastes the code and registers a
        new passkey. The code works once, for ten minutes.
      </p>
      {action.error === null ? null : <Refusal error={action.error} wording={ownersWording} />}
    </section>
  );
}

/** Delete begins the deletion of the Organization, after the operator types its slug again. There is no undo. */
function Delete({ organization, onBegun }: { readonly organization: Info; readonly onBegun: (o: Info) => void }) {
  const [asking, setAsking] = useState(false);
  const [typed, setTyped] = useState("");
  const action = useAction();
  const headingId = useId();
  const opener = useRef<HTMLDivElement>(null);
  const question = useRef<HTMLFormElement>(null);
  const asked = useRef(false);
  useEffect(() => {
    // The focus goes into the question when it opens, and back to the opener when it is put away.
    if (asking) {
      asked.current = true;
      question.current?.querySelector("input")?.focus();
    } else if (asked.current) {
      opener.current?.querySelector("button")?.focus();
    }
  }, [asking]);
  const slug = typed.trim();
  const matches = slug === organization.slug;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (slug === "") {
      return;
    }
    // What was typed is sent: the server deletes only when it is this Organization's slug.
    void action.run(async (signal) => {
      const { data } = await operatorCall(
        "beginOrganizationDeletion",
        { path: { id: organization.id }, headers: csrf, body: { slug } },
        signal,
      );
      onBegun(data.organization);
    });
  };
  return (
    <section className="panel" aria-labelledby={headingId}>
      <h2 id={headingId}>Delete</h2>
      <p className="muted">
        It stops being served at once and every session of its members ends; then its keys are destroyed and everything
        it kept is removed. There is no undo.
      </p>
      {asking ? (
        <form className="confirm" onSubmit={submit} noValidate={true} ref={question}>
          <TextField
            label={`Type ${organization.slug} to confirm`}
            hint="The slug, typed again, so that a wrong Organization is never deleted."
            value={typed}
            onChange={setTyped}
            maxLength={40}
            {...(typed !== "" && !matches ? { error: "This is not its slug." } : {})}
          />
          <div className="actions">
            <Button kind="danger" submit={true} busy={action.busy} disabled={slug === ""}>
              Delete the Organization
            </Button>
            <Button
              onClick={() => {
                setAsking(false);
                setTyped("");
                action.clear();
              }}
            >
              Keep it
            </Button>
          </div>
          {action.error === null ? null : <Refusal error={action.error} wording={deleteWording} />}
        </form>
      ) : (
        <div className="actions" ref={opener}>
          <Button kind="danger" onClick={() => setAsking(true)}>
            Begin deletion
          </Button>
        </div>
      )}
    </section>
  );
}

function DeletionState({ id, onAgain }: { readonly id: string; readonly onAgain: () => void }) {
  const load = useCallback(
    async (signal: AbortSignal) => (await operatorCall("getOrganizationDeletion", { path: { id } }, signal)).data,
    [id],
  );
  const read = useRead(load);
  if (read.state === "loading") {
    return <Loading what="how far the deletion is" />;
  }
  const again = (
    <div className="actions">
      <Button onClick={onAgain}>Check again</Button>
    </div>
  );
  if (read.state === "failed") {
    return <ErrorState error={read.error} action={again} />;
  }
  if (read.value.done) {
    return <p>Deleted: every part erased what it kept, and its keys are destroyed.</p>;
  }
  return (
    <>
      <p>Under way: nobody can sign in to it, and the sweep is removing what it kept and destroying its keys.</p>
      {again}
    </>
  );
}

/** Deletion follows a deletion that has begun, until it is done. */
function Deletion({ organization }: { readonly organization: Info }) {
  const [round, setRound] = useState(0);
  const headingId = useId();
  return (
    <section className="panel" aria-labelledby={headingId}>
      <h2 id={headingId}>Deletion</h2>
      <DeletionState key={round} id={organization.id} onAgain={() => setRound((r) => r + 1)} />
    </section>
  );
}

function Loaded({ first }: { readonly first: Info }) {
  const [organization, setOrganization] = useState(first);
  const [notice, setNotice] = useState<string | null>(null);
  const changed = (o: Info, message: string) => {
    setOrganization(o);
    setNotice(message);
  };
  const live = organization.state === "active" || organization.state === "suspended";
  return (
    <>
      <PageHeader
        title={organization.slug}
        lead="An Organization of this installation: you see its slug, state and times, never its name, members or content."
        help="Suspending stops its members from changing anything until it is resumed. Deleting ends every session at once and removes everything it kept, with no undo. Every step needs your passkey from the last five minutes and is recorded in the installation's trail; the Organization's ledger records its suspension, resumption and invitations."
      />
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)} focus={true}>
          {notice}
        </Notice>
      )}
      <Summary organization={organization} />
      {live ? (
        <>
          <Step
            key={organization.state}
            organization={organization}
            onChanged={(o) =>
              changed(
                o,
                o.state === "suspended" ? "The Organization is suspended." : "The Organization is active again.",
              )
            }
          />
          <Reissue organization={organization} />
          <Owners organization={organization} />
          <Delete
            organization={organization}
            onBegun={(o) => changed(o, "The deletion has begun. Nobody can sign in to it any more.")}
          />
        </>
      ) : (
        <Deletion organization={organization} />
      )}
    </>
  );
}

const readWording: Wording = {
  not_found: { title: "No Organization has this id", advice: "Check the address, or open it from the list." },
};

const uuidForm = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

function Read({ id }: { readonly id: string }) {
  const [round, setRound] = useState(0);
  return (
    <ReadAgain.Provider value={() => setRound((r) => r + 1)}>
      <ReadOnce key={round} id={id} />
    </ReadAgain.Provider>
  );
}

function ReadOnce({ id }: { readonly id: string }) {
  const load = useCallback(
    async (signal: AbortSignal) => (await operatorCall("getOrganization", { path: { id } }, signal)).data,
    [id],
  );
  const read = useRead(load);
  if (read.state === "done") {
    return <Loaded first={read.value} />;
  }
  return (
    <Missing>
      {read.state === "loading" ? (
        <Loading what="the Organization" />
      ) : (
        <Failure error={read.error} wording={readWording} />
      )}
    </Missing>
  );
}

function Missing({ children }: { readonly children: ReactNode }) {
  return (
    <>
      <PageHeader title="Organization" />
      {children}
      <p>
        <Link to="/operator/organizations">Back to the Organizations</Link>
      </p>
    </>
  );
}

/** Organization is the operator's page of one Organization: what they may know of it, and what they may do to it. An address
 * whose id is not an id names no Organization, and nothing is asked of the server. */
export function Organization() {
  const id = useParam("id");
  if (!uuidForm.test(id)) {
    return (
      <Missing>
        <EmptyState title="No Organization has this id">Check the address, or open it from the list.</EmptyState>
      </Missing>
    );
  }
  return <Read id={id} />;
}

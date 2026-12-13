import { type FormEvent, useEffect, useId, useRef, useState } from "react";
import { acceptInvitation } from "../../access/ceremony.ts";
import { Failure, type Wording } from "../../access/Failure.tsx";
import { memberSession, rememberOrganization } from "../../access/memberSession.ts";
import { csrf, operatorCall } from "../../access/operatorCall.ts";
import { CeremonyProgress } from "../../access/progress.tsx";
import { useCeremony } from "../../access/useCeremony.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { ApiError } from "../../api/http.ts";
import { useAction } from "../../app/useAction.ts";
import { Button } from "../../kit/Button.tsx";
import { Link, navigate } from "../../kit/Link.tsx";
import { PageHeader } from "../../kit/PageHeader.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { Time } from "../../kit/Time.tsx";
import { passkeysAvailable } from "../../webauthn/passkeys.ts";
import { acceptWording, invitationOfLink } from "../invitation.ts";
import { slugError } from "../slug.ts";
import { organizationAddress, StatePill } from "./Organizations.tsx";

type Created = Schemas["CreatedOrganization"];
type InvitationLink = Schemas["InvitationLink"];

/** The longest display name the server takes. */
const longestName = 100;

const createWording: Wording = {
  already_exists: {
    title: "This slug is taken",
    advice: "Another Organization has it. Choose another slug.",
  },
  invalid_request: {
    title: "The slug or the name cannot be used",
    advice:
      "The slug may be one the installation keeps for itself, or the name too long. Change them, then create again.",
  },
};

/** slugFrom suggests a slug for a display name: its letters and digits, in lower case, in words joined by dashes. */
function slugFrom(name: string): string {
  const words = name
    .normalize("NFKD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, " ")
    .trim()
    .split(" ")
    .filter((w) => w !== "");
  const slug = words.join("-").replace(/^[0-9-]+/, "");
  return slug.slice(0, 40).replace(/-+$/, "");
}

/** keyFor is the idempotency key of a creation: one for each slug while the form is open, so a retry after an answer that did
 * not arrive returns the same Organization and never makes a second. */
function keyFor(keys: Map<string, string>, slug: string): string {
  const known = keys.get(slug);
  if (known !== undefined) {
    return known;
  }
  const key = `web-${crypto.randomUUID()}`;
  keys.set(slug, key);
  return key;
}

/** CreateForm takes the display name and the slug of a new Organization, and creates it. The name is sealed under the
 * Organization's own key: the operator never reads it again. */
export function CreateForm({ onCreated }: { readonly onCreated: (created: Created) => void }) {
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [slugTouched, setSlugTouched] = useState(false);
  const [checked, setChecked] = useState(false);
  const keys = useRef(new Map<string, string>());
  const action = useAction();
  const shownSlug = slugTouched ? slug : slugFrom(name);
  const refused = action.error instanceof ApiError ? action.error.violations : [];
  // A field the server refused says why on the field itself, until it is changed.
  const said = (field: string) => refused.find((v) => v.pointer.split("/").at(-1) === field)?.message ?? null;
  const nameError = name.trim() === "" ? "Enter the name." : said("name");
  const badSlug = slugError(shownSlug) ?? said("slug");

  const submit = (e: FormEvent) => {
    e.preventDefault();
    setChecked(true);
    if (name.trim() === "" || slugError(shownSlug) !== null) {
      return;
    }
    void action.run(async (signal) => {
      const body = { name: name.trim(), slug: shownSlug, key: keyFor(keys.current, shownSlug) };
      onCreated((await operatorCall("createOrganization", { headers: csrf, body }, signal)).data);
    });
  };

  return (
    <form onSubmit={submit} noValidate={true}>
      <TextField
        label="Name"
        hint="How its people see it. Only its people read it: you do not, once it is created."
        value={name}
        onChange={(v) => {
          setName(v);
          action.clear();
        }}
        maxLength={longestName}
        autoComplete="organization"
        spellCheck={true}
        {...((checked || refused.length > 0) && nameError !== null ? { error: nameError } : {})}
      />
      <TextField
        label="Slug"
        hint="The short name in its addresses and the one its people sign in with: lower-case letters and digits, in words joined by dashes. It never changes."
        value={shownSlug}
        onChange={(v) => {
          setSlugTouched(true);
          setSlug(v.trim().toLowerCase());
          action.clear();
        }}
        maxLength={40}
        {...((checked || refused.length > 0) && badSlug !== null ? { error: badSlug } : {})}
      />
      <div className="actions">
        <Button kind="primary" submit={true} busy={action.busy}>
          Create the Organization
        </Button>
      </div>
      <p className="muted">You may be asked to use your passkey first.</p>
      {action.error === null ? null : <Failure error={action.error} wording={createWording} />}
    </form>
  );
}

/** BecomeOwner accepts the first Owner's invitation in this browser, for an operator who is also the Organization's Owner: a
 * second passkey, of a person, apart from the operator's own, and a session of its own. It uses up the only invitation, and no
 * operation invites anyone else yet, so it is asked for on purpose, after saying so. Then it opens the Organization. */
function BecomeOwner({ invitation, slug }: { readonly invitation: string; readonly slug: string }) {
  const [asking, setAsking] = useState(false);
  const ceremony = useCeremony();
  const person = memberSession.useSession();
  const [notKept, setNotKept] = useState(false);
  const question = useRef<HTMLFieldSetElement>(null);
  useEffect(() => {
    if (asking) {
      question.current?.focus();
    }
  }, [asking]);
  const accept = () =>
    void ceremony.run(async (step, signal) => {
      setNotKept(false);
      await acceptInvitation(invitation, step, signal);
      const s = await memberSession.read(signal);
      if (s.state === "signed-in") {
        rememberOrganization(slug);
        navigate(`/o/${slug}/members`);
      } else if (s.state === "signed-out") {
        setNotKept(true);
      }
    });
  const at = ceremony.stopped?.at;
  if (!passkeysAvailable()) {
    return null;
  }
  if (!asking) {
    return (
      <p className="muted">
        Are you its Owner yourself?{" "}
        <Button kind="quiet" onClick={() => setAsking(true)}>
          Become its Owner yourself
        </Button>
      </p>
    );
  }
  return (
    <fieldset className="confirm" ref={question} tabIndex={-1}>
      <legend>Become its Owner yourself?</legend>
      <ul>
        <li>
          You become its Owner, with a second passkey registered here for you as a person. Your operator passkey stays
          apart.
        </li>
        <li>The invitation is used: the link stops working, for anyone you gave it to as well.</li>
        <li>
          Nobody else can join it until its Owners can invite members, which this installation does not offer yet.
        </li>
        {person.state === "signed-in" ? (
          <li>You are signed in to an Organization in this browser: that session ends.</li>
        ) : null}
      </ul>
      <div className="actions">
        <Button kind="danger" onClick={accept} busy={ceremony.step !== null}>
          Use the invitation myself
        </Button>
        <Button onClick={() => setAsking(false)}>Keep it for someone else</Button>
      </div>
      <CeremonyProgress step={ceremony.step} done={null} />
      {ceremony.stopped === null ? null : (
        <Failure
          error={ceremony.stopped.error}
          {...(at === "starting" || at === "finishing" ? { wording: acceptWording[at] } : {})}
        />
      )}
      {notKept ? (
        <div className="state error" role="alert">
          <h2>This browser did not keep the session</h2>
          <p>
            You are the Owner, but the browser did not keep the sign-in. Allow cookies for this site, then{" "}
            <Link to="/organization/sign-in">sign in to the Organization</Link>.
          </p>
        </div>
      ) : null}
    </fieldset>
  );
}

/** GiveLink shows the invitation's link, for the person who will be the Owner. */
function GiveLink({
  invitation,
  slug,
  shown,
  onShown,
}: {
  readonly invitation: InvitationLink;
  readonly slug: string;
  readonly shown: boolean;
  readonly onShown: () => void;
}) {
  const [copied, setCopied] = useState<"yes" | "no" | null>(null);
  const linkId = useId();
  const copy = () => {
    // A browser that gives the page no clipboard, as on an address that is not secure, is a copy that failed.
    Promise.resolve()
      .then(() => navigator.clipboard.writeText(invitation.link))
      .then(
        () => setCopied("yes"),
        () => setCopied("no"),
      );
  };
  return (
    <div className="choice">
      <h3>Give the link to its Owner</h3>
      <p>
        Give it by a way only they read, such as a call or an end-to-end encrypted message, and tell them the slug{" "}
        <code>{slug}</code>: they sign in with it later. Whoever opens the link first becomes the Owner. It works once,
        until <Time at={invitation.expires_at} />.
      </p>
      {shown ? (
        <>
          <p id={linkId} className="command">
            <code>{invitation.link}</code>
          </p>
          <div className="actions">
            <Button kind="primary" onClick={copy}>
              Copy the link
            </Button>
            <p className="muted" role="status">
              {copied === "yes"
                ? "Copied. Clear it from the clipboard once it is sent."
                : copied === "no"
                  ? "Not copied: select the link and copy it."
                  : ""}
            </p>
          </div>
          <p className="muted">
            It is not shown again once you leave this page. If it is lost, or reaches anyone else, issue a new one on
            the Organization's page: the earlier link stops working.
          </p>
        </>
      ) : (
        <div className="actions">
          <Button kind="primary" onClick={onShown}>
            Show the link
          </Button>
        </div>
      )}
    </div>
  );
}

/** Invitation hands an Organization to its first Owner: the link, for the person who will be, first; becoming its Owner in this
 * browser second, asked for on purpose, and gone once the link was shown, since it would void a link given away. */
export function Invitation({ invitation, slug }: { readonly invitation: InvitationLink; readonly slug: string }) {
  const [shown, setShown] = useState(false);
  const secret = invitationOfLink(invitation.link);
  return (
    <div className="choices">
      <GiveLink invitation={invitation} slug={slug} shown={shown} onShown={() => setShown(true)} />
      {secret === null || shown ? null : <BecomeOwner invitation={secret} slug={slug} />}
    </div>
  );
}

/** Handover is what follows a creation: the Organization, and its first Owner's invitation when the server issued one. */
export function Handover({ created }: { readonly created: Created }) {
  const { organization, invitation } = created;
  const headingId = useId();
  return (
    <section className="section" aria-labelledby={headingId}>
      <div className="section-head">
        <h2 id={headingId}>
          <code>{organization.slug}</code> is created
        </h2>
        <p className="muted">
          <StatePill state={organization.state} /> <Link to={organizationAddress(organization.id)}>Open its page</Link>
        </p>
      </div>
      {invitation === undefined ? (
        <p>
          It has a member already, so no invitation was issued: its Owners invite the others. Nothing else was created.
        </p>
      ) : (
        <>
          <p>Hand it to its first Owner. Until someone accepts the invitation, it has no member.</p>
          <Invitation invitation={invitation} slug={organization.slug} />
        </>
      )}
    </section>
  );
}

/** CreateOrganization makes an Organization and hands it to its first Owner. */
export function CreateOrganization() {
  const [created, setCreated] = useState<Created | null>(null);
  return (
    <>
      <PageHeader
        title="Create an Organization"
        lead="Name it, choose its slug, then hand it to its first Owner."
        help="An Organization is a walled space for a team: its pipelines, its people and its records. You create it and receive one invitation for its first Owner; after that, its Owners run it, and you see only its slug, state and times. The creation is recorded in the installation's trail and in the Organization's own ledger."
      />
      {created === null ? <CreateForm onCreated={setCreated} /> : <Handover created={created} />}
      <p>
        <Link to="/operator/organizations">Back to the Organizations</Link>
      </p>
    </>
  );
}

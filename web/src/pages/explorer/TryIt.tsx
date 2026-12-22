import { type FormEvent, type ReactNode, useEffect, useId, useMemo, useRef, useState } from "react";
import { Failure } from "../../access/Failure.tsx";
import { memberSession, useMemberId, useOrganizationSlug } from "../../access/memberSession.ts";
import { signInAddress } from "../../access/returnPath.ts";
import { useSession } from "../../access/session.ts";
import { ApiError } from "../../api/http.ts";
import { usePath } from "../../app/router.ts";
import { useAction } from "../../app/useAction.ts";
import { Button } from "../../kit/Button.tsx";
import { Dialog } from "../../kit/Dialog.tsx";
import { Link } from "../../kit/Link.tsx";
import { SelectField } from "../../kit/SelectField.tsx";
import { TextAreaField } from "../../kit/TextAreaField.tsx";
import { TextField } from "../../kit/TextField.tsx";
import { Answer } from "./Answer.tsx";
import type { Operation, Reference } from "./reference.ts";
import {
  type Built,
  build,
  curl,
  type Field,
  fieldsOf,
  fromExample,
  isChange,
  placeViolations,
  prefill,
  realPage,
  type Values,
  whyNot,
} from "./request.ts";
import { typeWords } from "./SchemaView.tsx";
import { type Outcome, tryIt } from "./tryIt.ts";
import "./explorer.css";

type Access = { readonly canSend: boolean; readonly note: ReactNode };

function signInNote(to: string, words: string): Access {
  return {
    canSend: false,
    note: (
      <div className="callout">
        <h3>Sign in to send it</h3>
        <p>
          The reference and the command stay here; sending it needs a session. <Link to={to}>{words}</Link>
        </p>
      </div>
    ),
  };
}

/** useSendAs says whether this browser holds the session the operation is sent with, and what the page says about it. */
function useSendAs(op: Operation): Access {
  const operator = useSession();
  const person = memberSession.useSession();
  const here = usePath();
  if (op.sender === "none") {
    return { canSend: true, note: <p>No sign-in is needed.</p> };
  }
  const s = op.sender === "operator" ? operator : person;
  switch (s.state) {
    case "unknown":
      return { canSend: false, note: <p className="muted">Reading who is signed in…</p> };
    case "failed":
      return {
        canSend: true,
        note: <p>Who is signed in could not be read. The server judges the request when it arrives.</p>,
      };
    case "signed-out":
      return op.sender === "operator"
        ? signInNote(signInAddress(here), "Sign in as the operator")
        : signInNote(signInAddress(here, "/organization/sign-in"), "Sign in as a member of an Organization");
    default:
      break;
  }
  if (person.state !== "signed-in" || op.sender === "operator") {
    return { canSend: true, note: <p>Sent with your operator session.</p> };
  }
  const { role } = person.me;
  const roles = op.permission?.roles ?? [];
  return {
    canSend: true,
    note: (
      <>
        <p>Sent with your session in the Organization, as {role}.</p>
        {roles.length === 0 || roles.includes(role) ? null : (
          <div className="callout warn">
            <p>
              Your role, {role}, does not hold {op.permission?.name}, which this needs. The server will refuse it;
              sending it shows the refusal.
            </p>
          </div>
        )}
      </>
    ),
  };
}

function FieldInput({
  field,
  reference,
  value,
  onChange,
  error,
}: {
  readonly field: Field;
  readonly reference: Reference;
  readonly value: string;
  readonly onChange: (v: string) => void;
  readonly error: string | undefined;
}) {
  const name = field.name === "" ? "body" : field.name;
  const label = field.required ? `${name} (required)` : name;
  const hint = [field.description, `Takes ${typeWords(reference, field.schema)}.`].filter((x) => x !== null).join(" ");
  const shared = { label, value, onChange, hint, ...(error === undefined ? {} : { error }) };
  if (field.kind === "json") {
    return <TextAreaField {...shared} />;
  }
  if (field.kind === "choice") {
    const none = { value: "", label: field.required ? "Choose one" : "Leave it out" };
    return <SelectField {...shared} choices={[none, ...field.choices.map((c) => ({ value: c, label: c }))]} />;
  }
  return <TextField {...shared} />;
}

const groups = [
  { legend: "Address and query", places: ["path", "query"] },
  { legend: "Headers", places: ["header"] },
  { legend: "Body", places: ["body"] },
] as const;

function Fields(p: {
  readonly fields: readonly Field[];
  readonly reference: Reference;
  readonly values: Values;
  readonly set: (key: string, v: string) => void;
  readonly errorOf: (key: string) => string | undefined;
}) {
  return groups.map((g) => {
    const own = p.fields.filter((f) => (g.places as readonly string[]).includes(f.place));
    return own.length === 0 ? null : (
      <fieldset key={g.legend} className="fields">
        <legend>{g.legend}</legend>
        {own.map((f) => (
          <FieldInput
            key={f.key}
            field={f}
            reference={p.reference}
            value={p.values[f.key] ?? ""}
            onChange={(v) => p.set(f.key, v)}
            error={p.errorOf(f.key)}
          />
        ))}
      </fieldset>
    );
  });
}

function ExamplePicker(p: {
  readonly op: Operation;
  readonly fields: readonly Field[];
  readonly fill: (body: Values) => void;
}) {
  const examples = p.op.body?.media.examples ?? [];
  const [chosen, setChosen] = useState(examples[0]?.name ?? "");
  if (examples.length === 0) {
    return null;
  }
  const choices = examples.map((e) => ({
    value: e.name,
    label: e.summary === null ? e.name : `${e.name}: ${e.summary}`,
  }));
  const example = examples.find((e) => e.name === chosen) ?? null;
  const bodyFields = p.fields.filter((f) => f.place === "body");
  return (
    <div className="actions">
      <SelectField label="Example" value={chosen} choices={choices} onChange={setChosen} />
      <Button onClick={() => p.fill(prefill(p.op, bodyFields, example, null))}>Fill in the example</Button>
    </div>
  );
}

function Command({ text }: { readonly text: string }) {
  const [copied, setCopied] = useState<string | null>(null);
  const copy = () => {
    // A browser that gives the page no clipboard, as on an address that is not secure, is a copy that failed.
    Promise.resolve()
      .then(() => navigator.clipboard.writeText(text))
      .then(
        () => setCopied("Copied."),
        () => setCopied("The browser did not let the page copy it. Select the command and copy it yourself."),
      );
  };
  return (
    <>
      <h3>The same request as a command</h3>
      <pre className="command">
        <code>{text}</code>
      </pre>
      <p className="muted">
        It carries no credential: the session that sends it from this page is a cookie the page cannot read. A script
        sends its own.
      </p>
      <div className="actions">
        <Button onClick={copy}>Copy the command</Button>
        <p className="muted" role="status" aria-live="polite">
          {copied ?? ""}
        </p>
      </div>
    </>
  );
}

/** Headers: what the request carries besides the browser's own, written as they are sent. */
function Headers({ built }: { readonly built: Built }) {
  const sent = Object.entries(built.input.headers ?? {}).filter((h): h is [string, string] => h[1] !== undefined);
  return sent.length === 0 ? (
    <dd>None beyond the browser's own.</dd>
  ) : (
    <dd>
      <ul className="confirm-headers">
        {sent.map(([name, value]) => (
          <li key={name}>
            <code>{`${name}: ${value}`}</code>
          </li>
        ))}
      </ul>
    </dd>
  );
}

/** Confirm asks before a change and shows exactly what will be sent: the method, the whole address with its query, the headers
 * the page adds and the whole body, and which values are still the contract's example. It opens on Cancel, so a key pressed
 * twice sends nothing. */
function Confirm(p: {
  readonly op: Operation;
  readonly built: Built;
  readonly example: readonly string[];
  readonly send: () => void;
  readonly close: () => void;
}) {
  const actions = useRef<HTMLDivElement>(null);
  const bodyId = useId();
  useEffect(() => {
    actions.current?.querySelector<HTMLButtonElement>("button:last-child")?.focus();
  }, []);
  const body = p.built.input.body;
  return (
    <Dialog title={`Send ${p.op.id}?`} onClose={p.close}>
      <div className="explorer-confirm">
        <p>
          {p.op.summary}. It may change {p.op.sender === "operator" ? "the installation" : "the Organization"}, in your
          name, with the session of this browser. This is what it sends:
        </p>
        <dl className="details">
          <dt>Method</dt>
          <dd>
            <code>{p.built.method}</code>
          </dd>
          <dt>Address</dt>
          <dd>
            <code>{window.location.origin + p.built.address}</code>
          </dd>
          <dt>Headers</dt>
          <Headers built={p.built} />
        </dl>
        {body === undefined ? (
          <p>No body.</p>
        ) : (
          <div className="field wide">
            <label htmlFor={bodyId}>The body it sends</label>
            <textarea id={bodyId} className="confirm-body" readOnly={true} value={JSON.stringify(body, null, 2)} />
          </div>
        )}
        <p className="muted">
          The browser adds this session's cookie, and the page a new Idempotency-Key when the operation takes one and
          none is filled in.
        </p>
        {p.example.length === 0 ? null : (
          <div className="callout warn">
            <p>Still the contract's example: {p.example.join(", ")}.</p>
          </div>
        )}
        {p.op.stepUp === null ? null : <p>The server asks for your passkey first.</p>}
        <div className="actions" ref={actions}>
          <Button kind="danger" onClick={p.send}>
            Send {p.op.id}
          </Button>
          <Button onClick={p.close}>Cancel</Button>
        </div>
      </div>
    </Dialog>
  );
}

function Form({ op, reference }: { readonly op: Operation; readonly reference: Reference }) {
  const fields = useMemo(() => fieldsOf(op, reference), [op, reference]);
  const slug = useOrganizationSlug();
  const forMember = op.sender === "member";
  const [values, setValues] = useState<Values>(() =>
    prefill(op, fields, op.body?.media.examples[0] ?? null, forMember ? slug : null),
  );
  // What the contract's example gave each field, to say which values are still the example's when a change is asked about.
  const [example, setExample] = useState<Values>(() => prefill(op, fields, op.body?.media.examples[0] ?? null, null));
  useEffect(() => {
    if (forMember && slug !== null && fields.some((f) => f.key === "path:organization")) {
      setValues((v) => ({ ...v, "path:organization": slug }));
    }
  }, [forMember, slug, fields]);
  const [checked, setChecked] = useState<Readonly<Record<string, string>>>({});
  const [confirming, setConfirming] = useState(false);
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const action = useAction();
  const member = useMemberId();
  // A question asked, and an answer read, for one person are not left for the next: the address the question names changes with
  // the session, so it would be sent for an Organization it was not asked about.
  const [askedBy, setAskedBy] = useState(member);
  if (askedBy !== member) {
    setAskedBy(member);
    setConfirming(false);
    setOutcome(null);
  }
  const access = useSendAs(op);
  const built = build(op, fields, values);
  const placed = outcome?.error instanceof ApiError ? placeViolations(fields, outcome.error.violations) : null;
  const send = () => {
    setConfirming(false);
    void action.run(async (signal) => {
      setOutcome(null);
      setOutcome(await tryIt(op, built, signal));
    });
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setChecked(built.errors);
    if (Object.keys(built.errors).length > 0) {
      return;
    }
    if (isChange(op)) {
      setConfirming(true);
    } else {
      send();
    }
  };
  const withBody = (body: Values) => (v: Values) => ({
    ...Object.fromEntries(Object.entries(v).filter(([k]) => !k.startsWith("body:"))),
    ...body,
  });
  const fill = (body: Values) => {
    setValues(withBody(body));
    setExample(withBody(body));
  };
  return (
    <>
      {access.note}
      <form onSubmit={submit} noValidate>
        <ExamplePicker op={op} fields={fields} fill={fill} />
        <Fields
          fields={fields}
          reference={reference}
          values={values}
          set={(key, v) => setValues((old) => ({ ...old, [key]: v }))}
          errorOf={(key) => checked[key] ?? placed?.byField[key]}
        />
        {access.canSend ? (
          <div className="actions">
            <Button kind="primary" submit busy={action.busy}>
              Send the request
            </Button>
          </div>
        ) : null}
      </form>
      {confirming ? (
        <Confirm
          op={op}
          built={built}
          example={fromExample(fields, values, example)}
          send={send}
          close={() => setConfirming(false)}
        />
      ) : null}
      {action.error === null ? null : <Failure error={action.error} />}
      {outcome === null ? null : <Answer op={op} outcome={outcome} />}
      <Command text={curl(window.location.origin, built)} />
    </>
  );
}

/** TryIt sends the operation with the session of this browser, from a form made from its parameters and its body's schema, and
 * shows the server's answer and the same request as a command. A change is sent only after a question that names it. An
 * operation the explorer does not send is shown with why. */
export function TryIt({ op, reference }: { readonly op: Operation; readonly reference: Reference }) {
  const headingId = useId();
  const reason = whyNot(op);
  const page = realPage(op);
  return (
    <section aria-labelledby={headingId} className="section">
      <h2 id={headingId}>Try it</h2>
      {reason === null ? (
        <Form op={op} reference={reference} />
      ) : (
        <div className="callout">
          <h3>The explorer does not send this</h3>
          <p>{reason}</p>
          {page === null ? null : (
            <p>
              <Link to={page}>Go to the page that sends it</Link>
            </p>
          )}
        </div>
      )}
    </section>
  );
}

import { type ReactNode, useId } from "react";
import { useParam } from "../../app/router.ts";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { Link } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { PageHeader } from "../../kit/PageHeader.tsx";
import { type Column, Table } from "../../kit/Table.tsx";
import { OperationPills } from "./Explorer.tsx";
import type { Example, Media, Operation, Param, Reference } from "./reference.ts";
import { isChange } from "./request.ts";
import { SchemaView, typeWords } from "./SchemaView.tsx";
import { TryIt } from "./TryIt.tsx";
import { explorerAddress, partTitle, senderWords, stepUpWords, useReference } from "./words.ts";

const placeWords: Readonly<Record<Param["in"], string>> = {
  path: "address",
  query: "query",
  header: "header",
  cookie: "cookie, sent by the browser",
};

const idempotencyWords: Readonly<Record<string, string>> = {
  none: "Not by a key: sent again, it is a new request.",
  optional: "With an Idempotency-Key header, sending it again returns the first answer and does the work once.",
  required: "It needs an Idempotency-Key header: sending it again returns the first answer and does the work once.",
};

function Section({ title, children }: { readonly title: string; readonly children: ReactNode }) {
  const id = useId();
  return (
    <section aria-labelledby={id} className="section">
      <h2 id={id}>{title}</h2>
      {children}
    </section>
  );
}

function Examples({ examples }: { readonly examples: readonly Example[] }) {
  return examples.map((e) => (
    <figure key={e.name} className="example">
      <figcaption>
        Example: {e.name}
        {e.summary === null ? null : <span className="muted"> · {e.summary}</span>}
      </figcaption>
      <pre className="command">
        <code>{JSON.stringify(e.value, null, 2)}</code>
      </pre>
    </figure>
  ));
}

function MediaView({ reference, media }: { readonly reference: Reference; readonly media: Media }) {
  return (
    <>
      <p className="muted">
        As <code>{media.type}</code>
      </p>
      <SchemaView reference={reference} schema={media.schema} />
      <Examples examples={media.examples} />
    </>
  );
}

function Facts({ op }: { readonly op: Operation }) {
  return (
    <dl className="details">
      <dt>Operation id</dt>
      <dd>
        <code>{op.id}</code>
      </dd>
      <dt>Part</dt>
      <dd>{partTitle(op.part)}</dd>
      <dt>Kind</dt>
      <dd>{isChange(op) ? "It may change something." : "It reads, and changes nothing."}</dd>
      <dt>Who may send it</dt>
      <dd>{senderWords(op)}</dd>
      <dt>Permission</dt>
      <dd>
        {op.permission === null ? (
          "None beyond who may send it."
        ) : (
          <>
            <code>{op.permission.name}</code>
            {op.permission.description === null ? null : `: ${op.permission.description}`}
            {op.permission.roles.length === 0 ? null : (
              <span className="muted"> Held by the roles {op.permission.roles.join(", ")}.</span>
            )}
          </>
        )}
      </dd>
      <dt>Passkey check</dt>
      <dd>{stepUpWords(op.stepUp)}</dd>
      {op.idempotency === null ? null : (
        <>
          <dt>Sent again</dt>
          <dd>{idempotencyWords[op.idempotency] ?? op.idempotency}</dd>
        </>
      )}
      <dt>Refusals it names</dt>
      <dd>
        {op.errorCodes.length === 0
          ? "Only those every operation may answer."
          : op.errorCodes.map((c, i) => (
              <span key={c}>
                {i === 0 ? null : ", "}
                <code>{c}</code>
              </span>
            ))}
      </dd>
    </dl>
  );
}

function Parameters({ op, reference }: { readonly op: Operation; readonly reference: Reference }) {
  const columns: readonly Column<Param>[] = [
    {
      heading: "Name",
      cell: (p) => (
        <>
          <code>{p.name}</code>
          {p.required ? <span className="muted"> required</span> : null}
        </>
      ),
    },
    { heading: "In", cell: (p) => placeWords[p.in] },
    { heading: "Takes", cell: (p) => typeWords(reference, p.schema) },
    { heading: "What it is", cell: (p) => p.description ?? "" },
  ];
  return (
    <Section title="Parameters">
      {op.params.length === 0 ? (
        <p>None.</p>
      ) : (
        <Table
          caption={`Parameters of ${op.id}`}
          columns={columns}
          rows={op.params}
          rowKey={(p) => `${p.in}:${p.name}`}
        />
      )}
    </Section>
  );
}

function Answers({ op, reference }: { readonly op: Operation; readonly reference: Reference }) {
  return (
    <Section title="Answers">
      {op.answers.map((a) => (
        <div key={a.status} className="answer-spec">
          <h3>
            {a.status}
            {a.description === null ? "" : `: ${a.description}`}
          </h3>
          {a.headers.length === 0 ? null : (
            <p className="muted">
              With the headers{" "}
              {a.headers.map((h, i) => (
                <span key={h}>
                  {i === 0 ? null : ", "}
                  <code>{h}</code>
                </span>
              ))}
              .
            </p>
          )}
          {a.media.map((m) => (
            <MediaView key={m.type} reference={reference} media={m} />
          ))}
        </div>
      ))}
    </Section>
  );
}

function Shown({ op, reference }: { readonly op: Operation; readonly reference: Reference }) {
  return (
    <>
      <PageHeader
        title={op.summary}
        lead={`${op.method} ${op.path}`}
        actions={<Link to={explorerAddress()}>All operations</Link>}
      />
      <OperationPills op={op} />
      {op.description === null ? null : <p>{op.description}</p>}
      <Facts op={op} />
      <Parameters op={op} reference={reference} />
      {op.body === null ? null : (
        <Section title="Request body">
          <p className="muted">{op.body.required ? "Required." : "Optional."}</p>
          <MediaView reference={reference} media={op.body.media} />
        </Section>
      )}
      <Answers op={op} reference={reference} />
      <TryIt key={op.id} op={op} reference={reference} />
    </>
  );
}

/** OperationPage shows one operation of the contract this server serves, at an address of its own that a reload and Back keep:
 * what it takes, what it answers, who may send it, and a form to try it. */
export function OperationPage() {
  const id = useParam("operation");
  const read = useReference();
  if (read.state === "loading") {
    return (
      <>
        <PageHeader title="API operation" />
        <Loading what="the contract" />
      </>
    );
  }
  if (read.state === "failed") {
    return (
      <>
        <PageHeader title="API operation" />
        <ErrorState error={read.error} />
      </>
    );
  }
  const op = read.value.operations.find((o) => o.id === id);
  if (op === undefined) {
    return (
      <>
        <PageHeader title="No such operation" actions={<Link to={explorerAddress()}>All operations</Link>} />
        <EmptyState title="Not in this contract">{`The contract this server serves has no operation ${id}.`}</EmptyState>
      </>
    );
  }
  return <Shown op={op} reference={read.value} />;
}

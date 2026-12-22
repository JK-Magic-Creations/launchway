import { useId } from "react";
import { useQuery } from "../../app/router.ts";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { Link, navigate } from "../../kit/Link.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Focal, Page } from "../../kit/layout.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { SearchField } from "../../kit/SearchField.tsx";
import { matches, type Operation, type Part } from "./reference.ts";
import { isChange, whyNot } from "./request.ts";
import { explorerAddress, partTitle, senderPill, useReference } from "./words.ts";
import "./explorer.css";

/** OperationPills marks what an operation needs: a read or a change, whose session, a passkey check, and whether the explorer
 * sends it at all. */
export function OperationPills({ op }: { readonly op: Operation }) {
  return (
    <div className="row-pills">
      {isChange(op) ? <Pill tone="warn">Changes</Pill> : <Pill>Reads</Pill>}
      <Pill tone="info">{op.sender === null ? "Other credential" : senderPill[op.sender]}</Pill>
      {op.stepUp === null ? null : <Pill tone="info">Passkey check</Pill>}
      {whyNot(op) === null ? null : <Pill>Reference only</Pill>}
    </div>
  );
}

function PartSection({ part, ops }: { readonly part: Part; readonly ops: readonly Operation[] }) {
  const headingId = useId();
  return (
    <section aria-labelledby={headingId} className="section">
      <h2 id={headingId}>{partTitle(part.name)}</h2>
      {part.description === null ? null : <p className="muted">{part.description}</p>}
      <ul className="rows">
        {ops.map((op) => (
          <li key={op.id} className="row">
            <div className="row-line">
              <div className="row-main">
                <p className="row-title">
                  <Link to={explorerAddress(op.id)}>{op.summary}</Link>
                </p>
                <p className="row-meta">
                  <code>
                    {op.method} {op.path}
                  </code>
                </p>
              </div>
              <OperationPills op={op} />
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}

/** Explorer lists every operation of the contract this server serves, by part, and finds them by their words. The words are
 * kept in the address, so a reload and Back return to the same list. */
export function Explorer() {
  const read = useReference();
  const words = useQuery().get("q") ?? "";
  const head = {
    title: "API explorer",
    lead: "Every operation this server offers, read from the contract it serves, and a way to try each one.",
    help: "The contract describes the programming interface: every operation, what it takes, what it answers and what it needs. Open an operation to read it and to send it with the session of this browser. Nothing here is a copy: the page reads the contract from the server each time it opens.",
  } as const;
  if (read.state !== "done") {
    return (
      <Page {...head}>
        {read.state === "loading" ? <Loading what="the contract" /> : <ErrorState error={read.error} />}
      </Page>
    );
  }
  const all = read.value.operations;
  const wanted = words.trim();
  const shown = read.value.parts
    .map((part) => ({ part, ops: part.operations.filter((o) => matches(o, wanted)) }))
    .filter((p) => p.ops.length > 0);
  const count = shown.reduce((n, p) => n + p.ops.length, 0);
  return (
    <Page {...head}>
      {read.value.title === null ? null : (
        <p>
          {read.value.title}
          {read.value.version === null ? "" : `, version ${read.value.version}`}.
        </p>
      )}
      <Focal>
        <SearchField
          label="Find an operation"
          hint="Words of its name, address, part or permission."
          value={words}
          onChange={(v) =>
            navigate(v === "" ? explorerAddress() : `${explorerAddress()}?${new URLSearchParams({ q: v })}`, true)
          }
        />
        <p className="muted" role="status" aria-live="polite">
          {count} of {all.length} operations
        </p>
        {shown.length === 0 ? (
          <EmptyState title="No operation matches">
            {all.length === 0 ? "The contract lists no operation." : "Try fewer or other words."}
          </EmptyState>
        ) : (
          shown.map(({ part, ops }) => <PartSection key={part.name} part={part} ops={ops} />)
        )}
      </Focal>
    </Page>
  );
}

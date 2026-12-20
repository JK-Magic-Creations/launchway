import { useId, useState } from "react";
import { call } from "../api/http.ts";
import { useRead } from "../app/useRead.ts";
import { EmptyState } from "../kit/EmptyState.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Focal, Page } from "../kit/layout.tsx";
import { SearchField } from "../kit/SearchField.tsx";
import { type Column, Table } from "../kit/Table.tsx";
import { type Offered, offered } from "./operations.ts";
import { contractInfo } from "./server.ts";

const columns: readonly Column<Offered>[] = [
  { heading: "Operation", cell: (o) => o.summary },
  {
    heading: "Request",
    cell: (o) => (
      <code>
        {o.method} {o.path}
      </code>
    ),
  },
  { heading: "Needs sign-in", cell: (o) => (o.signIn ? "Yes" : "No") },
];

async function readContract(signal: AbortSignal): Promise<unknown> {
  return (await call("getContract", {}, signal)).data;
}

function matches(o: Offered, words: string): boolean {
  const text = `${o.summary} ${o.method} ${o.path} ${o.id}`.toLowerCase();
  return words
    .toLowerCase()
    .split(/\s+/)
    .every((w) => text.includes(w));
}

/** About shows what this installation's server offers, from the contract it serves. */
export function About() {
  const read = useRead(readContract);
  const [filter, setFilter] = useState("");
  const headingId = useId();
  const head = {
    title: "This installation",
    lead: "What this server offers, read from the contract it serves.",
    help: "The contract is the description of the programming interface: every operation the server answers, with what it takes and returns. It is built from the core and the modules this server runs, so it lists exactly what this installation can do.",
  } as const;
  if (read.state === "loading") {
    return (
      <Page {...head}>
        <Loading what="the contract" />
      </Page>
    );
  }
  if (read.state === "failed") {
    return (
      <Page {...head}>
        <ErrorState error={read.error} />
      </Page>
    );
  }
  const info = contractInfo(read.value);
  const all = offered(read.value);
  const shown = all.filter((o) => matches(o, filter.trim()));
  return (
    <Page {...head}>
      <Focal>
        <section aria-labelledby={headingId} className="section">
          <h2 id={headingId}>Programming interface</h2>
          <p>{info === null ? "The contract names no title or version." : `${info.title}, version ${info.version}.`}</p>
          <SearchField label="Find an operation" value={filter} onChange={setFilter} />
          {shown.length === 0 ? (
            <EmptyState title="No operation matches">
              {all.length === 0 ? "The contract lists no operation." : "Try fewer or other words."}
            </EmptyState>
          ) : (
            <Table caption="Operations of the contract" columns={columns} rows={shown} rowKey={(o) => o.id} />
          )}
        </section>
      </Focal>
    </Page>
  );
}

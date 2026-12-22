import { useId, useState } from "react";
import { memberSession } from "../access/memberSession.ts";
import { LazyFront } from "../app/lazyPages.tsx";
import { useRead } from "../app/useRead.ts";
import { usePresence } from "../app/viewer.ts";
import { Button } from "../kit/Button.tsx";
import { ErrorState, errorTitle } from "../kit/ErrorState.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Page } from "../kit/layout.tsx";
import { Notice } from "../kit/Notice.tsx";
import { type Column, Table } from "../kit/Table.tsx";
import { MemberHome } from "./home/MemberHome.tsx";
import { type Check, checkServer } from "./server.ts";

const columns: readonly Column<Check>[] = [
  { heading: "Check", cell: (c) => c.name },
  { heading: "Answer", cell: (c) => (c.answer.ok ? c.answer.text : `No: ${errorTitle(c.answer.error)}`) },
  {
    heading: "Request id",
    cell: (c) => {
      const id = c.answer.ok ? c.answer.requestId : c.answer.error.requestId;
      return id === null ? "None" : <code>{id}</code>;
    },
  },
];

function summary(checks: readonly Check[]): { readonly text: string; readonly tone: "ok" | "bad" } {
  const [running, ready] = checks;
  if (running?.answer.ok !== true) {
    return { text: "The server did not answer the health check.", tone: "bad" };
  }
  if (ready?.answer.ok !== true) {
    return { text: "The server is running, and not ready to take requests.", tone: "bad" };
  }
  return { text: "The server is running and ready.", tone: "ok" };
}

function Checks({ again }: { readonly again: boolean }) {
  const read = useRead(checkServer);
  const [dismissed, setDismissed] = useState(false);
  const headingId = useId();
  if (read.state === "loading") {
    return <Loading what="the state of the server" />;
  }
  if (read.state === "failed") {
    return <ErrorState error={read.error} />;
  }
  const s = summary(read.value);
  return (
    <>
      {again && !dismissed ? (
        <Notice tone={s.tone} onDismiss={() => setDismissed(true)}>{`Checked again: ${s.text}`}</Notice>
      ) : null}
      <section aria-labelledby={headingId} className="section">
        <h2 id={headingId}>Server</h2>
        <p className={`summary ${s.tone}`}>{s.text}</p>
        <Table caption="Checks of the server" columns={columns} rows={read.value} rowKey={(c) => c.name} />
        {read.value.map((c) => (c.answer.ok ? null : <ErrorState key={c.name} error={c.answer.error} />))}
      </section>
    </>
  );
}

/** ServerHome shows what this installation's server answers now: the Home of the operator's seat. */
function ServerHome() {
  const [round, setRound] = useState(0);
  return (
    <Page
      title="Home"
      lead="The state of this installation's server, as it answers now."
      help="Each check is a request to the server: the health check says the server process runs, the readiness check says every dependency it needs answers, and the contract is the description of the programming interface it serves. The request id finds each request in the server's log."
      actions={<Button onClick={() => setRound(round + 1)}>Check again</Button>}
    >
      <Checks key={round} again={round > 0} />
    </Page>
  );
}

/** Home is the first page. A person signed in to an Organization sees that Organization, and the operator the state of the
 * server. A visitor sees the front page, which asks the server nothing. */
export function Home() {
  const session = memberSession.useSession();
  const presence = usePresence();
  if (session.state === "signed-in") {
    // Keyed by the person, so what was read and drawn for one is never shown to the next.
    return <MemberHome key={session.me.member} />;
  }
  // The operator's answer may come first: until the other one is there, the person's own Home may still be the one to draw.
  if (session.state === "unknown" || presence === "unknown") {
    return <Loading what="your session" />;
  }
  return presence === "visitor" ? <LazyFront /> : <ServerHome />;
}

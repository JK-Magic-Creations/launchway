import { useId, useRef, useState } from "react";
import { Failure, type Wording } from "../../access/Failure.tsx";
import { csrf, operatorCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { ApiError } from "../../api/http.ts";
import { useRead } from "../../app/useRead.ts";
import { Button } from "../../kit/Button.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { type Column, Table } from "../../kit/Table.tsx";
import { formatTime, Time } from "../../kit/Time.tsx";

type Session = Schemas["SessionInfo"];

const wording: Wording = {
  not_found: { title: "That session had ended already", advice: "The list is read again." },
};

async function readSessions(signal: AbortSignal): Promise<readonly Session[]> {
  return (await operatorCall("listOperatorSessions", {}, signal)).data.sessions;
}

/** end ends one session; one that had ended already counts as ended. */
async function end(id: string): Promise<void> {
  try {
    await operatorCall("revokeOperatorSession", { path: { session: id }, headers: csrf });
  } catch (err) {
    if (!(err instanceof ApiError && err.kind === "not_found")) {
      throw err;
    }
  }
}

type Acting = { readonly busy: string | null; readonly error: unknown };

function columns(acting: Acting, onEnd: (s: Session) => void): readonly Column<Session>[] {
  return [
    { heading: "Session", cell: (s) => (s.current ? <strong>This browser</strong> : "Another browser or device") },
    { heading: "Started", cell: (s) => <Time at={s.created_at} /> },
    { heading: "Last used, about", cell: (s) => <Time at={s.last_seen_at} /> },
    { heading: "Passkey last used", cell: (s) => <Time at={s.authenticated_at} /> },
    { heading: "Ends at the latest", cell: (s) => <Time at={s.expires_at} /> },
    {
      heading: "Action",
      cell: (s) =>
        s.current ? (
          "Sign out to end it"
        ) : (
          <Button
            onClick={() => onEnd(s)}
            busy={acting.busy === s.id}
            label={`End the session started ${formatTime(s.created_at)}`}
          >
            End
          </Button>
        ),
    },
  ];
}

function List({ onEnded }: { readonly onEnded: (message: string) => void }) {
  const read = useRead(readSessions);
  const [acting, setActing] = useState<Acting>({ busy: null, error: null });

  if (read.state === "loading") {
    return <Loading what="your sessions" />;
  }
  if (read.state === "failed") {
    return <ErrorState error={read.error} />;
  }
  const all = read.value;
  if (all.length === 0) {
    return (
      <EmptyState title="No session is listed">The server lists no session of yours that has not ended.</EmptyState>
    );
  }
  const others = all.filter((s) => !s.current);

  const endOne = async (s: Session) => {
    setActing({ busy: s.id, error: null });
    try {
      await end(s.id);
      onEnded("The session is ended. That browser is signed out within two seconds.");
    } catch (err) {
      setActing({ busy: null, error: err });
    }
  };
  // One at a time, so a refusal stops the rest and is shown; the ones before it are ended.
  const endOthers = async () => {
    setActing({ busy: "others", error: null });
    let ended = 0;
    try {
      for (const s of others) {
        await end(s.id);
        ended += 1;
      }
      onEnded(
        `${ended === 1 ? "1 other session is" : `${ended} other sessions are`} ended. Only this browser is signed in.`,
      );
    } catch (err) {
      setActing({ busy: null, error: err });
    }
  };

  return (
    <>
      <Table
        caption="Your sessions, newest first"
        columns={columns(acting, (s) => void endOne(s))}
        rows={all}
        rowKey={(s) => s.id}
      />
      <div className="actions">
        {others.length === 0 ? (
          <p className="muted">No other browser or device is signed in.</p>
        ) : (
          <Button onClick={() => void endOthers()} busy={acting.busy === "others"}>
            End all other sessions
          </Button>
        )}
      </div>
      {acting.error === null ? null : <Failure error={acting.error} wording={wording} />}
    </>
  );
}

/** Sessions lists where the operator is signed in, marks this browser, and ends any other one, or all of them. */
export function Sessions() {
  const [round, setRound] = useState(0);
  const [notice, setNotice] = useState<string | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const headingId = useId();
  return (
    <section className="section panel" aria-labelledby={headingId}>
      <h2 id={headingId} ref={heading} tabIndex={-1}>
        Sessions
      </h2>
      <p>
        Each browser you signed in with holds a session. A session ends after an hour without use, twelve hours after it
        started, when you sign out there, or when you end it here.
      </p>
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)}>
          {notice}
        </Notice>
      )}
      <List
        key={round}
        onEnded={(message) => {
          setNotice(message);
          setRound((r) => r + 1);
          heading.current?.focus();
        }}
      />
    </section>
  );
}

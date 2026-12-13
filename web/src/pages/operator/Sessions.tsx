import { useEffect, useId, useRef, useState } from "react";
import { Failure, type Wording } from "../../access/Failure.tsx";
import { csrf, operatorCall } from "../../access/operatorCall.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import { ApiError } from "../../api/http.ts";
import { useRead } from "../../app/useRead.ts";
import { Button } from "../../kit/Button.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { ErrorState } from "../../kit/ErrorState.tsx";
import { Icon } from "../../kit/Icon.tsx";
import { Loading } from "../../kit/Loading.tsx";
import { Notice } from "../../kit/Notice.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { formatTime, Time } from "../../kit/Time.tsx";

type Session = Schemas["SessionInfo"];

const wording: Wording = {
  not_found: { title: "That session had ended already", advice: "The server no longer has it." },
};

async function readSessions(signal: AbortSignal): Promise<readonly Session[]> {
  return (await operatorCall("listOperatorSessions", {}, signal)).data.sessions;
}

/** end ends one session; one that had ended already counts as ended. */
async function end(id: string, signal: AbortSignal): Promise<void> {
  try {
    await operatorCall("revokeOperatorSession", { path: { session: id }, headers: csrf }, signal);
  } catch (err) {
    if (!(err instanceof ApiError && err.kind === "not_found")) {
      throw err;
    }
  }
}

function Row({
  session,
  busy,
  onEnd,
}: {
  readonly session: Session;
  readonly busy: boolean;
  readonly onEnd: () => void;
}) {
  return (
    <li className="row">
      <div className="row-line">
        <Icon name="device" />
        <div className="row-main">
          <h3 className="row-title">{session.current ? "This browser" : "Another browser or device"}</h3>
          <p className="row-meta">
            Last active <Time at={session.last_seen_at} relative={true} />
          </p>
        </div>
        <div className="row-pills">{session.current ? <Pill tone="ok">You are here</Pill> : null}</div>
        <div className="row-actions">
          {session.current ? (
            <p className="muted">Sign out to end it</p>
          ) : (
            <Button onClick={onEnd} busy={busy} label={`End the session started ${formatTime(session.created_at)}`}>
              End
            </Button>
          )}
        </div>
      </div>
      <details className="row-details">
        <summary>Details</summary>
        <dl className="details">
          <dt>Signed in</dt>
          <dd>
            <Time at={session.created_at} />
          </dd>
          <dt>Last active, about</dt>
          <dd>
            <Time at={session.last_seen_at} />
          </dd>
          <dt>Passkey last used</dt>
          <dd>
            <Time at={session.authenticated_at} />
          </dd>
          <dt>Ends at the latest</dt>
          <dd>
            <Time at={session.expires_at} />
          </dd>
        </dl>
      </details>
    </li>
  );
}

type Acting = { readonly busy: string | null; readonly error: unknown };

function List({ onEnded }: { readonly onEnded: (message: string) => void }) {
  const read = useRead(readSessions);
  const [acting, setActing] = useState<Acting>({ busy: null, error: null });
  const stop = useRef<AbortController | null>(null);
  useEffect(() => () => stop.current?.abort(), []);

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

  const act = async (busy: string, work: (signal: AbortSignal) => Promise<string>) => {
    const controller = new AbortController();
    stop.current = controller;
    setActing({ busy, error: null });
    try {
      onEnded(await work(controller.signal));
    } catch (err) {
      if (!controller.signal.aborted) {
        setActing({ busy: null, error: err });
      }
    }
  };
  const endOne = (s: Session) =>
    act(s.id, async (signal) => {
      await end(s.id, signal);
      return "The session is ended. That browser is signed out within two seconds.";
    });
  // One at a time, so a refusal stops the rest and is shown; the ones before it are ended.
  const endOthers = () =>
    act("others", async (signal) => {
      for (const s of others) {
        await end(s.id, signal);
      }
      return `${others.length === 1 ? "1 other session is" : `${others.length} other sessions are`} ended. Only this browser is signed in.`;
    });

  return (
    <>
      <ul className="rows">
        {all.map((s) => (
          <Row key={s.id} session={s} busy={acting.busy === s.id} onEnd={() => void endOne(s)} />
        ))}
      </ul>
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
    <section className="section" aria-labelledby={headingId}>
      <div className="section-head">
        <h2 id={headingId} ref={heading} tabIndex={-1}>
          Sessions
        </h2>
        <p className="muted">
          A session ends after an hour unused, twelve hours after signing in, or when it is signed out or ended here.
        </p>
      </div>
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

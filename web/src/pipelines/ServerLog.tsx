import { useCallback, useMemo, useRef, useState } from "react";
import { Failure } from "../access/Failure.tsx";
import type { ApiError } from "../api/http.ts";
import { useAction } from "../app/useAction.ts";
import { useRead } from "../app/useRead.ts";
import { Button } from "../kit/Button.tsx";
import { Loading } from "../kit/Loading.tsx";
import { hasHidden, sizeWords } from "../repositories/code.ts";
import { HiddenNote } from "../repositories/Name.tsx";
import { type Chunk, joined, linesOf, plain, trimmed } from "./log.ts";
import { catchUp, logEvery, usePoller } from "./poll.ts";
import { Refused } from "./Refused.tsx";
import { type FlightStep, type LogText, logChunk, type PipelineSource } from "./reads.ts";
import "./pipelines.css";

/** How many lines are drawn at first, and how many more each press adds: a log of a million lines is never drawn whole at once. */
const page = 2000;

type Look = {
  readonly source: PipelineSource;
  readonly flight: string;
  readonly step: FlightStep;
  /** The step has ended: what is read now is the last of it. */
  readonly ended: boolean;
};

/** What the page holds of a log, and what it does to keep it up to date. */
function useFollow({ source, flight, step, ended }: Look, first: LogText) {
  const [chunks, setChunks] = useState<readonly Chunk[]>([
    { from: first.offset, to: first.next_offset, text: first.text },
  ]);
  const [size, setSize] = useState(first.size);
  const [complete, setComplete] = useState(first.complete);
  const [following, setFollowing] = useState(!(first.complete || (ended && first.next_offset >= first.size)));
  const [trouble, setTrouble] = useState<ApiError | null>(null);
  const next = useRef(first.next_offset);
  const endedNow = useRef(ended);
  endedNow.current = ended;
  const earlier = useAction();

  const round = useCallback(
    async (signal: AbortSignal) => {
      const t = await source.log(flight, step.step, step.attempt, { offset: next.current, length: logChunk }, signal);
      if (t.next_offset > next.current) {
        const chunk: Chunk = { from: next.current, to: t.next_offset, text: t.text };
        setChunks((held) => trimmed([...held, chunk]));
      }
      next.current = Math.max(next.current, t.next_offset);
      setSize(t.size);
      setComplete(t.complete);
      if ((t.complete || endedNow.current) && next.current >= t.size) {
        setFollowing(false);
        return "stop";
      }
      return next.current < t.size ? catchUp : logEvery;
    },
    [source, flight, step.step, step.attempt],
  );
  usePoller(round, following, logEvery, setTrouble);

  const start = chunks[0]?.from ?? 0;
  const readEarlier = () =>
    earlier.run(async (signal) => {
      const lo = Math.max(0, start - logChunk);
      const t = await source.log(flight, step.step, step.attempt, { offset: lo, length: start - lo }, signal);
      const chunk: Chunk = { from: t.offset, to: t.next_offset, text: t.text };
      setChunks((held) => [chunk, ...held]);
    });
  return { chunks, size, complete, following, trouble, start, earlier, readEarlier };
}

function Status({
  following,
  complete,
  ended,
  size,
}: {
  readonly following: boolean;
  readonly complete: boolean;
  readonly ended: boolean;
  readonly size: number;
}) {
  const words = following
    ? "This step is running: new output appears here every few seconds, and stops when the step ends or this tab is hidden."
    : complete
      ? "The log is complete."
      : ended
        ? "The Station did not close this log, so it may be partial."
        : "The log is as far as the Station has sent it.";
  return (
    <p className="muted">
      {words} {sizeWords(size)} in all.
    </p>
  );
}

function Lines({ lines, following }: { readonly lines: readonly string[]; readonly following: boolean }) {
  const [shown, setShown] = useState(page);
  const base = Math.max(0, lines.length - shown);
  const drawn = useMemo(() => lines.slice(base).map((text, i) => ({ n: base + i, text })), [lines, base]);
  const hidden = useMemo(() => hasHidden(drawn.map((l) => l.text).join("\n")), [drawn]);
  return (
    <>
      {hidden ? <HiddenNote what="log" /> : null}
      {drawn.length === 0 ? (
        <p className="muted">{following ? "No output yet." : "This log is empty."}</p>
      ) : (
        <ol className="log-lines">
          {drawn.map((l) => (
            // The text is a text node of the page, never markup: nothing in a log is read as HTML.
            <li key={l.n}>{l.text}</li>
          ))}
        </ol>
      )}
      {base > 0 ? (
        <div className="actions">
          <p className="muted">
            The last {drawn.length.toLocaleString("en-US")} of {lines.length.toLocaleString("en-US")} lines held are
            shown.
          </p>
          <Button onClick={() => setShown(shown + page)}>Show more lines</Button>
        </div>
      ) : null}
    </>
  );
}

function Following({ look, first }: { readonly look: Look; readonly first: LogText }) {
  const log = useFollow(look, first);
  const lines = useMemo(() => linesOf(plain(joined(log.chunks))), [log.chunks]);
  return (
    <div className="log">
      <Status following={log.following} complete={log.complete} ended={look.ended} size={log.size} />
      {log.trouble === null ? null : (
        <p role="status" className="muted">
          The latest output could not be read{log.trouble.detail === null ? "" : ` (${log.trouble.detail})`}. Trying
          again.
        </p>
      )}
      {log.start > 0 ? (
        <div className="actions">
          <p className="muted">The log before its byte {log.start.toLocaleString("en-US")} is not shown.</p>
          <Button onClick={log.readEarlier} busy={log.earlier.busy}>
            Show earlier
          </Button>
        </div>
      ) : null}
      {log.earlier.error === null ? null : <Failure error={log.earlier.error} />}
      <section className="code-view" aria-label={`Output of ${look.step.step}`}>
        <Lines lines={lines} following={log.following} />
      </section>
    </div>
  );
}

/** The first look at a log: its last piece, so that what is read at first is the end of a log that is long. */
function Reading({ look, onAgain }: { readonly look: Look; readonly onAgain: () => void }) {
  const { source, flight, step } = look;
  const load = useCallback(
    (signal: AbortSignal) => source.log(flight, step.step, step.attempt, { tail: logChunk }, signal),
    [source, flight, step.step, step.attempt],
  );
  const read = useRead(load);
  if (read.state === "loading") {
    return <Loading what="the log" />;
  }
  if (read.state === "failed") {
    // A step that runs may have sent nothing yet: the server has no log to give until it has.
    return read.error.kind === "not_found" && !look.ended ? (
      <div className="actions">
        <p className="muted">The Station has not sent any output of this step yet.</p>
        <Button onClick={onAgain}>Check again</Button>
      </div>
    ) : (
      <Refused
        error={read.error}
        what="This log"
        permission="pipelines.read"
        action={<Button onClick={onAgain}>Try again</Button>}
      />
    );
  }
  return <Following look={look} first={read.value} />;
}

function Again({ look }: { readonly look: Look }) {
  const [round, setRound] = useState(0);
  return <Reading key={round} look={look} onAgain={() => setRound(round + 1)} />;
}

/** ServerLog is the log of one attempt of a step, read in pieces of at most 64 KiB: the last piece first, earlier pieces when asked
 * for, and, while the step runs, the new output as it comes. A step that has not begun has no log to read, and one that ended without
 * keeping a log says so. */
export function ServerLog({ begun, ...look }: Look & { readonly begun: boolean }) {
  if (look.step.status === "skipped") {
    return <p className="muted">This step was skipped, so it has no log.</p>;
  }
  if (!begun) {
    return <p className="muted">This step has not started, so it has no log yet.</p>;
  }
  if (look.ended && !look.step.has_log) {
    return <p className="muted">This step kept no log.</p>;
  }
  return <Again look={look} />;
}

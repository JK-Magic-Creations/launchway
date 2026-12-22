import { Button } from "../kit/Button.tsx";
import { Link } from "../kit/Link.tsx";
import { Row } from "../kit/layout.tsx";
import { Time } from "../kit/Time.tsx";
import { pipelineAddress, runAddress } from "./addresses.ts";
import type { PipelineRow, Result } from "./model.ts";
import { ResultPill, Strip } from "./parts.tsx";
import "./pipelines.css";

/** What a person does next with the latest run, by how it stands. */
const next: Readonly<Record<Result, string>> = {
  passed: "Open run",
  failed: "See why",
  running: "Watch it",
  queued: "Open run",
  waiting: "Review",
  canceled: "Open run",
};

/** NoRun says why a line shows no run: it could not be read, it is being read, or there is none. */
function NoRun({
  reading,
  failed,
  onRetry,
}: {
  readonly reading: boolean;
  readonly failed: boolean;
  readonly onRetry: (() => void) | undefined;
}) {
  return (
    <span className="pl-sub">
      {failed ? "Could not read its runs. " : reading ? "Reading runs…" : "No run yet"}
      {failed && onRetry !== undefined ? <Button onClick={onRetry}>Try again</Button> : null}
    </span>
  );
}

/** PipelineLine is one pipeline: its name and where its file is, its project and what starts it when they are known, its latest result
 * with the way to it, and its last runs. The name opens the pipeline, from anywhere on the line; the word at the end opens its latest run.
 * A line whose runs are not read yet says so, instead of saying it has none. */
export function PipelineLine({
  row,
  linked,
  reading = false,
  failed = false,
  onRetry,
  innerRef,
}: {
  readonly row: PipelineRow;
  readonly linked: boolean;
  readonly reading?: boolean;
  /** Its runs could not be read: it says so, with a way to read them again. */
  readonly failed?: boolean;
  readonly onRetry?: () => void;
  readonly innerRef?: (el: HTMLLIElement | null) => void;
}) {
  const { latest } = row;
  const known = row.project !== null || row.starts !== null;
  return (
    <li ref={innerRef} className="pl-line">
      <Row columns={known ? 5 : 4} strip={true}>
        <span className="pl-main">
          {linked ? (
            <Link to={pipelineAddress(row.name)} className="pl-name">
              {row.name}
            </Link>
          ) : (
            <span className="pl-name">{row.name}</span>
          )}
          <span className="pl-sub">
            {row.repository}, {row.file}
          </span>
        </span>
        {known ? (
          <span className="pl-cell">
            {row.project ?? "No project"}
            {row.starts === null ? null : <span className="pl-sub">Starts on {row.starts}</span>}
          </span>
        ) : null}
        <span className="pl-cell">
          {latest === null ? (
            <NoRun reading={reading} failed={failed} onRetry={onRetry} />
          ) : (
            <>
              <ResultPill status={latest.status} />
              <span className="pl-sub">
                Run {latest.number}, <Time at={latest.at} relative={true} />
              </span>
            </>
          )}
        </span>
        <span>{row.strip.length === 0 ? null : <Strip runs={row.strip} />}</span>
        <span className="pl-go">
          {latest === null ? null : (
            <Link
              to={runAddress(row.name, latest.number, latest.id)}
              className={latest.status === "failed" ? "button primary" : "button secondary"}
            >
              {next[latest.status]}
              <span className="visually-hidden">
                {" "}
                run {latest.number} of {row.name}
              </span>
            </Link>
          )}
        </span>
      </Row>
    </li>
  );
}

import { Button } from "../kit/Button.tsx";
import { Row } from "../kit/layout.tsx";
import { Time } from "../kit/Time.tsx";
import { pipelineAddress } from "./addresses.ts";
import type { PipelineRow } from "./model.ts";
import { ResultPill, Strip } from "./parts.tsx";

/** Row is one pipeline: its name and file, its project and what starts it, its latest result and its last runs. A row whose runs are
 * not read yet says so, instead of saying it has none. */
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
  const body = (
    <>
      <span className="pl-main">
        <span className="pl-name">{row.name}</span>
        <span className="pl-sub">
          {row.repository} · {row.file}
        </span>
      </span>
      <span className="pl-cell">
        {row.project ?? <span className="pl-sub">No project</span>}
        <span className="pl-sub">Project</span>
      </span>
      <span className="pl-cell">
        {row.starts ?? <span className="pl-sub">Not read yet</span>}
        <span className="pl-sub">Starts</span>
      </span>
      <span className="pl-cell">
        {row.latest === null ? (
          <span className="pl-sub">
            {failed ? "Could not read its runs. " : reading ? "Reading runs…" : "No run yet"}
            {failed && onRetry !== undefined ? (
              <Button kind="quiet" onClick={onRetry}>
                Try again
              </Button>
            ) : null}
          </span>
        ) : (
          <>
            <span>
              <ResultPill status={row.latest.status} />
            </span>
            <span className="pl-sub">
              run {row.latest.number} · <Time at={row.latest.at} relative={true} />
            </span>
          </>
        )}
      </span>
      <Strip runs={row.strip} />
    </>
  );
  return (
    <li ref={innerRef}>
      {linked ? (
        <Row columns={5} strip={true} to={pipelineAddress(row.name)}>
          {body}
        </Row>
      ) : (
        <Row columns={5} strip={true}>
          {body}
        </Row>
      )}
    </li>
  );
}

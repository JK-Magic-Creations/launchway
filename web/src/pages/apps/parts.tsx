// The small parts the Applications pages share: the health and sync pills of one environment's launch, and the runtime mark.

import { plainHealth, plainSync } from "../../guided/derive";
import { Icon } from "../../kit/Icon";
import { Chip, type Tone } from "../../kit/Status";
import { SpanMono } from "../../kit/bits";
import { RUNTIME_WORD, type AppCell, type Runtime } from "./model";

const TONE: Record<string, Tone | undefined> = { ok: "ok", warn: "warn", bad: "bad", run: "run", idle: undefined };

export function RuntimeMark({ runtime }: { runtime: Runtime }) {
  return <span className="ap-runtime" title={`Runs on ${RUNTIME_WORD[runtime]}`}><Icon name="server" />{RUNTIME_WORD[runtime]}</span>;
}

/** What one environment shows of an application: its version, whether it is healthy and whether the cluster matches Git. */
export function CellPills({ cell }: { cell: AppCell }) {
  const failed = cell.unit.last?.verdict === "failed" || cell.unit.last?.verdict === "rollback_failed";
  const h = cell.app ? plainHealth(cell.app.health) : null;
  const s = cell.app ? plainSync(cell.app.sync) : null;
  return (
    <div className="ap-pills">
      {failed && <Chip tone="bad">Last launch failed</Chip>}
      {h && <Chip tone={TONE[h.tone]}>{h.label}</Chip>}
      {s && <Chip tone={TONE[s.tone]}>{s.label}</Chip>}
      {!cell.app && !failed && <Chip>Not seen yet</Chip>}
    </div>
  );
}

export function VersionMono({ v }: { v: string }) { return v ? <SpanMono>{v}</SpanMono> : <span className="faint">—</span>; }

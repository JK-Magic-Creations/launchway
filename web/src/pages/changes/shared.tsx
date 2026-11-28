import type { ReactNode } from "react";
import { ago } from "../../format";
import { Chip, type Tone } from "../../kit/Status";
import type { ChangeRecord, TimelineEntry } from "../../changesApi";

const STATE_TONE: Record<string, Tone | undefined> = {
  closed_success: "ok", watching: "run", implementing: "run", closed_failed: "bad", closed_rolled_back: "bad", cancelled: undefined,
  awaiting_clearance: "warn", awaiting_cab: "warn", scheduled: "warn", assess: undefined, recorded: undefined,
};
export const words = (s: string) => s.replace(/_/g, " ");
export const StateChip = ({ state }: { state: string }) => <Chip tone={STATE_TONE[state]}>{words(state)}</Chip>;
export const RiskChip = ({ c }: { c: ChangeRecord }) => c.receipt || !c.risk_level ? <span className="faint">receipt</span> : <Chip tone={c.risk_level === "high" ? "bad" : c.risk_level === "medium" ? "warn" : "ok"}>{c.risk_level} risk {c.risk_score}</Chip>;
export const when = (ms?: number) => (ms ? new Date(ms).toISOString().slice(0, 16).replace("T", " ") : "");

export function Timeline({ events }: { events: TimelineEntry[] }): ReactNode {
  if (events.length === 0) return <p className="faint">Nothing yet.</p>;
  return (
    <ol className="rowlist" aria-label="Timeline">
      {events.map((e) => (
        <li key={e.seq} className="pj-row"><div className="main"><div className="nm">{words(e.kind)}{e.actor ? ` · ${e.actor}` : ""}</div>{e.detail && <div className="sb">{e.detail}</div>}</div><div className="cell faint" title={when(e.at)}>{ago(e.at)}</div></li>
      ))}
    </ol>
  );
}

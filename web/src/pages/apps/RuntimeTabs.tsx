import { useCallback, useMemo, useState } from "react";
import { accessApi, whyNot } from "../../accessApi";
import { ErrorBox } from "../../components/ui";
import { freshness } from "../../components/Deployment";
import { Runway } from "../../components/Runway";
import { useLoad } from "../../guided/useLoad";
import { Sheet } from "../../kit/layout";
import { Chip } from "../../kit/Status";
import { DivLoading } from "../../kit/bits";
import { ago, clock } from "../../format";
import { LogsTab, sources } from "../../launch/Logs";
import { useUrlState } from "../../launch/useUrlState";
import type { AppCtx } from "./ctx";

const LOG_KEYS = ["src", "prev", "follow", "wrap", "q", "range", "side"] as const;

/** The logs of the pods, merged by default, searched and followed; the reading rules (who may read, masking) are the Launch page's own. */
export function LogsPane({ ctx }: { ctx: AppCtx }) {
  const [st, set] = useUrlState(LOG_KEYS);
  const v = ctx.tree.data;
  const first = useMemo(() => (v ? sources(v.tree.nodes)[0]?.id ?? "" : ""), [v]);
  if (ctx.tree.error != null && !v) return <ErrorBox error={ctx.tree.error} />;
  if (!v) return <DivLoading>Reading the pods…</DivLoading>;
  if (ctx.access.data && !ctx.access.data.view) return <p className="callout callout-info">{whyNot(ctx.access.data, "access.view") || "Reading logs is not allowed for you here."}</p>;
  return <LogsTab v={v} state={{ ...st, src: st.src || first }} setState={set} />;
}

/** The events of the pods, newest first; warnings alone on request. */
export function EventsPane({ ctx }: { ctx: AppCtx }) {
  const [warnings, setWarnings] = useState(false);
  const fn = useCallback(() => accessApi.events(ctx.run, ctx.dep), [ctx.run, ctx.dep]);
  const ev = useLoad(fn, 15000);
  if (ctx.access.data && !ctx.access.data.view) return <p className="callout callout-info">{whyNot(ctx.access.data, "access.view") || "Reading events is not allowed for you here."}</p>;
  const list = (ev.data?.events ?? []).filter((e) => !warnings || e.type === "Warning").sort((a, b) => b.last - a.last);
  return (
    <Sheet title="Events" actions={<label><input type="checkbox" checked={warnings} onChange={(e) => setWarnings(e.target.checked)} /> Warnings only</label>}>
      <ErrorBox error={ev.error} />
      {!ev.data && ev.error == null && <DivLoading>Reading…</DivLoading>}
      {ev.data && list.length === 0 && <p className="sh-b faint">{warnings ? "No warnings." : "No events: the cluster keeps them for about an hour."}</p>}
      {list.length > 0 && (
        <ul className="rowlist" data-testid="events">
          {list.map((e, i) => (
            <li key={i} className={e.type === "Warning" ? "warn" : ""}>
              <div className="main"><div className="nm">{e.reason}{e.count > 1 ? ` ×${e.count}` : ""}</div><div className="sb">{e.message}</div></div>
              <div className="cell"><Chip tone={e.type === "Warning" ? "warn" : undefined}>{e.type}</Chip> <span className="mono small">{e.pod}</span></div>
              <div className="cell faint" title={clock(e.last)}>{ago(e.last, ctx.now)}</div>
            </li>
          ))}
        </ul>
      )}
    </Sheet>
  );
}

/** The rollout's own checks: the canary steps, the share of traffic, and the metrics an analysis measures. Nothing is drawn when the launch has none. */
export function MetricsPane({ ctx }: { ctx: AppCtx }) {
  const snap = ctx.cell.unit.live?.snapshot ?? ctx.d?.snapshot;
  if (!snap || !(snap.rollout || snap.analysis?.length)) {
    return <Sheet title="Metrics"><p className="sh-b faint">No metrics for this launch. They appear when its rollout is progressive (canary or blue-green) and runs an analysis; the numbers a service reports about itself are read in the monitoring tool, not here.</p></Sheet>;
  }
  return <Sheet title="Metrics"><div className="runway-block"><Runway snapshot={snap} muted={ctx.cell.unit.last ? freshness(ctx.cell.unit.last, ctx.now).state !== "fresh" && !ctx.cell.unit.last.verdict : false} now={ctx.now} /></div></Sheet>;
}

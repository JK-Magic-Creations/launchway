import { useCallback, useEffect } from "react";
import { dashboardApi, type WidgetData, type WidgetRow } from "../../api/dashboard";
import { ago } from "../../format";
import { useLoad } from "../../guided/useLoad";
import { Status, type State } from "../../kit/Status";
import { onLink } from "../../router";
import { Card } from "./Card";
import type { WidgetProps } from "./widgets";

const LIVE: ("run" | "clearance" | "launch")[] = ["run", "clearance", "launch"];

function Row({ r, now }: { r: WidgetRow; now: number }) {
  return (
    <li className="wrow">
      {r.state && <Status state={r.state as State} />}
      <div className="wtx">
        {r.href?.startsWith("/") && !r.href.startsWith("//") ? <a href={r.href} onClick={onLink}><b>{r.label}</b></a> : <b>{r.label}</b>}
        {r.detail && <span className="wmuted">{r.detail}{r.at ? ` · ${ago(r.at, now)}` : ""}</span>}
      </div>
      {r.value && <div className="waside"><span className="vchip">{r.value}</span></div>}
    </li>
  );
}

function Line({ points }: { points: { at: number; value: number }[] }) {
  if (points.length < 2) return null;
  const max = Math.max(...points.map((p) => p.value), 1);
  const d = points.map((p, i) => `${(100 * i) / (points.length - 1)},${28 - (26 * p.value) / max}`).join(" ");
  return <svg className="wspark" viewBox="0 0 100 30" preserveAspectRatio="none" role="img" aria-label={`Trend over ${points.length} points, from ${points[0].value} to ${points[points.length - 1].value}`}><polyline fill="none" stroke="var(--signal)" strokeWidth="2" vectorEffect="non-scaling-stroke" points={d} /></svg>;
}

const fmt = (v: number) => (Math.abs(v) >= 100 ? String(Math.round(v)) : String(Math.round(v * 10) / 10));

/** A widget made from a definition: the page draws it from the view the definition names, with data the server read for this
 * person. It refreshes when a Flight, a Clearance or a Launch changes, and, while a step is making its rows, now and then. */
export function CustomWidgetCard({ def, item, now, onScope }: WidgetProps) {
  const fn = useCallback((bg: boolean) => dashboardApi.customData(def.id, bg), [def.id]);
  const { data, error, reload } = useLoad<WidgetData>(fn, 30000, LIVE);
  const preparing = !!data?.preparing;
  // A step is running to make the rows: look again in a few seconds (this is waiting for one answer, not a refresh timer).
  useLoopWhile(preparing, reload);
  const c = def.custom;
  const link = c?.settings?.link;
  return (
    <Card def={def} id={item.id} count={data && data.view !== "number" ? data.count : null} onScope={onScope} href={link || undefined}>
      {error && !data ? <p className="wempty">This could not be loaded.</p> : !data ? <div className="wskel" aria-busy="true" /> : preparing ? <p className="wempty" aria-busy="true">Preparing…</p> : (
        <Body d={data} view={item.size === "s" && def.view === "table" ? "list" : def.view} now={now} />
      )}
      {data?.note && !preparing && <p className="wmuted">{data.note}</p>}
    </Card>
  );
}

function Body({ d, view, now }: { d: WidgetData; view: string; now: number }) {
  if (view === "number" || (view === "chart" && d.value !== undefined && !d.series?.length)) {
    return <><div className="wbig">{d.value !== undefined ? fmt(d.value) : d.count}{d.unit && <span className="wmuted"> {d.unit}</span>}</div>{d.series && <Line points={d.series} />}</>;
  }
  if (view === "chart") return <>{d.value !== undefined && <div className="wbig">{fmt(d.value)}{d.unit && <span className="wmuted"> {d.unit}</span>}</div>}<Line points={d.series ?? []} />{!d.series?.length && <p className="wempty">Nothing to draw yet.</p>}</>;
  if (d.rows.length === 0) return d.note ? null : <p className="wempty">Nothing here.</p>;
  if (view === "table") {
    return (
      <table className="wtable"><thead><tr><th scope="col">Name</th><th scope="col">Detail</th><th scope="col">Value</th></tr></thead>
        <tbody>{d.rows.map((r, i) => <tr key={i}><td>{r.href?.startsWith("/") && !r.href.startsWith("//") ? <a href={r.href} onClick={onLink}>{r.label}</a> : r.label}</td><td>{r.detail}</td><td>{r.value}</td></tr>)}</tbody></table>
    );
  }
  if (view === "line-of-changes") {
    return <ul className="wlist wchanges">{d.rows.map((r, i) => <li key={i} className="wrow"><div className="wtx"><b>{r.label}</b><span className="wmuted">{r.detail}</span></div>{r.state && <Status state={r.state as State} />}</li>)}</ul>;
  }
  return <ul className="wlist">{d.rows.map((r, i) => <Row key={i} r={r} now={now} />)}</ul>;
}

function useLoopWhile(on: boolean, fn: () => void) {
  useEffect(() => {
    if (!on) return;
    const t = window.setInterval(fn, 3000);
    return () => window.clearInterval(t);
  }, [on, fn]);
}

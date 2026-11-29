import { useEffect } from "react";
import type { WidgetData } from "../../api/dashboard";
import { ago } from "../../format";
import { Status, type State } from "../../kit/Status";
import { onLink } from "../../router";
import type { BodyProps } from "../contract";

const local = (href?: string) => !!href && href.startsWith("/") && !href.startsWith("//");

function Line({ points }: { points: { at: number; value: number }[] }) {
  if (points.length < 2) return null;
  const max = Math.max(...points.map((p) => p.value), 1);
  const d = points.map((p, i) => `${(100 * i) / (points.length - 1)},${28 - (26 * p.value) / max}`).join(" ");
  return <svg className="wspark" viewBox="0 0 100 30" preserveAspectRatio="none" role="img" aria-label={`Trend over ${points.length} points, from ${points[0].value} to ${points[points.length - 1].value}`}><polyline fill="none" stroke="var(--signal)" strokeWidth="2" vectorEffect="non-scaling-stroke" points={d} /></svg>;
}

const fmt = (v: number) => (Math.abs(v) >= 100 ? String(Math.round(v)) : String(Math.round(v * 10) / 10));

/** A custom widget drawn from the view its definition names, with data the server read for this person. While a step is making
 * its rows the body looks again every few seconds (it is waiting for one answer, not refreshing). */
export default function Custom({ data: d, ctx, size, reload }: BodyProps<WidgetData>) {
  useEffect(() => {
    if (!d.preparing) return;
    const t = window.setInterval(reload, 3000);
    return () => window.clearInterval(t);
  }, [d.preparing, reload]);
  const view = size === "s" && d.view === "table" ? "list" : d.view;
  return (
    <>
      {d.preparing ? <p className="wempty" aria-busy="true">Preparing…</p> : <View d={d} view={view} now={ctx.now} />}
      {d.note && !d.preparing && <p className="wmuted">{d.note}</p>}
    </>
  );
}

function View({ d, view, now }: { d: WidgetData; view: string; now: number }) {
  if (view === "number" || (view === "chart" && d.value !== undefined && !d.series?.length)) {
    return <><div className="wbig">{d.value !== undefined ? fmt(d.value) : d.count}{d.unit && <span className="wmuted"> {d.unit}</span>}</div>{d.series && <Line points={d.series} />}</>;
  }
  if (view === "chart") return <>{d.value !== undefined && <div className="wbig">{fmt(d.value)}{d.unit && <span className="wmuted"> {d.unit}</span>}</div>}<Line points={d.series ?? []} />{!d.series?.length && <p className="wempty">Nothing to draw yet.</p>}</>;
  if (d.rows.length === 0) return d.note ? null : <p className="wempty">Nothing here.</p>;
  if (view === "table") {
    return (
      <table className="wtable"><thead><tr><th scope="col">Name</th><th scope="col">Detail</th><th scope="col">Value</th></tr></thead>
        <tbody>{d.rows.map((r, i) => <tr key={i}><td>{local(r.href) ? <a href={r.href} onClick={onLink}>{r.label}</a> : r.label}</td><td>{r.detail}</td><td>{r.value}</td></tr>)}</tbody></table>
    );
  }
  if (view === "line-of-changes") {
    return <ul className="wlist wchanges">{d.rows.map((r, i) => <li key={i} className="wrow"><div className="wtx"><b>{r.label}</b><span className="wmuted">{r.detail}</span></div>{r.state && <Status state={r.state as State} />}</li>)}</ul>;
  }
  return (
    <ul className="wlist">{d.rows.map((r, i) => (
      <li key={i} className="wrow">
        {r.state && <Status state={r.state as State} />}
        <div className="wtx">
          {local(r.href) ? <a href={r.href} onClick={onLink}><b>{r.label}</b></a> : <b>{r.label}</b>}
          {r.detail && <span className="wmuted">{r.detail}{r.at ? ` · ${ago(r.at, now)}` : ""}</span>}
        </div>
        {r.value && <div className="waside"><span className="vchip">{r.value}</span></div>}
      </li>
    ))}</ul>
  );
}

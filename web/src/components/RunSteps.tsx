import "../styles/pipes.css";
import { useState } from "react";
import { type DeploymentView, type RunDetail, type StepView } from "../api";
import { duration, elapsed } from "../format";
import { DeploymentRollback } from "./Rollback";
import { phaseLabel, phaseTone } from "./Deployment";
import { Link, StatusPill, shownStatus } from "./ui";
import { stepClass } from "../pipelines/data";
import { terms } from "../terms";

/** The steps of a Flight, grouped by stage (the steps in one stage run at the same time). */
export function StepList({ run, selected, onSelect, now }: { run: RunDetail; selected: string | null; onSelect: (id: string) => void; now: number }) {
  const byId = new Map(run.step_list.map((s) => [s.id, s]));
  const levels = run.levels?.length ? run.levels : [run.step_list.map((s) => s.id)];
  return (
    <nav className="fl-steps" aria-label="Steps of this Flight">
      {levels.map((ids, i) => (
        <div key={i}>
          <div className="g">Stage {i + 1}{ids.length > 1 ? ", together" : ""}</div>
          {ids.map((id) => byId.get(id)).filter((s): s is StepView => !!s).map((s) => (
            <button key={s.id} type="button" aria-current={selected === s.id ? "true" : undefined} onClick={() => onSelect(s.id)}>
              <span className={"sd"} aria-hidden="true"><i className={stepClass(shownStatus(s))} /></span>
              <span>{s.id}</span><span className="visually-hidden">, {shownStatus(s)}</span>
              <span className="t">{s.started_at > 0 ? elapsed(s.started_at, s.finished_at, now) : s.status === "waiting" ? "waiting" : ""}</span>
            </button>
          ))}
        </div>
      ))}
    </nav>
  );
}

interface Hit { step: string; seq: number; text: string }

/** Searches the logs of every step of the Flight on the server (the newest attempt of each, bounded in matches, bytes and
 * time) and opens a match in its step. The matches arrive as lines of JSON and are shown as they come. */
export function FlightSearch({ run, onOpen }: { run: RunDetail; onOpen: (step: string, seq: number) => void }) {
  const [q, setQ] = useState("");
  const [hits, setHits] = useState<Hit[] | null>(null);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const go = async () => {
    const needle = q.trim();
    if (!needle) { setHits(null); return; }
    setBusy(true); setNote(""); setHits([]);
    try {
      const resp = await fetch(`/api/v1/runs/${encodeURIComponent(run.id)}/log-search?q=${encodeURIComponent(needle)}`, { credentials: "same-origin" });
      if (!resp.ok || !resp.body) throw new Error(((await resp.json().catch(() => null)) as { error?: string } | null)?.error ?? `the search failed (${resp.status})`);
      const reader = resp.body.getReader();
      const dec = new TextDecoder();
      let buf = "";
      for (;;) {
        const { value, done } = await reader.read();
        buf += dec.decode(value ?? new Uint8Array(), { stream: !done });
        const lines = buf.split("\n");
        buf = done ? "" : lines.pop() ?? "";
        const fresh: Hit[] = [];
        for (const l of lines) {
          if (!l.trim()) continue;
          const o = JSON.parse(l) as { done?: boolean; truncated?: boolean; reason?: string } & Hit;
          if (o.done) { if (o.truncated) setNote(`The search stopped early (${o.reason} limit): narrow the text.`); } else fresh.push(o);
        }
        if (fresh.length) setHits((h) => [...(h ?? []), ...fresh]);
        if (done) break;
      }
    } catch (e) { setNote(e instanceof Error ? e.message : "the search failed"); }
    setBusy(false);
  };
  return (
    <div>
      <form className="logbar" role="search" onSubmit={(e) => { e.preventDefault(); void go(); }}>
        <input type="search" aria-label={terms().say("Search the whole {Run}'s logs")} placeholder={terms().say("Search the whole {Run}'s logs")} value={q} onChange={(e) => setQ(e.target.value)} />
        <button type="submit" className="btn btn-sm" disabled={busy}>{busy ? "Searching…" : "Search"}</button>
        {hits && <button type="button" className="btn btn-sm" onClick={() => { setHits(null); setNote(""); }}>Clear</button>}
      </form>
      {note && <p className="faint small" role="status">{note}</p>}
      {hits && (
        <div className="pp-hits" role="region" aria-label="Matches in the logs">
          {hits.length === 0 ? <p className="faint small" style={{ padding: "6px 10px", margin: 0 }}>{busy ? "Searching…" : "No line matches."}</p>
            : hits.map((h) => <button key={h.step + h.seq} type="button" onClick={() => onOpen(h.step, h.seq)}><b>{h.step}</b> #{h.seq}  {h.text}</button>)}
        </div>
      )}
    </div>
  );
}

/** The steps as a table: their stage, what they need and how long they took. */
export function OutlineTab({ run, now, onSelect }: { run: RunDetail; now: number; onSelect: (id: string) => void }) {
  const stage = new Map<string, number>();
  (run.levels ?? []).forEach((ids, i) => ids.forEach((id) => stage.set(id, i + 1)));
  return (
    <table className="fl-outline">
      <caption className="visually-hidden">The steps of this Flight</caption>
      <thead><tr><th scope="col">Stage</th><th scope="col">Step</th><th scope="col">Kind</th><th scope="col">Needs</th><th scope="col">State</th><th scope="col">Took</th></tr></thead>
      <tbody>
        {run.step_list.map((s) => (
          <tr key={s.id}>
            <td>{stage.get(s.id) ?? ""}</td>
            <td><button type="button" className="linkbtn" onClick={() => onSelect(s.id)}>{s.id}</button></td>
            <td>{s.kind ?? "step"}</td><td>{(s.needs ?? []).join(", ") || "–"}</td>
            <td><StatusPill status={shownStatus(s)} /></td>
            <td>{s.started_at > 0 ? duration((s.finished_at || now) - s.started_at) : "–"}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

/** The Launches this Flight made or waits to make, each with what it is now and a Roll back where the server offers one. */
export function LaunchesTab({ run }: { run: RunDetail }) {
  const deps: DeploymentView[] = run.deployments ?? [];
  const waiting = run.step_list.filter((s) => (s.kind === "deploy" || s.kind === "rollout") && !deps.some((d) => d.step === s.id) && s.status !== "skipped");
  return (
    <div className="pp-list">
      {deps.length === 0 && waiting.length === 0 && <div className="item faint">{terms().say("This {run} made no {deploy:plain} and has none to make.")}</div>}
      {deps.map((d) => (
        <div className="item" key={d.id}>
          <b style={{ minWidth: 120 }}>{d.environment}</b>
          <span className={"pill " + (phaseTone(d.phase) === "ok" ? "pill-ok" : phaseTone(d.phase) === "bad" ? "pill-bad" : phaseTone(d.phase) === "run" ? "pill-run" : phaseTone(d.phase) === "wait" ? "pill-wait" : "pill-idle")}>{phaseLabel(d.phase)}</span>
          <span className="grow">{d.service} · {d.version}{d.previous_version ? ` (was ${d.previous_version})` : ""}{d.detail ? ` · ${d.detail}` : ""}</span>
          <span className="acts"><Link href={`/runs/${run.id}?launch=${encodeURIComponent(d.id)}`}>Open this Launch</Link><DeploymentRollback d={d} /></span>
        </div>
      ))}
      {waiting.map((s) => <div className="item" key={s.id}><b style={{ minWidth: 120 }}>{s.environment || s.id}</b><span className={"pill " + (s.status === "waiting" ? "pill-wait" : "pill-idle")}>{s.status === "waiting" ? "waiting" : "not started"}</span><span className="grow">{s.id}</span></div>)}
    </div>
  );
}

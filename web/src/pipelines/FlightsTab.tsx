import { useMemo, useState } from "react";
import { api, type RunSummary } from "../api";
import { canOperate, useMe } from "../auth";
import { ErrorBox } from "../components/ui";
import { ago, shortSha } from "../format";
import { navigate, onLink } from "../router";
import { startKind, stateOfRow, took, type StartKind } from "./data";

const KINDS: StartKind[] = ["push", "tag", "by hand", "webhook", "schedule", "pull request"];
const STATE_CLS: Record<string, string> = { running: "pill-run", waiting: "pill-wait", passed: "pill-ok", failed: "pill-bad", canceled: "pill-idle", never: "pill-idle" };
const WORD: Record<string, string> = { running: "Running", waiting: "Waiting", passed: "Passed", failed: "Failed", canceled: "Canceled" };
const DAYS: [string, number][] = [["Last 7 days", 7], ["Last 30 days", 30], ["Last 90 days", 90], ["All loaded", 0]];
const PAGE = 25;

export const pillOf = (r: RunSummary) => { const s = stateOfRow(r); return <span className={"pill " + STATE_CLS[s]}>{WORD[s]}</span>; };

/** Who or what started a Flight, in a few words. */
export function startedText(r: RunSummary): string {
  const k = startKind(r);
  const who = r.actor || r.author || "someone";
  return k === "push" ? `push · ${who}` : k === "tag" ? `tag push · ${who}` : k === "schedule" ? "schedule" : k === "webhook" ? `webhook · ${who.replace(/^webhook:/, "")}`
    : k === "pull request" ? `pull request · ${who}` : k === "draft" ? `draft · ${who}` : `by hand · ${who}`;
}

/** Re-runs a whole Flight: a new Flight at the same commit, every step again. */
export function ReRun({ run }: { run: RunSummary }) {
  const me = useMe();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  if (!canOperate(me, run.project) || !run.steps.length || run.needs_newer_server) return null;
  const go = async () => {
    setBusy(true); setErr(null);
    try { const n = await api.rerun(run.id, run.steps[0].id); navigate(`/runs/${n.id}`); } catch (e) { setErr(e); setBusy(false); }
  };
  return <><button type="button" className="btn btn-sm" disabled={busy} onClick={go} aria-label={`Re-run Flight #${run.number}`}>Re-run</button>{err ? <ErrorBox error={err} /> : null}</>;
}

/** The Flights of one pipeline, with filters and a Logs and a Re-run on each. */
export function FlightsTab({ runs, now, full }: { runs: RunSummary[]; now: number; full: boolean }) {
  const me = useMe();
  const [ref, setRef] = useState("");
  const [who, setWho] = useState<"all" | "mine" | "failed" | "running">("all");
  const [kind, setKind] = useState("");
  const [days, setDays] = useState(30);
  const [shown, setShown] = useState(PAGE);
  const refs = useMemo(() => [...new Set(runs.map((r) => r.branch || r.tag).filter(Boolean))].sort(), [runs]);
  const list = runs.filter((r) => {
    if (ref && (r.branch || r.tag) !== ref) return false;
    if (kind && startKind(r) !== kind) return false;
    if (days && now - r.created_at > days * 86400000) return false;
    if (who === "mine") return r.actor === me?.user;
    if (who === "failed") return r.status === "failed";
    if (who === "running") return stateOfRow(r) === "running" || stateOfRow(r) === "waiting";
    return true;
  });
  return (
    <section aria-label="Flights of this pipeline">
      <div className="pp-bar">
        <select aria-label="Branch or tag" value={ref} onChange={(e) => setRef(e.target.value)}>
          <option value="">⎇ All branches and tags</option>
          {refs.map((r) => <option key={r} value={r}>{r}</option>)}
        </select>
        <div className="pp-tabs" role="group" aria-label="Which Flights">
          {(["all", "mine", "failed", "running"] as const).map((t) => <button key={t} type="button" aria-pressed={who === t} onClick={() => setWho(t)}>{t[0].toUpperCase() + t.slice(1)}</button>)}
        </div>
        <select aria-label="Started by" value={kind} onChange={(e) => setKind(e.target.value)}>
          <option value="">Started by: anything</option>
          {KINDS.map((k) => <option key={k} value={k}>{k}</option>)}
        </select>
        <select aria-label="Dates" value={days} onChange={(e) => setDays(Number(e.target.value))}>
          {DAYS.map(([l, d]) => <option key={d} value={d}>{l}</option>)}
        </select>
      </div>
      <div className="pp-list">
        {list.length === 0 && <div className="item faint">No Flight matches these filters.</div>}
        {list.slice(0, shown).map((r) => (
          <div className="item" key={r.id}>
            {pillOf(r)}
            <a href={`/runs/${r.id}`} onClick={onLink}><b>Flight #{r.number}</b></a>
            <span className="grow">{r.branch || r.tag || (r.pull_request ? `PR #${r.pull_request}` : "–")} · <code>{shortSha(r.sha) || "–"}</code> · {startedText(r)}
              {r.message ? <span className="faint"> · {r.message}</span> : null}</span>
            <span className="faint">{took(r, now)}</span>
            <span className="faint" style={{ width: 70, textAlign: "right" }}>{ago(r.created_at, now)}</span>
            <span className="acts">
              <a className="btn btn-sm" href={`/runs/${r.id}`} onClick={onLink} aria-label={`Logs of Flight #${r.number}`}>Logs</a>
              <ReRun run={r} />
            </span>
          </div>
        ))}
      </div>
      <div className="pp-bar" style={{ marginTop: 8 }}>
        <span className="pp-note" style={{ margin: 0 }}>Showing {Math.min(shown, list.length)} of {list.length}{full ? " (the newest 500 are loaded)" : ""}. Flights are kept by the history policy; older ones are in the archive (Settings, History).</span>
        {shown < list.length && <button type="button" className="btn btn-sm grow" style={{ marginLeft: "auto" }} onClick={() => setShown((n) => n + PAGE)}>Older ›</button>}
      </div>
    </section>
  );
}

import { useCallback, useEffect, useMemo, useState } from "react";
import { api, type EnvironmentView, type RunSummary, type UnitView } from "../api";
import { RollbackControl } from "../components/Rollback";
import { phaseLabel } from "../components/Deployment";
import { CopyLink } from "../components/CopyLink";
import { ErrorBox, Mono } from "../components/ui";
import { duration, ago } from "../format";
import { useLoad } from "../guided/useLoad";
import { Sheet } from "../kit/layout";
import { onLink } from "../router";
import { terms } from "../terms";
import { triggersApi, type InputsInfo } from "../triggers";
import { median, type PRow } from "./data";
import type { PipelineInfo } from "../pipelineFiles";

// ---- Deployed applications ----

type AppState = "healthy" | "launching" | "degraded" | "drifted" | "unknown";
const PILL: Record<AppState, string> = { healthy: "pill-ok", launching: "pill-run", degraded: "pill-bad", drifted: "pill-wait", unknown: "pill-idle" };
const WORDS: Record<AppState, string> = { healthy: "Healthy", launching: "Launching", degraded: "Degraded", drifted: "Drifted", unknown: "Not observed" };

interface AppRow { key: string; unit: UnitView; env: string; cluster: string; state: AppState }

function stateOfUnit(u: UnitView): AppState {
  const d = u.last;
  if (u.live?.drift) return "drifted";
  if (!d) return "unknown";
  if (d.verdict === "failed" || ["degraded", "sync_failed", "rollout_aborted", "app_missing", "source_error"].includes(d.phase)) return "degraded";
  if (!d.verdict || ["syncing", "progressing", "rollout_progressing", "rollout_paused", "command_pending", "sync_blocked"].includes(d.phase)) return "launching";
  return d.phase === "healthy" || d.verdict === "deployed" ? "healthy" : "unknown";
}

/** Every application this pipeline launched and where it stands now. The server keeps no list of applications for one
 * pipeline, so it is worked out: the services of the repository, in each environment, whose current or newest
 * deployment was made by a Flight of this pipeline. */
export function AppsTab({ repo, runIds, groupNames }: { repo: string; runIds: Set<string>; groupNames: (repo: string) => string }) {
  const fn = useCallback((bg: boolean) => api.environments(bg), []);
  const envs = useLoad(fn, 10000);
  const [q, setQ] = useState("");
  const [view, setView] = useState<"all" | "bad" | "launching" | "drifted">("all");
  const [env, setEnv] = useState("");
  const [group, setGroup] = useState<"none" | "project" | "cluster" | "version">("none");
  const rows = useMemo<AppRow[]>(() => (envs.data ?? []).flatMap((e: EnvironmentView) => e.services
    .filter((u) => u.project === repo && ((u.current && runIds.has(u.current.run)) || (u.last && runIds.has(u.last.run_id))))
    .map((u) => ({ key: `${e.name}/${u.service}`, unit: u, env: e.name, cluster: e.target, state: stateOfUnit(u) }))), [envs.data, repo, runIds]);
  const envNames = [...new Set(rows.map((r) => r.env))].sort();
  const shown = rows.filter((r) => (!env || r.env === env) && (!q || r.unit.service.toLowerCase().includes(q.toLowerCase()))
    && (view === "all" || (view === "bad" ? r.state === "degraded" || r.state === "drifted" : view === "launching" ? r.state === "launching" : r.state === "drifted")));
  const n = (s: AppState) => rows.filter((r) => r.state === s).length;
  const gkey = (r: AppRow) => group === "project" ? groupNames(repo) : group === "cluster" ? r.cluster || "no cluster" : group === "version" ? r.unit.current?.version ?? "no version" : "";
  const groups = [...new Set(shown.map(gkey))].sort();
  return (
    <section aria-label={terms().say("{Deploy:did} applications")}>
      <p className="pp-note" style={{ marginTop: 0 }}>Every application this pipeline launches, and where each one stands now. The server keeps no list of applications for one pipeline, so this is worked out from the Launches its Flights made.</p>
      <ErrorBox error={envs.error} />
      <div className="pp-stats">
        <div className="pp-stat"><h2>Applications</h2><div className="big">{rows.length}</div></div>
        <div className="pp-stat"><h2>Healthy</h2><div className="big" style={{ color: "var(--ok)" }}>{n("healthy")}</div></div>
        <div className="pp-stat"><h2>Launching now</h2><div className="big" style={{ color: "var(--signal)" }}>{n("launching")}</div></div>
        <div className="pp-stat"><h2>Degraded or drifted</h2><div className="big" style={{ color: "var(--bad)" }}>{n("degraded") + n("drifted")}</div></div>
      </div>
      <div className="pp-bar">
        <input type="search" aria-label="Find an application" placeholder="Find an application" value={q} onChange={(e) => setQ(e.target.value)} />
        <div className="pp-tabs" role="group" aria-label="Which applications">
          {([["all", "All"], ["bad", "Not healthy"], ["launching", "Launching"], ["drifted", "Drifted"]] as const).map(([k, l]) => <button key={k} type="button" aria-pressed={view === k} onClick={() => setView(k)}>{l}</button>)}
        </div>
        <div className="grow">
          <select aria-label={terms().say("{Environment}")} value={env} onChange={(e) => setEnv(e.target.value)}>
            <option value="">{terms().say("{Environment}: all")}</option>
            {envNames.map((e) => <option key={e} value={e}>{e}</option>)}
          </select>
          <select aria-label="Group by" value={group} onChange={(e) => setGroup(e.target.value as typeof group)}>
            <option value="none">Group by: none</option><option value="project">{terms().say("Group by: {unit}")}</option><option value="cluster">Group by: cluster</option><option value="version">Group by: version</option>
          </select>
        </div>
      </div>
      <div className="pp-list">
        {envs.data && shown.length === 0 && <div className="item faint">{rows.length ? "No application matches." : "No Launch of this pipeline is recorded yet."}</div>}
        {groups.map((g) => (
          <div key={g || "all"}>
            {g && <div className="item" style={{ background: "var(--sheet-2)" }}><b>{g}</b></div>}
            {shown.filter((r) => gkey(r) === g).map((r) => (
              <div className="item" key={r.key}>
                <span className={"pill " + PILL[r.state]}>{WORDS[r.state]}</span>
                <b style={{ minWidth: 160 }}>{r.unit.service}</b>
                <span className="faint">{r.unit.current?.version ?? r.unit.last?.version ?? "–"}{r.unit.last?.previous_version ? ` (was ${r.unit.last.previous_version})` : ""}</span>
                <span className="grow">{r.env}{r.cluster ? ` · ${r.cluster}` : ""}{r.unit.last?.phase ? ` · ${phaseLabel(r.unit.last.phase)}` : ""}{r.unit.live?.drift_detail ? ` · ${r.unit.live.drift_detail}` : ""}</span>
                <span className="acts">
                  {r.unit.last && <a className="btn btn-sm" href={`/runs/${r.unit.last.run_id}?launch=${encodeURIComponent(r.unit.last.id)}`} onClick={onLink} aria-label={`Open ${r.unit.service} in ${r.env}`}>Open</a>}
                  <RollbackControl action={r.unit.rollback} unit={{ project: r.unit.project, service: r.unit.service, environment: r.env }} compact />
                </span>
              </div>
            ))}
          </div>
        ))}
      </div>
      <p className="pp-note">Opening an application shows its own Launch page with the rollout, traffic share, pauses and health checks.</p>
    </section>
  );
}

// ---- Insights ----

/** Step durations of the newest finished Flights: the list of Flights holds none, so a few Flights are read in full. */
export function useStepTimes(runs: RunSummary[]): Map<string, number[]> | null {
  const ids = runs.filter((r) => r.finished_at > 0).slice(0, 6).map((r) => r.id).join(",");
  const [t, setT] = useState<Map<string, number[]> | null>(null);
  useEffect(() => {
    let alive = true;
    Promise.all((ids ? ids.split(",") : []).map((id) => api.run(id, true).catch(() => null))).then((all) => {
      if (!alive) return;
      const m = new Map<string, number[]>();
      for (const r of all) for (const s of r?.step_list ?? []) if (s.started_at > 0 && s.finished_at > 0 && s.status === "succeeded") m.set(s.id, [...(m.get(s.id) ?? []), s.finished_at - s.started_at]);
      setT(m);
    });
    return () => { alive = false; };
  }, [ids]);
  return t;
}

export function InsightsTab({ runs, times }: { runs: RunSummary[]; times: Map<string, number[]> | null }) {
  const done = runs.filter((r) => r.finished_at > 0 && r.started_at > 0).slice(0, 40).reverse();
  const durs = done.map((r) => r.finished_at - r.started_at);
  const max = Math.max(1, ...durs);
  const slow = [...(times ?? [])].map(([id, v]) => [id, median(v) ?? 0] as const).sort((a, b) => b[1] - a[1]).slice(0, 6);
  const causes = new Map<string, number>();
  for (const r of runs.filter((x) => x.status === "failed").slice(0, 60)) {
    const s = r.steps.find((x) => x.status === "failed");
    const k = s ? `${s.id}${s.reason ? `: ${s.reason}` : ""}` : "no step named";
    causes.set(k, (causes.get(k) ?? 0) + 1);
  }
  const wait = median(runs.filter((r) => r.started_at > 0).slice(0, 60).map((r) => r.started_at - r.created_at));
  return (
    <section className="pp-grid" aria-label="Insights">
      <div className="pp-card"><h3>Duration trend</h3>
        {durs.length === 0 ? <p className="faint">No finished Flight yet.</p> : (
          <div className="pp-bars" role="img" aria-label={`Duration of the last ${durs.length} finished Flights, from ${duration(Math.min(...durs))} to ${duration(max)}`}>
            {done.map((r, i) => <span key={r.id} className={r.status === "failed" ? "bad" : ""} style={{ height: `${Math.max(3, (durs[i] / max) * 100)}%` }} title={`#${r.number}: ${duration(durs[i])}`} />)}
          </div>)}
        <p className="faint small">Oldest to newest; red bars failed.</p></div>
      <div className="pp-card"><h3>Slowest steps</h3>
        {times === null ? <p className="faint">Reading the newest Flights…</p> : slow.length === 0 ? <p className="faint">No step time yet.</p>
          : slow.map(([id, ms]) => <div className="item" key={id} style={{ display: "flex", padding: "3px 0" }}>{id}<b style={{ marginLeft: "auto" }}>{duration(ms)}</b></div>)}
        <p className="faint small">Median of the newest finished Flights.</p></div>
      <div className="pp-card"><h3>Failure causes</h3>
        {causes.size === 0 ? <p className="faint">None in the Flights loaded.</p> : [...causes].sort((a, b) => b[1] - a[1]).slice(0, 6).map(([k, n]) => <div key={k} style={{ display: "flex", gap: 8, padding: "3px 0" }}><span>{k}</span><b style={{ marginLeft: "auto" }}>{n}</b></div>)}</div>
      <div className="pp-card"><h3>Queue wait</h3><div className="big" style={{ fontSize: 24, fontWeight: 700 }}>{wait === null ? "–" : duration(wait)}</div><p className="faint small">Median between a Flight being asked for and its first step starting.</p></div>
    </section>
  );
}

// ---- Ways to run it ----

export function WaysTab({ row, info, onRun, now }: { row: PRow; info: PipelineInfo | undefined; onRun: () => void; now: number }) {
  const fn = useCallback((bg: boolean) => triggersApi.schedules(row.repo, bg), [row.repo]);
  const sched = useLoad(fn, 30000);
  const origin = typeof location === "undefined" ? "" : location.origin;
  const file = row.key;
  const calledBy = row.runs.filter((r) => r.event === "webhook").length;
  const curl = `curl -X POST -H "Authorization: Bearer $LAUNCHWAY_TOKEN" \\\n  ${origin}/api/v1/projects/${encodeURIComponent(row.repo)}/runs \\\n  -d '{"ref":"main"${file ? `,"pipeline_file":"${file}"` : ""},"inputs":{}}'`;
  const cli = `launchway runs start ${row.repo} --ref main -i name=value`;
  const mcp = `start_run { project: "${row.repo}", ${file ? `pipeline_file: "${file}", ` : ""}ref: "main", inputs: {...} }`;
  return (
    <section className="pp-grid" aria-label="Ways to run it">
      <div className="pp-card"><h3>By hand</h3><p className="faint">People with the operator role on {row.repo}, with the run form (its inputs come from the file).</p><button type="button" className="btn btn-primary" onClick={onRun}>Run pipeline</button></div>
      <div className="pp-card"><h3>From the file</h3>
        {(info?.triggers ?? row.triggers).length === 0 ? <p className="faint">The file names no trigger: it runs only by hand.</p> : (info?.triggers ?? row.triggers).map((t) => <div key={t}><Mono>{t}</Mono></div>)}
        <h3 style={{ marginTop: 12 }}>Schedules</h3>
        {sched.data?.schedules.length ? sched.data.schedules.map((s) => <div key={s.key}><Mono>{s.cron}</Mono> <span className="faint">{s.timezone} · next {ago(s.next, now).includes("ago") ? "due" : new Date(s.next).toLocaleString()}</span></div>) : <p className="faint">{sched.data ? "None." : "Reading…"}</p>}
        <p className="faint small">Schedules belong to the repository's file at its default branch; the Flights they start are marked "schedule".</p></div>
      <div className="pp-card wide"><h3>Webhooks</h3>
        {(sched.data?.webhooks ?? []).length === 0 ? <p className="faint">{sched.data ? "The file declares no webhook." : "Reading…"}</p> : sched.data!.webhooks.map((w) => (
          <div className="item" key={w.name} style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
            <code style={{ flex: 1 }}>POST {origin}/api/v1/projects/{encodeURIComponent(row.repo)}/webhooks/{encodeURIComponent(w.name)}</code>
            <span className="faint">{w.configured ? (w.auth === "hmac" ? "signed (HMAC)" : "token") : "secret not set"}</span><CopyLink />
          </div>))}
        <p className="faint small">Deliveries and why each did or did not start a Flight are in the event log. The secret is never shown here, and there is no test delivery yet: send one with curl.</p></div>
      <div className="pp-card wide"><h3>API, command line and agents</h3><pre>{curl}</pre><pre>{cli}</pre><pre>{`# MCP\n${mcp}`}</pre>
        <p className="faint small">A token limited to this repository with the operator role is enough; the inputs are checked as the form checks them. The command line starts the default pipeline of a branch: to start another file use the API or MCP.</p></div>
      <div className="pp-card"><h3>Called by other pipelines</h3><p className="faint">{calledBy ? `${calledBy} of the Flights loaded were started by a webhook.` : "The server marks no Flight as started by another pipeline; a result trigger in another file shows in that file's triggers."}</p></div>
      <div className="pp-card"><h3>Calls</h3><p className="faint">Steps that start other pipelines are in the definition (the Graph tab).</p></div>
    </section>
  );
}

// ---- Run form ----

export function FormTab({ row, branch, onRun }: { row: PRow; branch: string; onRun: () => void }) {
  const fn = useCallback(() => triggersApi.inputs(row.repo, branch, row.key).catch(() => null as InputsInfo | null), [row.repo, row.key, branch]);
  const inputs = useLoad(fn);
  return (
    <Sheet title="Run form" actions={<button type="button" className="btn btn-primary" onClick={onRun}>Open the form</button>}>
      <div className="sh-b">
        <p className="faint">The run form is made from the inputs in the file; the command line, API and MCP take the same inputs.</p>
        {inputs.data === null ? <p className="faint">The inputs are read at the branch you choose in the form.</p> : inputs.data.inputs.length === 0 ? <p>This pipeline takes no input.</p>
          : <ul>{inputs.data.inputs.map((i) => <li key={i.name}><Mono>{i.name}</Mono> <span className="faint">{i.type}{i.required ? ", required" : ""}{i.description ? ` · ${i.description}` : ""}</span></li>)}</ul>}
      </div>
    </Sheet>
  );
}

// ---- Settings ----

export function SettingsTab({ row, steps, supersede }: { row: PRow; steps: { environment?: string; kind?: string }[]; supersede: boolean | undefined }) {
  const envs = [...new Set(steps.map((s) => s.environment).filter(Boolean))];
  return (
    <section aria-label="Settings" className="pp-list">
      <div className="item"><b style={{ minWidth: 200 }}>Concurrency</b><span className="grow">{supersede ? "A new Flight of a push or pull request cancels the older ones of the same branch." : "Flights of a branch run side by side."} Set in the file.</span></div>
      <div className="item"><b style={{ minWidth: 200 }}>Who can run it</b><span className="grow">People with the operator role on {row.repo}. A Launch to a protected {terms().lower("environment")} needs a {terms().lower("clearance")}.</span><a href="/settings/access" onClick={onLink}>People and access</a></div>
      <div className="item"><b style={{ minWidth: 200 }}>{terms().say("{Environments}")} it may launch to</b><span className="grow">{envs.length ? envs.join(", ") : "The file names none."}</span></div>
      <div className="item"><b style={{ minWidth: 200 }}>Edit the file</b><span className="grow"><Mono>{row.path}</Mono></span><a href={`/projects/${encodeURIComponent(row.repo)}/pipeline/edit${row.key ? `?file=${encodeURIComponent(row.key)}` : ""}`} onClick={onLink}>Edit pipeline</a></div>
      <div className="item faint">Not settable for one pipeline yet: retention (it is the installation's history policy) and notifications (they are set for the repository). They are not shown as controls because nothing here would save them.</div>
    </section>
  );
}

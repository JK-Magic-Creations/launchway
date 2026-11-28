import "../styles/pipes.css";
import { lazy, Suspense, useCallback, useMemo, useState } from "react";
import { api, type Project, type RunSummary } from "../api";
import { PipelinePreview } from "../components/PipelinePreview";
import { ErrorBox, Mono } from "../components/ui";
import { ago, duration, shortSha } from "../format";
import { useLoad } from "../guided/useLoad";
import { useOverview } from "../configApi";
import { DivLoading, DivPage } from "../kit/bits";
import { LinkButton, PageHead } from "../kit/layout";
import { Tabs } from "../kit/Tabs";
import { useNow } from "../live";
import { useCrumbLabel } from "../nav/crumbs";
import { pipelineList, runFileKey, type PipelineInfo } from "../pipelineFiles";
import { onLink } from "../router";
import { terms } from "../terms";
import { oneOf, useUrlState, useViewTitle } from "../urlState";
import { useValidation } from "../validation";
import { median, keyToPath, percentile, runTone, stateOfRow, tickClass, took, useStars, type PRow } from "../pipelines/data";
import { FlightsTab, pillOf } from "../pipelines/FlightsTab";
import { AppsTab, FormTab, InsightsTab, SettingsTab, useStepTimes, WaysTab } from "../pipelines/Tabs";

const RunDialog = lazy(() => import("../pipelines/RunDialog"));
const TABS = ["flights", "apps", "graph", "insights", "ways", "form", "settings"] as const;
type Tab = (typeof TABS)[number];
const DAY = 86400000;

/** One pipeline: its running Flight, its recent Flights, how it has been doing, the applications it launched, its
 * graph, insights, the ways to run it, its run form and settings. */
export function PipelineDetailPage({ name, fileKey }: { name: string; fileKey: string }) {
  const key = keyToPath(fileKey);
  const now = useNow(15000);
  const [tab, setTab] = useUrlState("tab", "flights" as Tab, oneOf(...TABS));
  const [stars, star] = useStars();
  const [running, setRunning] = useState(false);
  const { overview } = useOverview();
  const id = `${name}/${fileKey}`;
  const fn = useCallback(async (bg: boolean) => {
    const [p, files, runs] = await Promise.all([api.project(name), pipelineList(name).catch(() => [] as PipelineInfo[]), api.runs({ project: name, pipeline_file: key || "default", limit: 500 }, bg)]);
    return { p, files, runs: runs.filter((r) => runFileKey(r) === key).sort((a, b) => b.created_at - a.created_at) };
  }, [name, key]);
  const load = useLoad(fn, 10000);
  const d = load.data;
  const file = d?.files.find((f) => f.key === key);
  const fileFn = useCallback(() => api.pipeline(name, d?.p.default_branch ?? "", key), [name, key, d?.p.default_branch]);
  const text = useLoad(fileFn);
  const { res, error: checkError } = useValidation(tab === "graph" || tab === "settings" ? text.data?.text ?? null : null, { project: name });
  const label = `${name} / ${key || "pipeline"}`;
  useCrumbLabel(label);
  useViewTitle(label);
  const runs = useMemo(() => d?.runs ?? [], [d]);
  const times = useStepTimes(runs);
  const row: PRow = useMemo(() => ({ id, repo: name, key, name: key || "pipeline", path: file?.path ?? "", triggers: file?.triggers ?? [], problem: file?.problem, runs, latest: runs[0] ?? null }), [id, name, key, file, runs]);
  const runIds = useMemo(() => new Set(runs.map((r) => r.id)), [runs]);

  if (load.error) return <DivPage><ErrorBox error={load.error} /></DivPage>;
  if (!d) return <DivPage><DivLoading>Loading…</DivLoading></DivPage>;
  const p: Project = d.p;
  const latest = row.latest;
  const unit = overview?.units?.find((u) => u.projects.includes(name));
  const live = runs.find((r) => ["running", "waiting"].includes(stateOfRow(r)));
  const shownRun: RunSummary | null = live ?? latest;
  const since30 = runs.filter((r) => now - r.created_at <= 30 * DAY);
  const fin = since30.filter((r) => r.status === "succeeded" || r.status === "failed");
  const rate = fin.length ? Math.round((fin.filter((r) => r.status === "succeeded").length / fin.length) * 100) : null;
  const durs = fin.filter((r) => r.started_at > 0 && r.finished_at > 0).map((r) => r.finished_at - r.started_at);
  const slowest = [...(times ?? [])].map(([sid, v]) => [sid, median(v) ?? 0] as const).sort((a, b) => b[1] - a[1])[0];
  const here = (r: RunSummary) => r.steps.find((s) => s.status === "running" || s.status === "waiting" || s.status === "leased");
  const editHref = `/projects/${encodeURIComponent(name)}/pipeline/edit${key ? `?file=${encodeURIComponent(key)}` : ""}`;
  const apps = tab === "apps";
  return (
    <DivPage>
      <nav aria-label="Breadcrumb" className="pp-note" style={{ marginTop: 0 }}>
        <a href="/pipelines" onClick={onLink}>Pipelines</a> › {label}
      </nav>
      <PageHead eyebrow="Pipeline" title={<>{label} {shownRun && pillOf(shownRun)}</>}
        sentence={<><Mono>{file?.path ?? row.path}</Mono> on <Mono>{p.default_branch}</Mono> · <a href={`/projects/${encodeURIComponent(name)}`} onClick={onLink}>{name}</a>
          {unit ? <> · <a href={`/units/${encodeURIComponent(unit.name)}`} onClick={onLink}>{unit.display_name || unit.name}</a></> : null}
          {row.triggers.length ? <> · triggers: {row.triggers.join(", ")}, by hand</> : <> · by hand only</>}</>}
        actions={<>
          <button type="button" className="btn" aria-pressed={stars.has(id)} onClick={() => star(id)} title="Stars are kept in this browser">{stars.has(id) ? "★ Starred" : "☆ Star"}</button>
          <LinkButton href={editHref} icon="edit">Edit pipeline</LinkButton>
          <button type="button" className="btn" onClick={() => setTab("ways")}>Schedules</button>
          <button type="button" className="btn btn-primary" onClick={() => setRunning(true)}>Run pipeline</button>
        </>} />
      {row.problem && <div className="callout callout-bad" role="alert">This pipeline file cannot be used: {row.problem}</div>}

      {shownRun ? (
        <div className={"pp-now" + (live ? "" : " idle")} role="status">
          {live ? <span className="pill pill-run">Running now</span> : <span className="pill pill-idle">Last Flight</span>}
          <b>Flight #{shownRun.number}</b>
          <span className="faint">{shownRun.branch || shownRun.tag || "–"} · {live ? (here(shownRun) ? `${stateOfRow(shownRun) === "waiting" ? "waiting at" : "at"} ${here(shownRun)!.id} · ` : "") : `${shownRun.status} · `}{took(shownRun, now)}</span>
          <span className="grow">
            <a className="btn btn-primary" href={`/runs/${shownRun.id}`} onClick={onLink}>{live ? "Open the running Flight" : "Open the last Flight"}</a>
            <a className="btn" href={`/runs/${shownRun.id}`} onClick={onLink}>Logs</a>
          </span>
        </div>
      ) : <div className="pp-now idle"><span className="pill pill-idle">Never run</span><span className="faint">No Flight of this pipeline yet.</span></div>}

      <nav className="pp-strip" aria-label="Recent Flights">
        <span className="faint" style={{ alignSelf: "center", marginRight: 4 }}>Recent Flights</span>
        {runs.slice(0, 10).map((r) => (
          <a key={r.id} href={`/runs/${r.id}`} onClick={onLink} title={`Flight #${r.number} · ${ago(r.created_at, now)}`}>
            <b>#{r.number}</b><span className="rc" aria-hidden="true"><i className={tickClass(runTone(r))} /></span><span className="faint">{ago(r.created_at, now).replace(" ago", "")}</span>
            <span className="visually-hidden">{r.status}</span>
          </a>
        ))}
        <a href="?tab=flights" onClick={(e) => { e.preventDefault(); setTab("flights", "push"); }} style={{ justifyContent: "center" }}>All {runs.length >= 500 ? "500+" : runs.length} ›</a>
      </nav>

      <div className="pp-stats">
        <div className="pp-stat"><h2>Success 30 days</h2><div className="big" style={{ color: rate === null ? undefined : rate >= 90 ? "var(--ok)" : "var(--bad)" }}>{rate === null ? "–" : `${rate}%`}</div></div>
        <div className="pp-stat"><h2>Median duration</h2><div className="big">{durs.length ? duration(median(durs)!) : "–"}</div><div className="faint small">p95 {durs.length ? duration(percentile(durs, 0.95)!) : "–"}</div></div>
        <div className="pp-stat"><h2>Flights 30 days</h2><div className="big">{since30.length}</div></div>
        <div className="pp-stat"><h2>Slowest step</h2><div className="big">{slowest ? slowest[0] : "–"}</div><div className="faint small">{slowest ? `${duration(slowest[1])} median` : times === null ? "reading…" : "no data"}</div></div>
      </div>

      <Tabs label="This pipeline" on={tab} onChange={(t) => setTab(t as Tab, "push")} tabs={[
        { id: "flights", label: `Flights ${runs.length}` }, { id: "apps", label: terms().say("{Deploy:did} applications") }, { id: "graph", label: "Graph" }, { id: "insights", label: "Insights" },
        { id: "ways", label: "Ways to run it" }, { id: "form", label: "Run form" }, { id: "settings", label: "Settings" }]} />
      <div role="tabpanel" aria-labelledby={`tab-${tab}`} style={{ marginTop: 12 }}>
        {tab === "flights" && <FlightsTab runs={runs} now={now} full={runs.length >= 500} />}
        {apps && <AppsTab repo={name} runIds={runIds} groupNames={() => unit?.display_name || unit?.name || terms().say("No {unit}")} />}
        {tab === "graph" && (<>
          <p className="pp-note" style={{ marginTop: 0 }}>The pipeline as defined in the file at {p.default_branch}{text.data?.sha ? ` (${shortSha(text.data.sha)})` : ""}; each Flight page draws the same graph, live.</p>
          <PipelinePreview res={res} error={checkError ?? text.error} />
        </>)}
        {tab === "insights" && <InsightsTab runs={runs} times={times} />}
        {tab === "ways" && <WaysTab row={row} info={file} onRun={() => setRunning(true)} now={now} />}
        {tab === "form" && <FormTab row={row} branch={p.default_branch} onRun={() => setRunning(true)} />}
        {tab === "settings" && <SettingsTab row={row} steps={res?.graph?.steps ?? []} supersede={res?.graph?.supersede} />}
      </div>
      {running && <Suspense fallback={null}><RunDialog repo={name} file={key} onClose={() => { setRunning(false); load.reload(); }} /></Suspense>}
    </DivPage>
  );
}

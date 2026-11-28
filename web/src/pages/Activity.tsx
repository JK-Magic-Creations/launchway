import { lazy, Suspense, useCallback, useMemo } from "react";
import { useMe } from "../auth";
import { api, type Project, type RunSummary } from "../api";
import { launchApi, type LaunchLineView } from "../api/launch";
import { EntityLink } from "../components/EntityLink";
import { ErrorBox, Link } from "../components/ui";
import { ago, elapsed, refLabel, shortSha, starterLabel } from "../format";
import { runSentence, trendOf } from "../guided/decide";
import { useLoad } from "../guided/useLoad";
import { LaunchLine, toStations, type LineStation } from "../kit/LaunchLine";
import { EmptyState, PageHead, Sheet } from "../kit/layout";
import { Status, stateOf, type State } from "../kit/Status";
import { RateText, TrendStrip } from "../kit/Trend";
import { useNow, useStream } from "../live";
import { approx } from "../estimate";
import { onLink } from "../router";
import { terms } from "../terms";
import { oneOf, useUrlState } from "../urlState";
import { organizeApi } from "../organizeApi";
import { historyAdminApi, historyApi, type ArchivedRun } from "../historyApi";
import { DivLoading, DivPage, SpanFaintSmall, SpanHidden, SpanMono } from "../kit/bits";

const QueuePanel = lazy(() => import("./QueuePanel"));
const EventsPage = lazy(() => import("./Events").then((m) => ({ default: m.EventsPage })));
// The same Sorties arranged by place (Wing, Squadron, Flight, pipeline), in the explorer: loaded when asked for.
const RunsExplorer = lazy(() => import("../explorer/RunsExplorer"));

const FILTERS: { key: string; label: string }[] = [
  { key: "", label: "All" }, { key: "running", label: "Running" }, { key: "failed", label: "Failed" }, { key: "succeeded", label: "Passed" },
];

const isDone = (s: string) => s === "succeeded" || s === "failed" || s === "canceled";
const TONE: Record<string, State> = { bad: "bad", wait: "wait", run: "run", hold: "hold", ok: "ok", idle: "skip" };

/** The stations of a run that has no launch line yet: its own steps. */
export function stepsAsStations(r: RunSummary): LineStation[] {
  return r.steps.map((s) => ({ key: s.id, label: s.id, state: r.waiting?.includes(s.id) ? "wait" : stateOf(s.status) }));
}

function toneOf(r: RunSummary): "bad" | "wait" | "run" | "hold" | "ok" | "idle" {
  if (r.status === "failed") return "bad";
  if (!isDone(r.status) && (r.waiting?.length ?? 0) > 0) return "wait";
  if (r.status === "running") {
    // Only a step that is running makes a run look busy; one whose active steps are all queued is holding.
    const live = r.steps.some((s) => s.status === "running" || s.status === "leased");
    return live || !r.steps.some((s) => s.status === "queued") ? "run" : "hold";
  }
  return r.status === "succeeded" ? "ok" : "idle";
}

/** Activity answers: what has happened, and what is happening. Each run is one row with its launch line,
 * one sentence about where it is and who started it; a chosen project shows how its runs have been going. */
export function ActivityPage({ events }: { events?: boolean }) {
  return events ? <Suspense fallback={null}><EventsPage /></Suspense> : <RunsActivity />;
}

function RunsActivity() {
  // Every filter is in the address, so a link or a bookmark opens the same list.
  const [project, setProject] = useUrlState("project", "");
  const [status, setStatus] = useUrlState("status", "");
  const [lane, setLane] = useUrlState("lane", "");
  // Which Sorties: all, only those that need a person (the Home page's rule) or only those in progress.
  const [show, setShow] = useUrlState("show", "all", oneOf("all", "needs", "running"));
  const [by, setBy] = useUrlState("by", "list", oneOf<"list" | "place">("list", "place"));
  // The search fields beyond those: each is in the address too. Archived runs are listed after the live ones.
  const [branch, setBranch] = useUrlState("branch", "");
  const [actor, setActor] = useUrlState("actor", "");
  const [commit, setCommit] = useUrlState("commit", "");
  const [tag, setTag] = useUrlState("tag", "");
  const [file, setFile] = useUrlState("file", "");
  const [from, setFrom] = useUrlState("from", "");
  const [to, setTo] = useUrlState("to", "");
  const search = useMemo(() => ({ project, status, lane, branch, actor, commit, tag, pipeline_file: file, from, to, limit: 100 }), [project, status, lane, branch, actor, commit, tag, file, from, to]);
  // Archived Flights (pruned, kept as bundles) are listed after the live ones when asked for.
  const [archived, setArchived] = useUrlState("archived", "");
  const extra = !!(branch || actor || commit || tag || file || from || to);
  const me = useMe();
  const now = useNow(1000, true);
  const runsFn = useCallback((bg: boolean) => (show === "all" ? (extra ? historyApi.runs(search, bg) : api.runs({ project, status, lane, limit: 100 }, bg)) : organizeApi.attentionRuns(show, bg)), [project, status, lane, show, extra, search]);
  const runs = useLoad(runsFn);
  const archFn = useCallback(() => (archived && show === "all" ? historyAdminApi.archive(search) : Promise.resolve<ArchivedRun[]>([])), [archived, show, search]);
  const arch = useLoad<ArchivedRun[]>(archFn);
  const trendFn = useCallback((bg: boolean) => (project ? api.runs({ project, limit: 30 }, bg) : Promise.resolve<RunSummary[]>([])), [project]);
  const trendRuns = useLoad(trendFn);
  const linesFn = useCallback((bg: boolean) => launchApi.lines(50, bg, project), [project]);
  const lines = useLoad(linesFn);
  const projectsFn = useCallback(() => api.projects(), []);
  const projects = useLoad<Project[]>(projectsFn);
  const live = useStream("/api/v1/stream", { run: () => { runs.reload(); lines.reload(); trendRuns.reload(); } }, () => { runs.reload(); lines.reload(); });

  const byRun = useMemo(() => new Map((lines.data ?? []).map((l) => [l.run, l])), [lines.data]);
  const list = runs.data;
  const laneNames = useMemo(() => Array.from(new Set((list ?? []).flatMap((r) => (r.lane ? [r.lane.name] : [])))).sort(), [list]);
  const counts = useMemo(() => {
    const l = list ?? [];
    return { running: l.filter((r) => !isDone(r.status) && (r.waiting?.length ?? 0) === 0).length, waiting: l.filter((r) => !isDone(r.status) && (r.waiting?.length ?? 0) > 0).length, failed: l.filter((r) => r.status === "failed").length };
  }, [list]);
  const filtered = !!(status || project || lane || show !== "all" || extra);
  const trend = trendOf(trendRuns.data ?? []);

  const sentence = list === null ? terms().say("Loading the {runs}.") : list.length === 0 ? (filtered ? terms().say("No {run} matches these filters.") : "Nothing has run yet.")
    : <>{counts.waiting > 0 && <><b>{counts.waiting} {counts.waiting === 1 ? "run is" : "runs are"} waiting for a person.</b> </>}
      {counts.failed > 0 ? <><b>{counts.failed} failed</b> in this list. </> : "No failures in this list. "}
      {counts.running > 0 ? `${counts.running} running now.` : "Nothing is running now."}</>;

  return (
    <DivPage>
      <PageHead eyebrow="Activity" title={terms().say("{Runs}")} sentence={sentence}
        actions={<span className={"vchip " + (live ? "run" : "")}><span className={live ? "st run" : "st idle"} aria-hidden="true" style={{ width: 12, height: 12 }} />{live ? "Live" : "Connecting"}</span>} />

      <div className="toolbar2">
        <div className="pillbtns" role="group" aria-label="Which runs">
          {([["all", "All"], ["needs", "Needs attention"], ["running", "In progress"]] as const).map(([k, l]) => <button key={k} type="button" aria-pressed={show === k} onClick={() => setShow(k, "push")}>{l}</button>)}
        </div>
        <div className="pillbtns" role="group" aria-label="How to show them">
          {([["list", "List"], ["place", "By place"]] as const).map(([k, l]) => <button key={k} type="button" aria-pressed={by === k} onClick={() => setBy(k, "push")}>{l}</button>)}
        </div>
        <label className="check"><input type="checkbox" checked={!!archived} onChange={(e) => setArchived(e.target.checked ? "1" : "", "push")} /> Include archived</label>
        {by === "list" && <div className="pillbtns" role="group" aria-label="Filter by state">
          {FILTERS.map((f) => <button key={f.key} type="button" aria-pressed={status === f.key} onClick={() => setStatus(f.key, "push")}>{f.label}</button>)}
        </div>}
        {(projects.data?.length ?? 0) > 1 && (
          <label className="select"><SpanHidden>{terms().say("{Project}")}</SpanHidden>
            <select value={project} onChange={(e) => setProject(e.target.value, "push")}>
              <option value="">{terms().say("All {projects}")}</option>
              {projects.data!.map((p) => <option key={p.name} value={p.name}>{p.name}</option>)}
            </select>
          </label>
        )}
        <label className="select"><SpanHidden>Branch</SpanHidden><input type="search" placeholder="Branch" value={branch} onChange={(e) => setBranch(e.target.value)} /></label>
        <label className="select"><SpanHidden>Tag</SpanHidden><input type="search" placeholder="Tag" value={tag} onChange={(e) => setTag(e.target.value)} /></label>
        <label className="select"><SpanHidden>Started by</SpanHidden><input type="search" placeholder="Started by" value={actor} onChange={(e) => setActor(e.target.value)} /></label>
        <label className="select"><SpanHidden>Commit</SpanHidden><input type="search" placeholder="Commit starts with" value={commit} onChange={(e) => setCommit(e.target.value)} /></label>
        <label className="select"><SpanHidden>Pipeline file</SpanHidden><input type="search" placeholder="Pipeline file" value={file} onChange={(e) => setFile(e.target.value)} /></label>
        <label className="select"><SpanHidden>From</SpanHidden><input type="date" value={from} onChange={(e) => setFrom(e.target.value)} /></label>
        <label className="select"><SpanHidden>To</SpanHidden><input type="date" value={to} onChange={(e) => setTo(e.target.value)} /></label>
        {laneNames.length > 0 && (
          <label className="select"><SpanHidden>Lane</SpanHidden>
            <select value={lane} onChange={(e) => setLane(e.target.value, "push")}>
              <option value="">All lanes</option>
              {laneNames.map((n) => <option key={n} value={n}>lane {n}</option>)}
            </select>
          </label>
        )}
      </div>

      {project && trendRuns.data && trendRuns.data.length > 0 && (
        <Sheet title={<>How <EntityLink kind="project" name={project} /> has been doing</>} actions={<RateText trend={trend} />}>
          <div className="sh-b row wrap">
            <TrendStrip trend={trend} label={`The last ${trend.ticks.length} runs of ${project}`} />
            <SpanFaintSmall>oldest to newest{trend.median ? `, a typical run takes ${durationShort(trend.median)}` : ""}</SpanFaintSmall>
          </div>
        </Sheet>
      )}

      <Suspense fallback={null}><QueuePanel project={project} /></Suspense>
      <ErrorBox error={runs.error} />
      {list === null && !runs.error && <DivLoading>Loading…</DivLoading>}
      {list && list.length === 0 && (
        <Sheet><EmptyState title={filtered ? terms().say("No {runs} match") : terms().say("No {runs} yet")}>
          {filtered ? "Try another filter." : <>Start one from <Link href="/repositories">Repositories</Link>, push to a watched branch, or try <SpanMono>launchway run</SpanMono> in a repository.</>}
        </EmptyState></Sheet>
      )}
      {list && list.length > 0 && by === "place" && <Suspense fallback={<DivLoading>Loading…</DivLoading>}><RunsExplorer runs={list} now={now} me={me?.user ?? ""} /></Suspense>}
      {list && list.length > 0 && by === "list" && (
        <Sheet title={terms().say("{Runs}")} actions={<SpanFaintSmall>Newest first. Each dot is a place the change has to pass.</SpanFaintSmall>}>
          {list.map((r) => <RunRow key={r.id} r={r} line={byRun.get(r.id)} now={now} />)}
        </Sheet>
      )}
      {archived && show === "all" && arch.data && arch.data.length > 0 && (
        <Sheet title="Archived" actions={<SpanFaintSmall>Pruned and kept as bundles. Read-only.</SpanFaintSmall>}>
          {arch.data.map((r) => (
            <a key={r.run_id} href={`/archive/${encodeURIComponent(r.run_id)}`} onClick={onLink} className="brow">
              <div className="ct">
                <b>{r.project} · {terms().say("run")} #{r.number}</b>
                <span>{r.branch || r.tag || "no branch"}{r.sha ? ` · ${shortSha(r.sha)}` : ""}{r.pipeline_file ? ` · ${r.pipeline_file}` : ""}</span>
                <span>{r.actor || "unknown"} · {ago(r.created_at, now)}</span>
              </div>
              <div className="now"><Status state={TONE_OF[r.status] ?? "skip"} /><span>{r.status}</span><span className="vchip">Archived</span></div>
            </a>
          ))}
        </Sheet>
      )}
      {archived && <ErrorBox error={arch.error} />}
    </DivPage>
  );
}

const TONE_OF: Record<string, State> = { succeeded: "ok", failed: "bad", canceled: "cancel" };

function durationShort(ms: number): string {
  const s = Math.round(ms / 1000);
  return s < 60 ? `${s}s` : s < 3600 ? `${Math.floor(s / 60)}m ${s % 60}s` : `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
}

export function RunRow({ r, line, now }: { r: RunSummary; line?: LaunchLineView; now: number }) {
  const tone = line?.tone ?? toneOf(r);
  const stations = line ? toStations(line.stations) : stepsAsStations(r);
  const waits = !isDone(r.status) && (r.waiting?.length ?? 0) > 0;
  const where = refLabel(r);
  const took = elapsed(r.started_at || r.created_at, r.finished_at, now);
  const queued = r.steps.find((s) => s.status === "queued");
  const sentence = line?.now && r.status !== "succeeded" ? line.now
    : tone === "hold" && queued ? terms().say(`Queued: nothing is running; ${queued.id} waits for a {runner}.`) : runSentence(r, took);
  return (
    <a href={waits ? `/runs/${r.id}?step=${encodeURIComponent(r.waiting[0])}` : `/runs/${r.id}`} onClick={onLink} className={`brow ${tone === "bad" ? "bad" : tone === "wait" || tone === "hold" ? "wait" : ""}`}>
      <div className="ct">
        <b>{r.message || r.pipeline}</b>
        <span>{r.project} · run #{r.number}{where ? ` · ${where}` : ""}{r.sha ? ` · ${shortSha(r.sha)}` : ""}</span>
        <span>{starterLabel(r)} · {ago(r.created_at, now)}{r.status === "running" && r.estimate?.known && (r.estimate.remaining_ms ?? 0) > 0 ? ` · about ${approx(Math.max(0, r.estimate.remaining_ms! - (now - r.estimate.as_of)))} left` : ""}{r.draft ? " · draft" : ""}{r.rerun_of_number ? ` · re-run of #${r.rerun_of_number}` : ""}</span>
      </div>
      <LaunchLine stations={stations} compact />
      <div className="now"><Status state={TONE[tone] ?? "skip"} /><span>{sentence}</span>
        {r.tests && <SpanFaintSmall>{r.tests.failed > 0 ? `${r.tests.failed} of ${r.tests.total} tests failed` : `${r.tests.total} tests`}</SpanFaintSmall>}
        {r.findings && r.findings.total > 0 && <SpanFaintSmall>{r.findings.critical + r.findings.high > 0 ? `${r.findings.critical + r.findings.high} serious findings` : `${r.findings.total} findings`}</SpanFaintSmall>}
      </div>
    </a>
  );
}

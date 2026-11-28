import { useEffect, useMemo, useState, type ReactNode } from "react";
import { api, type FindingView, type RunSummary, type TestOverview, type CoverageTrend } from "../../api";
import { canOperate, useMe } from "../../auth";
import { StartDialog } from "../../components/StartRun";
import { ErrorBox, Link } from "../../components/ui";
import { ago } from "../../format";
import { insightsApi, type Insights } from "../../insightsApi";
import { EmptyState, Sheet } from "../../kit/layout";
import { Chip, Status, stateOf } from "../../kit/Status";
import { pipelineList, type PipelineInfo } from "../../pipelineFiles";
import { pullsApi } from "../../pullsApi";
import { releasesApi, type Release } from "../../releasesApi";
import { terms } from "../../terms";
import { oneOf, useUrlState } from "../../urlState";
import { RepoFrame, useRepo } from "./common";
import { useLinked, useProject, useProjectRuns } from "./linked";
import { groupOf, pullCycleHours, span, type SecurityGroup } from "./stats";
import { CutReleaseButton } from "../../components/CutRelease";
import "./overview.css";

/** Nothing runs for this repository yet: said once, with the way to make something run. */
function NoPipeline({ what }: { what: string }) {
  return (
    <Sheet><EmptyState title="Nothing runs for this repository yet" action={<Link href="/projects/new" className="btn btn-primary">Add a pipeline</Link>}>
      {terms().say(`Add it as a {project} to read a pipeline from it, and ${what} appear here.`)}
    </EmptyState></Sheet>
  );
}

function Frame({ path, tab, title, sentence, actions, children, error }: { path: string; tab: "pipelines" | "flights" | "releases" | "tests" | "insights" | "security"; title: string; sentence?: ReactNode; actions?: ReactNode; children: (project: string) => ReactNode; error?: unknown }) {
  const linked = useLinked(path);
  return (
    <RepoFrame path={path} tab={tab} title={title} sentence={sentence} actions={actions} error={error}>
      {!linked.loaded ? <div className="loading" role="status">Loading…</div> : !linked.project ? <NoPipeline what={tab === "releases" ? "its releases" : tab === "tests" ? "its test reports" : tab === "insights" ? "its numbers" : "its Flights"} /> : children(linked.project)}
    </RepoFrame>
  );
}

// ---- Pipelines ----

/** The pipelines of a repository: its own files (each with what starts it and how its last Flight went) and the pipeline
 * a library template gives it, each with a way to run it. */
export function PipelinesPage({ path }: { path: string }) {
  return <Frame path={path} tab="pipelines" title="Pipelines" sentence="The pipelines this repository has: where each is kept, what starts it and how it did last.">{(project) => <PipelinesList project={project} path={path} />}</Frame>;
}

function PipelinesList({ project, path }: { project: string; path: string }) {
  const me = useMe();
  const proj = useProject(project);
  const runs = useProjectRuns(project, 15000).data;
  const [files, setFiles] = useState<PipelineInfo[] | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [starting, setStarting] = useState(false);
  useEffect(() => { let live = true; pipelineList(project).then((l) => live && setFiles(l)).catch((e) => live && setError(e)); return () => { live = false; }; }, [project]);
  const lastOf = (key: string) => runs?.find((r) => ((r as RunSummary & { pipeline_file?: string }).pipeline_file ?? "") === key);
  return (
    <>
      <ErrorBox error={error} />
      <Sheet title="Pipeline files">
        {!files ? <p className="sh-b faint">Loading…</p> : files.length === 0 ? <EmptyState title="No pipeline file">The repository has no pipeline file, so the pipeline configured on the server is used, if there is one.</EmptyState> : (
          <table className="table">
            <thead><tr><th>Pipeline</th><th>Kept in</th><th>Starts on</th><th>{terms().say("Last {run}")}</th><th><span className="visually-hidden">Actions</span></th></tr></thead>
            <tbody>{files.map((f) => {
              const r = lastOf(f.key);
              return (
                <tr key={f.key || "default"}>
                  <td><Link href={`/projects/${encodeURIComponent(project)}/pipeline${f.key ? `?file=${encodeURIComponent(f.key)}` : ""}`}>{f.name || (f.key || "default")}</Link>{f.problem && <> <Chip tone="bad">cannot be used</Chip></>}{f.problem && <div className="faint small">{f.problem}</div>}</td>
                  <td className="mono small">{f.path}</td>
                  <td>{f.triggers.length ? f.triggers.join(", ") : <span className="faint">by hand only</span>}</td>
                  <td>{r ? <><Status state={stateOf(r.status)} /> <Link href={`/runs/${r.id}`}>#{r.number}</Link> <span className="faint small">{ago(r.created_at)}</span></> : <span className="faint">none yet</span>}</td>
                  <td className="td-actions">{canOperate(me, project) && !f.problem && <button type="button" className="btn btn-sm" onClick={() => setStarting(true)}>Run</button>}</td>
                </tr>
              );
            })}</tbody>
          </table>
        )}
      </Sheet>
      {proj?.pipeline && (
        <Sheet title="Assigned from a library">
          <p className="sh-b">The template <code>{proj.pipeline.template}</code> of the library <code>{proj.pipeline.library}@{proj.pipeline.version}</code> is used when a commit has no pipeline file.</p>
        </Sheet>
      )}
      <p className="faint small"><Link href={`/projects/${encodeURIComponent(project)}/pipeline/edit`}>Edit the pipeline</Link> · <Link href={`/repositories/${path}/code?path=.launchway`}>See the files</Link></p>
      {starting && proj && <StartDialog project={proj} onClose={() => setStarting(false)} />}
    </>
  );
}

// ---- Flights ----

const FILTERS = ["all", "failed", "running", "mine"] as const;

/** The Flights of a repository, with filters for the branch, the pipeline, mine, failed and running. */
export function FlightsPage({ path }: { path: string }) {
  return <Frame path={path} tab="flights" title={terms().say("{Runs}")} sentence={terms().say("Every {run} of this repository's pipelines, newest first.")}>{(project) => <FlightsList project={project} path={path} />}</Frame>;
}

function FlightsList({ project }: { project: string; path: string }) {
  const me = useMe();
  const runs = useProjectRuns(project, 10000);
  const [f, setF] = useUrlState<(typeof FILTERS)[number]>("filter", "all", oneOf(...FILTERS));
  const [branch, setBranch] = useUrlState("branch", "");
  const [pipeline, setPipeline] = useUrlState("pipeline", "");
  const all = useMemo(() => runs.data ?? [], [runs.data]);
  const branches = useMemo(() => [...new Set(all.map((r) => r.branch).filter(Boolean))].sort(), [all]);
  const pipelines = useMemo(() => [...new Set(all.map((r) => r.pipeline).filter(Boolean))].sort(), [all]);
  const list = all.filter((r) => (!branch || r.branch === branch) && (!pipeline || r.pipeline === pipeline)
    && (f === "all" || (f === "failed" && r.status === "failed") || (f === "running" && (r.status === "running" || r.status === "queued")) || (f === "mine" && r.actor === me?.user)));
  return (
    <>
      <ErrorBox error={runs.error} />
      <div className="rl-toolbar">
        <div className="seg" role="group" aria-label="Which Flights">
          {FILTERS.map((x) => <button key={x} type="button" className={"btn btn-sm" + (f === x ? " btn-on" : "")} aria-pressed={f === x} onClick={() => setF(x)}>{x === "all" ? "All" : x === "mine" ? "Mine" : x === "failed" ? "Failed" : "Running"}</button>)}
        </div>
        <div className="rl-filters">
          <select aria-label="Branch" value={branch} onChange={(e) => setBranch(e.target.value)}><option value="">Branch: all</option>{branches.map((b) => <option key={b} value={b}>{b}</option>)}</select>
          <select aria-label="Pipeline" value={pipeline} onChange={(e) => setPipeline(e.target.value)}><option value="">Pipeline: all</option>{pipelines.map((b) => <option key={b} value={b}>{b}</option>)}</select>
        </div>
      </div>
      <Sheet>
        {!runs.data ? <p className="sh-b faint">Loading…</p> : list.length === 0 ? <EmptyState title="No Flight matches">Change the filters to see more.</EmptyState> : (
          <ul className="rowlist">{list.map((r) => (
            <li key={r.id}>
              <Status state={stateOf(r.status)} />
              <div className="main"><div className="nm"><Link href={`/runs/${r.id}`}>#{r.number} {r.pipeline}</Link></div><div className="sb"><span className="mono">{r.branch || r.tag || r.ref}</span> · {r.message || r.event} · {r.actor || "someone"}</div></div>
              <div className="cell faint small">{ago(r.created_at)}</div>
            </li>
          ))}</ul>
        )}
      </Sheet>
    </>
  );
}

// ---- Releases ----

/** The releases of a repository, with where each has been launched and its assets. */
export function ReleasesPage({ path }: { path: string }) {
  return <Frame path={path} tab="releases" title="Releases" sentence="The versions cut from this repository, where each has been launched, and what it carries." actions={undefined}>{(project) => <ReleasesList project={project} />}</Frame>;
}

function ReleasesList({ project }: { project: string }) {
  const [list, setList] = useState<Release[] | null>(null);
  const [error, setError] = useState<unknown>(null);
  useEffect(() => { let live = true; releasesApi.list({ project }).then((r) => live && setList(r)).catch((e) => live && setError(e)); return () => { live = false; }; }, [project]);
  return (
    <>
      <ErrorBox error={error} />
      <div className="rl-toolbar"><span className="rl-filters"><CutReleaseButton project={project} kind="pri" /></span></div>
      <Sheet>
        {!list ? <p className="sh-b faint">Loading…</p> : list.length === 0 ? <EmptyState title="No release yet">Cut the first one from a commit of the default branch.</EmptyState> : (
          <table className="table">
            <thead><tr><th>Version</th><th>State</th><th>Assets</th><th>Published</th></tr></thead>
            <tbody>{list.map((r) => <ReleaseRow key={r.id} r={r} />)}</tbody>
          </table>
        )}
      </Sheet>
    </>
  );
}

function ReleaseRow({ r }: { r: Release }) {
  const [where, setWhere] = useState<string[] | null>(null);
  useEffect(() => {
    let live = true;
    releasesApi.get(r.project, r.version, true).then((v) => live && setWhere([...new Set(v.promotions.filter((p) => p.state !== "failed").map((p) => p.airfield))])).catch(() => live && setWhere([]));
    return () => { live = false; };
  }, [r.project, r.version]);
  return (
    <tr>
      <td><Link href={releasesApi.pageUrl(r.project, r.version)}>{r.version}</Link>{r.latest && <> <Chip tone="ok">latest</Chip></>}</td>
      <td><Chip tone={r.state === "published" ? "ok" : r.state === "yanked" ? "bad" : undefined}>{r.state}</Chip>{where && where.length > 0 && <span className="faint small"> launched to {where.join(", ")}</span>}</td>
      <td>{(r.assets ?? []).length}</td>
      <td className="faint small">{r.published_at ? ago(r.published_at) : "not yet"}</td>
    </tr>
  );
}

// ---- Tests ----

/** The tests of a repository's Flights: how many pass, how the coverage moves, the flaky tests and the slowest ones. */
export function TestsPage({ path }: { path: string }) {
  return <Frame path={path} tab="tests" title="Tests" sentence="What the test reports of the default branch say.">{(project) => <TestsPanel project={project} />}</Frame>;
}

function TestsPanel({ project }: { project: string }) {
  const [t, setT] = useState<TestOverview | null>(null);
  const [c, setC] = useState<CoverageTrend | null>(null);
  const [error, setError] = useState<unknown>(null);
  useEffect(() => {
    let live = true;
    api.projectTests(project, undefined, 30).then((x) => live && setT(x)).catch((e) => live && setError(e));
    api.projectCoverage(project, undefined, 30).then((x) => live && setC(x)).catch(() => undefined);
    return () => { live = false; };
  }, [project]);
  const withTests = (t?.runs ?? []).filter((r) => r.tests && r.tests.total > 0);
  const last = withTests[0]?.tests;
  const rate = last ? Math.round(((last.total - last.failed - last.errored) / last.total) * 100) : null;
  const cov = (c?.runs ?? []).map((r) => (r.totals.lines.total ? (r.totals.lines.covered / r.totals.lines.total) * 100 : 0)).reverse();
  return (
    <>
      <ErrorBox error={error} />
      {!t && !error && <div className="loading" role="status">Loading…</div>}
      {t && withTests.length === 0 && <Sheet><EmptyState title="No test report yet">A step that reports its test results (JUnit, TRX and others) makes them appear here. <Link href={`/projects/${encodeURIComponent(project)}/tests`}>How to report tests</Link></EmptyState></Sheet>}
      {t && withTests.length > 0 && (
        <>
          <div className="ov-grid">
            <section className="card ov-card"><div className="ov-h"><h2>Pass rate</h2></div><div className="ov-big">{rate}%</div><div className="faint small">{last!.passed} of {last!.total} in the last report</div></section>
            <section className="card ov-card"><div className="ov-h"><h2>Line coverage</h2></div><div className="ov-big">{cov.length ? `${cov[cov.length - 1].toFixed(0)}%` : "—"}</div><div className="faint small">{cov.length > 1 ? `${cov.length} reports: ${cov.map((x) => Math.round(x)).slice(-8).join(" → ")}` : "no coverage report"}</div></section>
            <section className="card ov-card"><div className="ov-h"><h2>Flaky tests</h2></div><div className="ov-big">{t.flaky.length}</div><div className="faint small">that passed on a retry</div></section>
            <section className="card ov-card"><div className="ov-h"><h2>Slowest suite</h2></div><div className="ov-big">{t.slowest[0] ? span((t.slowest[0].avg_ms ?? 0) / 1000) : "—"}</div><div className="faint small">{t.slowest[0]?.name ?? ""}</div></section>
          </div>
          <Sheet title="Flaky tests">
            {t.flaky.length === 0 ? <p className="sh-b faint">None.</p> : <ul className="rowlist">{t.flaky.slice(0, 8).map((x) => <li key={x.key}><div className="main"><div className="nm">{x.name}</div><div className="sb">{x.suite}</div></div><div className="cell faint small">{x.failures ?? 0} failures in {x.runs}</div></li>)}</ul>}
          </Sheet>
          <Sheet title="Slowest tests">
            <ul className="rowlist">{t.slowest.slice(0, 8).map((x) => <li key={x.key}><div className="main"><div className="nm">{x.name}</div><div className="sb">{x.suite}</div></div><div className="cell faint small">{span((x.avg_ms ?? 0) / 1000)}</div></li>)}</ul>
          </Sheet>
          <p className="faint small"><Link href={`/projects/${encodeURIComponent(project)}/tests`}>All the detail: history of one test, branches</Link></p>
        </>
      )}
    </>
  );
}

// ---- Insights ----

/** How the repository delivers: the four delivery measures when Flights launch to environments, how often Flights pass
 * and how long a pull request takes to merge. */
export function InsightsPage({ path }: { path: string }) {
  return <Frame path={path} tab="insights" title="Insights" sentence="How this repository delivers, over the last 30 days.">{(project) => <InsightsPanel project={project} path={path} />}</Frame>;
}

function InsightsPanel({ project, path }: { project: string; path: string }) {
  const [ins, setIns] = useState<Insights | null>(null);
  const [cycle, setCycle] = useState<number | null>(null);
  const [error, setError] = useState<unknown>(null);
  const { repo } = useRepo(path);
  useEffect(() => {
    let live = true;
    insightsApi.get({ flight: project, days: 30, branch: repo?.default_branch }).then((a) => live && setIns(a.insights)).catch((e) => live && setError(e));
    pullsApi.list(path, { state: "merged" }).then((r) => live && setCycle(pullCycleHours(r.items))).catch(() => live && setCycle(0));
    return () => { live = false; };
  }, [project, path, repo?.default_branch]);
  const d = ins?.delivery;
  const hours = (s: number) => (s ? (s >= 86400 ? `${(s / 86400).toFixed(1)} days` : span(s)) : "—");
  return (
    <>
      <ErrorBox error={error} />
      {!ins && !error && <div className="loading" role="status">Loading…</div>}
      {ins && (
        <div className="ov-grid">
          <section className="card ov-card"><div className="ov-h"><h2>Deployment frequency</h2></div><div className="ov-big">{d ? d.frequency_per_week.toFixed(1) : "—"}</div><div className="faint small">launches a week</div></section>
          <section className="card ov-card"><div className="ov-h"><h2>Lead time</h2></div><div className="ov-big">{d ? hours(d.lead_time_median_s) : "—"}</div><div className="faint small">commit to launch, median</div></section>
          <section className="card ov-card"><div className="ov-h"><h2>Change failure rate</h2></div><div className="ov-big">{d && d.launches ? `${Math.round(d.change_failure_rate * 100)}%` : "—"}</div><div className="faint small">of launches</div></section>
          <section className="card ov-card"><div className="ov-h"><h2>Time to restore</h2></div><div className="ov-big">{d ? hours(d.time_to_restore_median_s) : "—"}</div><div className="faint small">median</div></section>
          <section className="card ov-card"><div className="ov-h"><h2>{terms().say("{Run}")} success</h2></div><div className="ov-big">{ins.runs ? `${Math.round(ins.success_rate * 100)}%` : "—"}</div><div className="faint small">{ins.runs} Flights, median {span(ins.duration_p50_s)}</div></section>
          <section className="card ov-card"><div className="ov-h"><h2>Pull request cycle</h2></div><div className="ov-big">{cycle ? (cycle >= 48 ? `${(cycle / 24).toFixed(1)} days` : `${cycle.toFixed(1)} h`) : "—"}</div><div className="faint small">open to merged, median</div></section>
        </div>
      )}
      {ins && !d && <p className="faint small">The delivery measures appear once a Flight of this repository launches to an environment.</p>}
      <p className="faint small"><Link href={`/projects/${encodeURIComponent(project)}/insights`}>All the charts</Link> · <Link href={`/repositories/${path}/graph`}>Graph of what depends on it</Link> · <Link href={`/repositories/${path}/dependencies`}>Dependencies</Link></p>
    </>
  );
}

// ---- Security ----

const GROUPS: [SecurityGroup, string][] = [["code", "Code"], ["secrets", "Secrets"], ["dependencies", "Dependencies"], ["image", "Image"], ["iac", "Infrastructure as code"], ["other", "Other tools"]];

/** The tiles above the findings: how many are open in each kind of check, from the open findings of the default branch. */
export function SecurityTiles({ project }: { project: string }) {
  const [open, setOpen] = useState<FindingView[] | null>(null);
  useEffect(() => { let live = true; api.projectSecurity(project, undefined, 5).then((s) => live && setOpen(s.open)).catch(() => live && setOpen([])); return () => { live = false; }; }, [project]);
  const counts = useMemo(() => {
    const m: Record<SecurityGroup, number> = { code: 0, secrets: 0, dependencies: 0, image: 0, iac: 0, other: 0 };
    for (const f of open ?? []) m[groupOf(f)]++;
    return m;
  }, [open]);
  return (
    <div className="ov-grid" aria-label="Open findings by kind of check">
      {GROUPS.filter(([g]) => g !== "other" || counts.other > 0).map(([g, label]) => (
        <section key={g} className="card ov-card" data-tile={g}><div className="ov-h"><h2>{label}</h2></div><div className="ov-big">{open ? counts[g] : "…"}</div><div className="faint small">open</div></section>
      ))}
    </div>
  );
}

export function SupplyChain({ project }: { project: string }) {
  const [info, setInfo] = useState<{ sbom: number; components: number } | null>(null);
  useEffect(() => {
    let live = true;
    api.runs({ project, limit: 20 }).then(async (runs) => {
      for (const r of runs) {
        if (!r.artifacts) continue;
        const a = await api.runArtifacts(r.id);
        const sboms = a.artifacts.filter((x) => x.kind === "sbom");
        if (sboms.length) { if (live) setInfo({ sbom: sboms.length, components: 0 }); return; }
      }
      if (live) setInfo({ sbom: 0, components: 0 });
    }).catch(() => live && setInfo({ sbom: 0, components: 0 }));
    return () => { live = false; };
  }, [project]);
  return (
    <Sheet title="Supply chain">
      <dl className="kvlist">
        <dt>SBOM</dt><dd>{!info ? "Looking…" : info.sbom ? `${info.sbom} kept from a recent Flight` : "none kept yet"}</dd>
        <dt>Commit signatures</dt><dd>shown on every commit of <Link href="commits">the Commits tab</Link></dd>
      </dl>
    </Sheet>
  );
}


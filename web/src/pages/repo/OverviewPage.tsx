import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { api } from "../../api";
import { browseApi, codeHref, commitHref, type CommitEntry, type Item } from "../../browseApi";
import { CutReleaseForRepository } from "../../components/CutRelease";
import { Link, Mono } from "../../components/ui";
import { ago } from "../../format";
import { useInstallation } from "../../guided/facts";
import { Status, stateOf } from "../../kit/Status";
import { EmptyState } from "../../kit/layout";
import { pullsApi, type Pull } from "../../pullsApi";
import { releasesApi, type Release } from "../../releasesApi";
import { repoOverviewApi, type ActivityItem, type ContributorsAnswer, type Language } from "../../repoOverviewApi";
import { terms } from "../../terms";
import { findReadme, Readme } from "./Readme";
import { RepoFrame, useRepo, when } from "./common";
import { useLinked, useProjectRuns } from "./linked";
import { flightStats, span } from "./stats";
import "../../dash/dash.css";

/** One widget of the repository's front page, drawn like those of Home: a titled card with a View all link. */
const Base = createContext("");

function W({ id, title, size = "s", count, href, tall, children }: { id: string; title: string; size?: "s" | "m" | "l"; count?: number | string; href?: string; tall?: boolean; children: ReactNode }) {
  const base = useContext(Base);
  return (
    <section className={`w ${size}${tall ? " tall" : ""}`} data-widget={id} aria-labelledby={"w-" + id}>
      <div className="wh">
        <h2 id={"w-" + id}>{title}{count !== undefined && <span className="wn">{count}</span>}</h2>
        {href && <Link href={href.startsWith("/") ? href : `${base}/${href}`} className="wmore">View all</Link>}
      </div>
      <div className="wb">{children}</div>
    </section>
  );
}
const Empty = ({ children }: { children: ReactNode }) => <p className="wempty">{children}</p>;

/** The front page of a repository, as widgets: what it is, how it is doing, and what needs a person. The grid is the
 * same one Home uses; the widgets are fixed for now (Home's are arranged by each person and come from a server catalog,
 * which a repository's page does not have yet). */
export function OverviewPage({ path }: { path: string }) {
  const { repo, error } = useRepo(path);
  const linked = useLinked(path);
  const branch = repo?.default_branch ?? "main";
  const [root, setRoot] = useState<Item | null>(null);
  const [empty, setEmpty] = useState(false);
  useEffect(() => {
    let live = true;
    browseApi.read(path, undefined, "").then((i) => { if (live) setRoot(i); }).catch(() => { if (live) setEmpty(true); });
    return () => { live = false; };
  }, [path]);
  const readme = Array.isArray(root?.entries) ? findReadme(root.entries) : undefined;
  return (
    <RepoFrame path={path} tab="overview" title="Overview" error={error} actions={<CutReleaseForRepository cloneUrl={repo?.clone.https} />}>
      <Base.Provider value={`/repositories/${path}`}>
      <div className="hgrid">
        <W id="readme" title="README" size="l">
          {readme && root ? <Readme repo={path} commit={root.commit} entry={readme} dir="" refName={branch} />
            : root ? <EmptyState title="No README">Add a file called README.md at the top of the repository and it is shown here. <a href={codeHref(path)}>Browse the files</a>.</EmptyState>
            : empty ? <EmptyState title="This repository is empty">Push a first commit to it, then a README.md is shown here.</EmptyState>
            : <p className="wempty">Loading…</p>}
        </W>
        <About path={path} branch={branch} />
        <LatestFlight project={linked.project} branch={branch} loaded={linked.loaded} />
        <Security project={linked.project} />
        <Tests project={linked.project} />
        <OpenPulls path={path} />
        <Launches project={linked.project} />
        <Releases project={linked.project} />
        <Activity path={path} />
        <Dependencies path={path} />
        <Contributors path={path} />
      </div>
      </Base.Provider>
    </RepoFrame>
  );
}

function About({ path, branch }: { path: string; branch: string }) {
  const [langs, setLangs] = useState<Language[] | null>(null);
  const [last, setLast] = useState<CommitEntry | null>(null);
  const [counts, setCounts] = useState<{ branches: number; tags: number } | null>(null);
  useEffect(() => {
    let live = true;
    repoOverviewApi.languages(path).then((l) => live && setLangs(l)).catch(() => live && setLangs([]));
    browseApi.commits(path, undefined, undefined, 1).then((r) => live && setLast(r.items[0] ?? null)).catch(() => undefined);
    Promise.all([browseApi.branches(path, "", 1), browseApi.tags(path, "", 1)]).then(([b, t]) => live && setCounts({ branches: b.total, tags: t.total })).catch(() => undefined);
    return () => { live = false; };
  }, [path]);
  return (
    <W id="about" title="About">
      <dl className="kvlist">
        <dt>Default branch</dt><dd><Mono>{branch}</Mono></dd>
        {last && <><dt>Last commit</dt><dd><a href={commitHref(path, last.sha)}>{last.subject}</a>, {last.author}, {when(last.committed_at)}</dd></>}
        {counts && <><dt>Refs</dt><dd><a href={`/repositories/${path}/branches`}>{counts.branches} {counts.branches === 1 ? "branch" : "branches"}</a>, <a href={`/repositories/${path}/branches?kind=tags`}>{counts.tags} {counts.tags === 1 ? "tag" : "tags"}</a></dd></>}
        {langs && langs.length > 0 && <><dt>Languages</dt><dd>{langs.slice(0, 4).map((l) => `${l.name} ${l.share.toFixed(0)}%`).join(", ")}</dd></>}
      </dl>
    </W>
  );
}

function NoPipeline({ children }: { children?: ReactNode }) {
  return <Empty>{children ?? terms().say("Nothing runs for this repository yet. Add it as a {project} to read a pipeline from it.")} <Link href="/projects/new">Add a pipeline</Link></Empty>;
}

function LatestFlight({ project, branch, loaded }: { project: string; branch: string; loaded: boolean }) {
  const runs = useProjectRuns(project, 15000);
  const s = runs.data ? flightStats(runs.data, branch) : null;
  const r = s?.latest;
  return (
    <W id="flight" title={terms().say("Latest {run}")} size="m" href={project ? "flights" : undefined}>
      {!project ? (loaded ? <NoPipeline /> : <Empty>Loading…</Empty>) : !s ? <Empty>Loading…</Empty> : !r ? <Empty>{terms().say("No {run} has run on")} {branch} yet.</Empty> : (
        <>
          <div className="wrow"><Status state={stateOf(r.status)} /><div className="wtx"><Link href={`/runs/${r.id}`}>#{r.number} {r.pipeline}</Link><div className="wmuted">{r.status}, {r.actor || "someone"}, {ago(r.created_at)}</div></div></div>
          <div className="wmetrics">
            <div><div className="big">{s.rate === null ? "—" : `${Math.round(s.rate * 100)}%`}</div><div className="wmuted">success rate ({s.finished})</div></div>
            <div><div className="big">{s.medianSeconds ? span(s.medianSeconds) : "—"}</div><div className="wmuted">median time</div></div>
          </div>
        </>
      )}
    </W>
  );
}

function Security({ project }: { project: string }) {
  const runs = useProjectRuns(project, 30000);
  const withF = runs.data?.find((r) => r.findings);
  const c = withF?.findings;
  return (
    <W id="security" title="Security" href={project ? "security" : undefined}>
      {!project ? <Empty>Security scans run in a pipeline.</Empty> : !c ? <Empty>No scan has reported findings yet.</Empty> : (
        <ul className="wlist">
          <li><b>{c.critical}</b> critical</li><li><b>{c.high}</b> high</li><li><b>{c.medium}</b> medium</li><li><b>{c.low}</b> low</li>
        </ul>
      )}
    </W>
  );
}

function Tests({ project }: { project: string }) {
  const [o, setO] = useState<{ pass: string; runs: number; cov: string } | null>(null);
  useEffect(() => {
    if (!project) return;
    let live = true;
    Promise.all([api.projectTests(project, undefined, 20), api.projectCoverage(project, undefined, 20).catch(() => null)]).then(([t, c]) => {
      if (!live) return;
      const tot = t.runs.filter((r) => r.tests && r.tests.total > 0);
      const last = tot[0]?.tests;
      const cov = c?.runs[0]?.totals.lines;
      setO({ pass: last ? `${Math.round(((last.total - last.failed - last.errored) / last.total) * 100)}%` : "—", runs: tot.length, cov: cov && cov.total ? `${Math.round((cov.covered / cov.total) * 100)}%` : "—" });
    }).catch(() => live && setO({ pass: "—", runs: 0, cov: "—" }));
    return () => { live = false; };
  }, [project]);
  return (
    <W id="tests" title="Tests and coverage" href={project ? "tests" : undefined}>
      {!project ? <Empty>Test reports come from a pipeline.</Empty> : !o ? <Empty>Loading…</Empty> : o.runs === 0 ? <Empty>No test report yet.</Empty> : (
        <div className="wmetrics"><div><div className="big">{o.pass}</div><div className="wmuted">tests pass</div></div><div><div className="big">{o.cov}</div><div className="wmuted">line coverage</div></div></div>
      )}
    </W>
  );
}

function OpenPulls({ path }: { path: string }) {
  const [list, setList] = useState<Pull[] | null>(null);
  useEffect(() => { let live = true; pullsApi.list(path, { state: "open" }).then((r) => live && setList(r.items)).catch(() => live && setList([])); return () => { live = false; }; }, [path]);
  return (
    <W id="pulls" title="Open pull requests" size="m" count={list?.length} href="pulls">
      {!list ? <Empty>Loading…</Empty> : list.length === 0 ? <Empty>No pull request is open.</Empty> : (
        <ul className="wlist">{list.slice(0, 5).map((p) => <li key={p.id} className="wrow"><div className="wtx"><Link href={`/repositories/${path}/pulls/${p.number}`}>{p.title}</Link><div className="wmuted">#{p.number} by {p.author}, {ago(Date.parse(p.updated_at))}</div></div></li>)}</ul>
      )}
    </W>
  );
}

function Launches({ project }: { project: string }) {
  const inst = useInstallation();
  const envs = project ? inst.environments.filter((e) => e.projects.includes(project)) : [];
  return (
    <W id="launches" title={terms().say("{Deploys}")} href={project ? "/deployments/environments" : undefined}>
      {!project ? <Empty>Nothing is launched from here yet.</Empty> : envs.length === 0 ? <Empty>Not launched to any environment yet.</Empty> : (
        <ul className="wlist">{envs.map((e) => <li key={e.name}><Link href={`/deployments/environments/${encodeURIComponent(e.name)}`}>{e.name}</Link></li>)}</ul>
      )}
    </W>
  );
}

function Releases({ project }: { project: string }) {
  const [list, setList] = useState<Release[] | null>(null);
  useEffect(() => { if (!project) return; let live = true; releasesApi.list({ project, state: "published" }).then((r) => live && setList(r)).catch(() => live && setList([])); return () => { live = false; }; }, [project]);
  return (
    <W id="releases" title="Releases" href={project ? "releases" : undefined}>
      {!project ? <Empty>Releases are cut from a pipeline's repository.</Empty> : !list ? <Empty>Loading…</Empty> : list.length === 0 ? <Empty>No release published yet.</Empty> : (
        <ul className="wlist">{list.slice(0, 3).map((r) => <li key={r.id}><Link href={releasesApi.pageUrl(r.project, r.version)}>{r.version}</Link> <span className="wmuted">{r.published_at ? ago(r.published_at) : ""}</span></li>)}</ul>
      )}
    </W>
  );
}

const WORD: Record<string, string> = { push: "pushed", tag: "tagged", pull_opened: "opened", pull_merged: "merged", pull_closed: "closed", release: "released", run: "ran" };

function Activity({ path }: { path: string }) {
  const [list, setList] = useState<ActivityItem[] | null>(null);
  useEffect(() => { let live = true; repoOverviewApi.activity(path).then((r) => live && setList(r)).catch(() => live && setList([])); return () => { live = false; }; }, [path]);
  return (
    <W id="activity" title="Activity" size="m">
      {!list ? <Empty>Loading…</Empty> : list.length === 0 ? <Empty>Nothing has happened yet.</Empty> : (
        <ul className="wlist">{list.map((a) => <li key={a.id} className="wrow"><div className="wtx">{a.actor || "Someone"} {WORD[a.kind] ?? a.kind} {a.title || a.ref || ""}<div className="wmuted">{ago(a.at)}</div></div></li>)}</ul>
      )}
    </W>
  );
}

function Dependencies({ path }: { path: string }) {
  return (
    <W id="deps" title="Dependencies" href={`/repositories/${path}/dependencies`}>
      <Empty>What this code depends on, and which updates are due.</Empty>
      <Link href={`/repositories/${path}/dependencies`} className="btn btn-sm">Open dependencies</Link>
    </W>
  );
}

function Contributors({ path }: { path: string }) {
  const [c, setC] = useState<ContributorsAnswer | null>(null);
  useEffect(() => {
    let live = true, t: ReturnType<typeof setTimeout> | undefined;
    const go = () => repoOverviewApi.contributors(path).then((r) => { if (!live) return; setC(r); if (r.state === "computing") t = setTimeout(go, 3000); }).catch(() => live && setC({ state: "failed", period: "90d", commit: "" }));
    go();
    return () => { live = false; clearTimeout(t); };
  }, [path]);
  const list = c?.contributors ?? [];
  return (
    <W id="contributors" title="Contributors" count={c?.state === "done" ? list.length : undefined}>
      {!c || (c.state === "computing" && list.length === 0) ? <Empty>Counting the last 90 days…</Empty> : c.state === "failed" ? <Empty>The contributors could not be counted.</Empty> : list.length === 0 ? <Empty>No commits in the last 90 days.</Empty> : (
        <ul className="wlist">{list.slice(0, 5).map((p) => <li key={p.email || p.name}>{p.name} <span className="wmuted">{p.commits}</span></li>)}</ul>
      )}
    </W>
  );
}

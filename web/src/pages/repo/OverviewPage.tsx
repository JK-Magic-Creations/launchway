import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { api } from "../../api";
import { browseApi, codeHref, commitHref, type CommitEntry, type Item } from "../../browseApi";
import { CutReleaseForRepository } from "../../components/CutRelease";
import { Link, Mono } from "../../components/ui";
import { ago } from "../../format";
import { useInstallation } from "../../guided/facts";
import { Chip, Status, stateOf } from "../../kit/Status";
import { EmptyState } from "../../kit/layout";
import { pullsApi, type Pull } from "../../pullsApi";
import { releasesApi, type Release } from "../../releasesApi";
import { repoOverviewApi, type ActivityItem, type ContributorsAnswer, type Language } from "../../repoOverviewApi";
import { terms } from "../../terms";
import { findReadme, Readme } from "./Readme";
import { RepoFrame, useRepo, when } from "./common";
import { useLinked, useProjectRuns } from "./linked";
import { flightStats, span } from "./stats";
import "./overview.css";

/** One card of the repository's front page: a titled section, with a View all link where there is a tab to go to. */
const Base = createContext("");

function W({ id, title, size, count, href, children }: { id: string; title: string; size?: "m" | "l" | "readme"; count?: number | string; href?: string; children: ReactNode }) {
  const base = useContext(Base);
  return (
    <section className={`card ov-card${size ? " " + size : ""}`} data-widget={id} aria-labelledby={"w-" + id}>
      <div className="ov-h">
        <h2 id={"w-" + id}>{title}{count !== undefined && <span className="ov-n">{count}</span>}</h2>
        {href && <Link href={href.startsWith("/") ? href : `${base}/${href}`} className="ov-more">View all</Link>}
      </div>
      <div className="ov-b">{children}</div>
    </section>
  );
}
const Empty = ({ children }: { children: ReactNode }) => <p className="faint">{children}</p>;

/** The front page of a repository, as cards: what it is, how it is doing, and what needs a person. The README is wide on
 * the left beside About, the latest Flight, Security and Tests; then pull requests, Launches and Releases; then Activity,
 * Dependencies and Contributors. A repository with no pipeline says so once, at the top, and the cards that need a
 * pipeline become one note. */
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
  const bare = linked.loaded && !linked.project;
  const piped = linked.loaded && !!linked.project;
  return (
    <RepoFrame path={path} tab="overview" title="Overview" error={error} actions={<CutReleaseForRepository cloneUrl={repo?.clone.https} />}>
      <Base.Provider value={`/repositories/${path}`}>
      {bare && (
        <div className="ov-cta" data-widget="no-pipeline">
          <p><b>This repository has no pipeline yet.</b> A pipeline builds, tests and scans every push, and launches what passes.</p>
          <Link href="/projects/new" className="btn btn-primary">Add a pipeline</Link>
        </div>
      )}
      <div className="ov-grid">
        <W id="readme" title="README" size="readme">
          {readme && root ? <Readme repo={path} commit={root.commit} entry={readme} dir="" refName={branch} />
            : root ? <EmptyState title="No README">Add a file called README.md at the top of the repository and it is shown here. <a href={codeHref(path)}>Browse the files</a>.</EmptyState>
            : empty ? <EmptyState title="This repository is empty">Push a first commit to it, then a README.md is shown here.</EmptyState>
            : <p className="faint">Loading…</p>}
        </W>
        <About path={path} branch={branch} />
        {piped && <LatestFlight project={linked.project} branch={branch} />}
        {piped && <Security project={linked.project} />}
        {piped && <Tests project={linked.project} />}
        {bare && <PipelineNote />}
        <OpenPulls path={path} />
        {piped && <Launches project={linked.project} />}
        {piped && <Releases project={linked.project} />}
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
      <dl className="ov-facts">
        <div><dt>Default branch</dt><dd><Mono>{branch}</Mono></dd></div>
        {last && <div><dt>Last commit</dt><dd><a href={commitHref(path, last.sha)}>{last.subject}</a><span className="faint small"> {last.author}, {when(last.committed_at)}</span></dd></div>}
        {counts && <div><dt>Refs</dt><dd><a href={`/repositories/${path}/branches`}>{counts.branches} {counts.branches === 1 ? "branch" : "branches"}</a>, <a href={`/repositories/${path}/branches?kind=tags`}>{counts.tags} {counts.tags === 1 ? "tag" : "tags"}</a></dd></div>}
        {langs && langs.length > 0 && <div><dt>Languages</dt><dd className="ov-langs">{langs.slice(0, 4).map((l) => <span key={l.name}>{l.name} {l.share.toFixed(0)}%</span>)}</dd></div>}
      </dl>
    </W>
  );
}

/** What a repository with no pipeline would gain, as one note in place of five empty cards. */
function PipelineNote() {
  return (
    <W id="pipeline-note" title="Comes with a pipeline">
      <ul>
        <li>Latest Flight and its success rate</li><li>Security findings</li><li>Tests and coverage</li><li>Launches</li><li>Releases</li>
      </ul>
    </W>
  );
}

function LatestFlight({ project, branch }: { project: string; branch: string }) {
  const runs = useProjectRuns(project, 15000);
  const s = runs.data ? flightStats(runs.data, branch) : null;
  const r = s?.latest;
  return (
    <W id="flight" title={terms().say("Latest {run}")} href="flights">
      {!s ? <Empty>Loading…</Empty> : !r ? <Empty>{terms().say("No {run} has run on")} {branch} yet.</Empty> : (
        <>
          <div className="ov-row"><Status state={stateOf(r.status)} /><div className="ov-tx"><Link href={`/runs/${r.id}`}>#{r.number} {r.pipeline}</Link><div className="faint small">{r.status}, {r.actor || "someone"}, {ago(r.created_at)}</div></div></div>
          <div className="ov-metrics">
            <div><div className="ov-big">{s.rate === null ? "—" : `${Math.round(s.rate * 100)}%`}</div><div className="faint small">success rate ({s.finished})</div></div>
            <div><div className="ov-big">{s.medianSeconds ? span(s.medianSeconds) : "—"}</div><div className="faint small">median time</div></div>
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
    <W id="security" title="Security" href="security">
      {!runs.data ? <Empty>Loading…</Empty> : !c ? <Empty>No scan has reported findings yet.</Empty> : (
        <div className="ov-sev">
          <Chip tone={c.critical ? "bad" : "ok"}>Critical {c.critical}</Chip><Chip tone={c.high ? "bad" : "ok"}>High {c.high}</Chip>
          <Chip tone={c.medium ? "warn" : "ok"}>Medium {c.medium}</Chip><Chip>Low {c.low}</Chip>
        </div>
      )}
    </W>
  );
}

function Tests({ project }: { project: string }) {
  const [o, setO] = useState<{ pass: string; runs: number; cov: string } | null>(null);
  useEffect(() => {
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
    <W id="tests" title="Tests and coverage" href="tests">
      {!o ? <Empty>Loading…</Empty> : o.runs === 0 ? <Empty>No test report yet.</Empty> : (
        <div className="ov-metrics"><div><div className="ov-big">{o.pass}</div><div className="faint small">tests pass</div></div><div><div className="ov-big">{o.cov}</div><div className="faint small">line coverage</div></div></div>
      )}
    </W>
  );
}

function OpenPulls({ path }: { path: string }) {
  const [list, setList] = useState<Pull[] | null>(null);
  useEffect(() => { let live = true; pullsApi.list(path, { state: "open" }).then((r) => live && setList(r.items)).catch(() => live && setList([])); return () => { live = false; }; }, [path]);
  return (
    <W id="pulls" title="Open pull requests" count={list?.length} href="pulls">
      {!list ? <Empty>Loading…</Empty> : list.length === 0 ? <Empty>No pull request is open.</Empty> : (
        <ul className="ov-list">{list.slice(0, 5).map((p) => <li key={p.id} className="ov-row"><div className="ov-tx"><Link href={`/repositories/${path}/pulls/${p.number}`}>{p.title}</Link><div className="faint small">#{p.number} by {p.author}, {ago(Date.parse(p.updated_at))}</div></div></li>)}</ul>
      )}
    </W>
  );
}

function Launches({ project }: { project: string }) {
  const inst = useInstallation();
  const envs = inst.environments.filter((e) => e.projects.includes(project));
  return (
    <W id="launches" title={terms().say("{Deploys}")} href="/deployments/environments">
      {envs.length === 0 ? <Empty>Not launched to any environment yet.</Empty> : (
        <ul className="ov-list">{envs.map((e) => <li key={e.name}><Link href={`/deployments/environments/${encodeURIComponent(e.name)}`}>{e.name}</Link></li>)}</ul>
      )}
    </W>
  );
}

function Releases({ project }: { project: string }) {
  const [list, setList] = useState<Release[] | null>(null);
  useEffect(() => { let live = true; releasesApi.list({ project, state: "published" }).then((r) => live && setList(r)).catch(() => live && setList([])); return () => { live = false; }; }, [project]);
  return (
    <W id="releases" title="Releases" href="releases">
      {!list ? <Empty>Loading…</Empty> : list.length === 0 ? <Empty>No release published yet.</Empty> : (
        <ul className="ov-list">{list.slice(0, 3).map((r) => <li key={r.id}><Link href={releasesApi.pageUrl(r.project, r.version)}>{r.version}</Link> <span className="faint small">{r.published_at ? ago(r.published_at) : ""}</span></li>)}</ul>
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
        <ul className="ov-list">{list.map((a) => <li key={a.id} className="ov-row"><div className="ov-tx">{a.actor || "Someone"} {WORD[a.kind] ?? a.kind} {a.title || a.ref || ""}<div className="faint small">{ago(a.at)}</div></div></li>)}</ul>
      )}
    </W>
  );
}

function Dependencies({ path }: { path: string }) {
  return (
    <W id="deps" title="Dependencies" href={`/repositories/${path}/dependencies`}>
      <Empty>What this code depends on, and which updates are due.</Empty>
    </W>
  );
}

/** How many times the contributors are asked for before saying so, three seconds apart. */
const COUNT_TRIES = 10;

function Contributors({ path }: { path: string }) {
  const [c, setC] = useState<ContributorsAnswer | null>(null);
  const [tries, setTries] = useState(0);
  const [again, setAgain] = useState(0);
  useEffect(() => {
    let live = true, t: ReturnType<typeof setTimeout> | undefined;
    let n = 0;
    const go = () => repoOverviewApi.contributors(path).then((r) => {
      if (!live) return;
      setC(r); n += 1; setTries(n);
      if (r.state === "computing" && n < COUNT_TRIES) t = setTimeout(go, 3000);
    }).catch(() => live && setC({ state: "failed", period: "90d", commit: "" }));
    go();
    return () => { live = false; clearTimeout(t); };
  }, [path, again]);
  const list = c?.contributors ?? [];
  const waiting = !c || (c.state === "computing" && list.length === 0);
  const gaveUp = c?.state === "computing" && list.length === 0 && tries >= COUNT_TRIES;
  const retry = <button type="button" className="btn btn-sm" onClick={() => { setC(null); setTries(0); setAgain((n) => n + 1); }}>Try again</button>;
  return (
    <W id="contributors" title="Contributors" count={c?.state === "done" ? list.length : undefined}>
      {gaveUp ? <><Empty>Not counted yet: the count is taking longer than usual.</Empty>{retry}</>
        : waiting ? <Empty><span role="status">Counting the last 90 days{tries > 1 ? `, still working (${tries})` : ""}…</span></Empty>
        : c?.state === "failed" ? <><Empty>The contributors could not be counted.</Empty>{retry}</>
        : list.length === 0 ? <Empty>No commits in the last 90 days.</Empty> : (
        <ul className="ov-list">{list.slice(0, 5).map((p) => <li key={p.email || p.name} className="ov-row">{p.name} <span className="faint small">{p.commits}</span></li>)}</ul>
      )}
    </W>
  );
}

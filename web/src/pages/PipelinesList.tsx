import "../styles/pipes.css";
import { lazy, Suspense, useMemo, useState } from "react";
import { useMe } from "../auth";
import { ago } from "../format";
import { shortSha } from "../format";
import { useInstallation } from "../guided/facts";
import { LinkButton, PageHead } from "../kit/layout";
import { useNow } from "../live";
import { useOverview } from "../configApi";
import { onLink } from "../router";
import { terms } from "../terms";
import { oneOf, useUrlState, useViewTitle } from "../urlState";
import { AddButtons } from "./squadrons/shared";
import { DivLoading, DivPage } from "../kit/bits";
import { pipelineHref, stateOfRow, startKind, stepClass, took, usePipelineRows, useStars, type PRow } from "../pipelines/data";
import { PillFor, RowMenu, StageDots } from "../pipelines/parts";

const RunDialog = lazy(() => import("../pipelines/RunDialog"));

const TABS = ["all", "mine", "starred", "failing", "scheduled", "by hand"] as const;
type Tab = (typeof TABS)[number];
const SORTS = ["last", "failing", "slowest", "name"] as const;
type Sort = (typeof SORTS)[number];
const GROUPS = ["none", "project", "repository"] as const;
type Group = (typeof GROUPS)[number];
const SORT_WORD: Record<Sort, string> = { last: "last Flight", failing: "failing first", slowest: "slowest", name: "name" };

/** The pipelines: one dense table row for each pipeline file of each repository, with the latest Flight of it.
 * With a project (a folder of repositories) it lists the pipelines of that project, grouped by repository. */
export function PipelinesPage({ unit }: { unit?: string }) {
  const inst = useInstallation();
  const me = useMe();
  const now = useNow(15000);
  const { overview } = useOverview();
  const [tab, setTab] = useUrlState("tab", "all" as Tab, oneOf(...TABS));
  const [sort, setSort] = useUrlState("sort", "last" as Sort, oneOf(...SORTS));
  const [groupBy, setGroup] = useUrlState("group", (unit ? "repository" : "none") as Group, oneOf(...GROUPS));
  const [q, setQ] = useUrlState("q", "");
  const [project, setProject] = useUrlState("project", unit ?? "");
  const [repo, setRepo] = useUrlState("repo", "");
  const [stars, star] = useStars();
  const [running, setRunning] = useState<PRow | null>(null);
  const [rowLimit, setRowLimit] = useState(100);
  const units = useMemo(() => overview?.units ?? [], [overview]);
  const scope = unit ?? project;
  const inScope = useMemo(() => {
    if (!scope) return inst.projects;
    const u = units.find((x) => x.name === scope);
    return u ? inst.projects.filter((p) => u.projects.includes(p.name)) : [];
  }, [inst.projects, units, scope]);
  const data = usePipelineRows({ project: scope, repository: repo }, inst.loaded);
  useViewTitle(unit ? `Pipelines of ${unit}` : "Pipelines");

  const unitOf = (name: string) => units.find((u) => u.projects.includes(name));
  const mine = (r: PRow) => !!r.latest && r.latest.actor === me?.user;
  const shown = useMemo(() => {
    const text = q.trim().toLowerCase();
    const keep = data.rows.filter((r) => {
      if (text && !`${r.repo} ${r.name} ${r.latest?.message ?? ""} ${r.latest?.sha ?? ""} ${r.latest?.branch ?? ""} ${r.latest?.tag ?? ""}`.toLowerCase().includes(text)) return false;
      if (tab === "mine") return mine(r);
      if (tab === "starred") return stars.has(r.id);
      if (tab === "failing") return stateOfRow(r.latest) === "failed";
      if (tab === "scheduled") return r.latest?.event === "schedule";
      if (tab === "by hand") return r.latest ? startKind(r.latest) === "by hand" : false;
      return true;
    });
    const key = (r: PRow) => (r.latest ? r.latest.created_at : 0);
    const dur = (r: PRow) => (r.latest && r.latest.finished_at ? r.latest.finished_at - (r.latest.started_at || r.latest.created_at) : 0);
    const bad = (r: PRow) => (stateOfRow(r.latest) === "failed" ? 1 : 0);
    return keep.sort((a, b) => sort === "name" ? `${a.repo}/${a.name}`.localeCompare(`${b.repo}/${b.name}`)
      : sort === "slowest" ? dur(b) - dur(a) : sort === "failing" ? bad(b) - bad(a) || key(b) - key(a) : key(b) - key(a));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data.rows, q, repo, tab, sort, stars, me?.user]);

  const groups = useMemo(() => {
    const page = shown.slice(0, rowLimit);
    if (groupBy === "none") return [{ label: "", rows: page }];
    const m = new Map<string, PRow[]>();
    for (const r of page) {
      const k = groupBy === "repository" ? r.repo : unitOf(r.repo)?.display_name || unitOf(r.repo)?.name || terms().say("No {unit}");
      m.set(k, [...(m.get(k) ?? []), r]);
    }
    return [...m].sort(([a], [b]) => a.localeCompare(b)).map(([label, rows]) => ({ label, rows }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [shown, groupBy, units, rowLimit]);

  if (!inst.loaded || (unit && !overview)) return <DivPage><DivLoading>Loading…</DivLoading></DivPage>;
  const failing = data.rows.filter((r) => stateOfRow(r.latest) === "failed").length;
  const nowRunning = data.rows.filter((r) => ["running", "waiting"].includes(stateOfRow(r.latest))).length;
  const unitName = unit ? units.find((u) => u.name === unit)?.display_name || unit : "";
  const sortBtn = (label: string, s: Sort) => <button type="button" onClick={() => setSort(s)} title={`Sort by ${SORT_WORD[s]}`}>{label}{sort === s ? " ▾" : ""}</button>;
  const ariaSort = (s: Sort) => (sort === s ? "descending" as const : "none" as const);
  const count = (t: Tab) => (t === "all" ? data.rows.length : t === "failing" ? failing : t === "starred" ? [...stars].filter((id) => data.rows.some((r) => r.id === id)).length : null);

  return (
    <DivPage>
      {unit && <nav aria-label="Breadcrumb" className="pp-note" style={{ marginTop: 0 }}><a href="/units" onClick={onLink}>{terms().say("{Units}")}</a> › <a href={`/units/${encodeURIComponent(unit)}`} onClick={onLink}>{unitName}</a> › Pipelines</nav>}
      <PageHead eyebrow="Pipelines" title={unit ? `Pipelines of ${unitName}` : "Pipelines"}
        sentence={data.rows.length === 0 && data.loaded ? "A pipeline is a set of steps that runs when something happens. None exists yet."
          : unit ? terms().say(`Every pipeline of the {repositories} in ${unitName}, grouped by {repository}.`)
          : "Every pipeline you can see, from every repository, across projects."}
        actions={<>{inst.projects.length > 0 && <AddButtons sm />}{me?.runners ? <LinkButton href="/playground" icon="play">Try a pipeline without saving</LinkButton> : null}</>} />
      <p className="pp-note" role="status" style={{ marginTop: 0 }}>{data.loaded ? `${data.rows.length} ${data.rows.length === 1 ? "pipeline" : "pipelines"}${nowRunning ? `, ${nowRunning} in the air` : ""}${failing ? `, ${failing} failing` : ""}.` : "Reading the pipelines…"}</p>

      <div className="pp-bar">
        <div className="pp-tabs" role="group" aria-label="Which pipelines">
          {TABS.map((t) => <button key={t} type="button" aria-pressed={tab === t} onClick={() => setTab(t)}>{t[0].toUpperCase() + t.slice(1)}{count(t) !== null ? ` ${count(t)}` : ""}</button>)}
        </div>
        <input type="search" aria-label="Filter pipelines" placeholder="Filter pipelines" value={q} onChange={(e) => setQ(e.target.value)} />
        <div className="grow">
          {!unit && (
            <select aria-label={terms().say("{Unit}")} value={project} onChange={(e) => setProject(e.target.value)}>
              <option value="">{terms().say("{Unit}: all")}</option>
              {units.map((u) => <option key={u.name} value={u.name}>{u.display_name || u.name}</option>)}
            </select>
          )}
          <select aria-label={terms().say("{Project}")} value={repo} onChange={(e) => setRepo(e.target.value)}>
            <option value="">{terms().say("{Project}: all")}</option>
            {inScope.map((p) => <option key={p.name} value={p.name}>{p.name}</option>)}
          </select>
          <select aria-label="Group by" value={groupBy} onChange={(e) => setGroup(e.target.value as Group)}>
            {GROUPS.map((g) => <option key={g} value={g}>Group by: {g === "project" ? terms().say("{unit}") : g === "repository" ? terms().say("{project}") : g}</option>)}
          </select>
          <select aria-label="Sort" value={sort} onChange={(e) => setSort(e.target.value as Sort)}>
            {SORTS.map((s) => <option key={s} value={s}>Sort: {SORT_WORD[s]}</option>)}
          </select>
        </div>
      </div>

      <div className="pp-scroll">
        <table className="pp">
          <caption className="visually-hidden">Pipelines, one row for each, with its latest Flight</caption>
          <thead>
            <tr>
              <th scope="col" aria-sort={ariaSort("failing")}>{sortBtn("Status", "failing")}</th>
              <th scope="col" aria-sort={ariaSort("name")}>{sortBtn("Pipeline", "name")}</th>
              <th scope="col">Branch / tag</th><th scope="col">Commit</th><th scope="col">Stages</th>
              <th scope="col" className="num" aria-sort={ariaSort("slowest")}>{sortBtn("Duration", "slowest")}</th>
              <th scope="col">Started by</th>
              <th scope="col" className="num" aria-sort={ariaSort("last")}>{sortBtn("When", "last")}</th>
              <th scope="col"><span className="visually-hidden">Actions</span></th>
            </tr>
          </thead>
          <tbody>
            {!data.loaded && <tr><td colSpan={9}>Reading the pipelines…</td></tr>}
            {data.loaded && shown.length === 0 && <tr><td colSpan={9}>{data.rows.length === 0 ? "No pipelines yet." : "No pipeline matches these filters."}</td></tr>}
            {groups.map((g) => (
              <PipeGroup key={g.label || "all"} label={g.label} rows={g.rows} now={now} stars={stars} star={star} onRun={setRunning} />
            ))}
          </tbody>
        </table>
      </div>
      {shown.length > rowLimit && <p className="pp-note"><button type="button" className="btn btn-sm" onClick={() => setRowLimit((n) => n + 100)}>Show 100 more</button> Showing {rowLimit} of {shown.length}.</p>}
      {data.capped && <p className="pp-note" role="status">Only the first {data.rows.length} pipelines are loaded: filter by project or repository to see the rest.</p>}
      <p className="pp-note">
        {unit ? `This is the page of every pipeline that belongs to ${unitName}: those of its repositories, grouped by repository.` : "From a project or a repository this same page opens filtered to it, with the pipelines grouped by repository."}
        {" "}Stars are kept in this browser.
      </p>
      {running && <Suspense fallback={null}><RunDialog repo={running.repo} file={running.key} onClose={() => { setRunning(null); data.reload(); }} /></Suspense>}
    </DivPage>
  );
}

function PipeGroup({ label, rows, now, stars, star, onRun }: { label: string; rows: PRow[]; now: number; stars: Set<string>; star: (id: string) => void; onRun: (r: PRow) => void }) {
  return (
    <>
      {label && <tr className="grp"><th colSpan={9} scope="colgroup">{label} <span className="faint small">({rows.length})</span></th></tr>}
      {rows.map((r) => {
        const l = r.latest;
        const href = pipelineHref(r.repo, r.key);
        return (
          <tr key={r.id} className="row" onClick={(e) => { if (!(e.target as HTMLElement).closest("a,button,summary")) { history.pushState(null, "", href); window.dispatchEvent(new PopStateEvent("popstate")); } }}>
            <td><PillFor row={r} /></td>
            <td className="nm">
              <button type="button" className="pp-star" aria-pressed={stars.has(r.id)} aria-label={`${stars.has(r.id) ? "Unstar" : "Star"} ${r.repo} / ${r.name}`} onClick={() => star(r.id)}>{stars.has(r.id) ? "★" : "☆"}</button>
              <a href={href} onClick={onLink}>{r.repo} / {r.name}</a>
              {r.problem && <span className="faint small" title={r.problem}> · has a problem</span>}
            </td>
            <td>{l ? <code>⎇ {l.branch || l.tag || (l.pull_request ? `PR #${l.pull_request}` : "–")}</code> : <code>⎇ –</code>}</td>
            <td className="msg">{l ? <><code>{shortSha(l.sha) || "–"}</code> <span className="faint">{l.message}</span></> : <span className="faint">–</span>}</td>
            <td>{l ? <StageDots steps={l.steps.map((s) => ({ id: s.id, cls: stepClass(s.status) }))} /> : null}</td>
            <td className="num">{l ? took(l, now) : "–"}</td>
            <td>{l ? (l.event === "schedule" ? "schedule" : l.event === "webhook" ? "webhook" : l.actor || l.author || "–") : "–"}</td>
            <td className="num">{l ? ago(l.created_at, now) : "–"}</td>
            <td className="act">
              {l ? <a className="btn btn-sm" href={`/runs/${l.id}`} onClick={onLink} aria-label={`Open the latest Flight of ${r.repo} / ${r.name}`}>Open</a> : <a className="btn btn-sm" href={href} onClick={onLink} aria-label={`Open ${r.repo} / ${r.name}`}>Open</a>}
              <button type="button" className="btn btn-sm" onClick={() => onRun(r)} aria-label={`Run ${r.repo} / ${r.name}`}>Run</button>
              <RowMenu row={r} />
            </td>
          </tr>
        );
      })}
    </>
  );
}

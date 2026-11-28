import { useCallback, useEffect, useMemo, useState } from "react";
import { useMe } from "../auth";
import { ErrorBox, Link } from "../components/ui";
import { PageTabs } from "../components/PageTabs";
import { ago } from "../format";
import { useLoad } from "../guided/useLoad";
import { Dialog } from "../kit/Dialog";
import { EmptyState, LinkButton, PageHead, Sheet } from "../kit/layout";
import { Status, stateOf } from "../kit/Status";
import type { RunStatus } from "../api";
import { navigate } from "../router";
import { int, oneOf, useUrlState } from "../urlState";
import { repoListApi, rowFavorite, rowHref, rowName, type RepoRow } from "../repoListApi";
import {
  applyFilters, distinct, hasMembership, homeOf, inProject, isShared, GLOBAL_TABS, PAGE_SIZE, PROJECT_TABS, readVisited, rowStatus, SORTS, type Sort,
} from "../repoListLogic";
import { useHosting } from "./SshKeys";
import { terms } from "../terms";
import "../styles/repolist.css";

const SORT_IDS = SORTS.map((s) => s.id) as Sort[];

/** The Repositories: one page with two ways in. From the sidebar it lists every Repository the person may see; under
 * a Project (unit) it lists that Project's Repositories, with the same columns and filters. */
export function RepoListPage({ unit }: { unit?: string }) {
  const me = useMe();
  const hosting = useHosting();
  const load = useCallback((bg: boolean) => repoListApi.list(bg), []);
  const rows = useLoad(load, 15000);
  const [starred, setStarred] = useState<Record<string, boolean>>({});
  const [tab, setTab] = useUrlState("tab", "all", oneOf<string>(...(unit ? PROJECT_TABS : GLOBAL_TABS).map((t) => t.id)));
  const [q, setQ] = useUrlState("q", "");
  const [project, setProject] = useUrlState("project", "");
  const [host, setHost] = useUrlState("host", "");
  const [language, setLanguage] = useUrlState("language", "");
  const [sort, setSort] = useUrlState<Sort>("sort", "activity", oneOf(...SORT_IDS));
  const [page, setPage] = useUrlState("page", 1, int(1));
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const visited = useMemo(() => readVisited(), []);

  const all = useMemo(() => (rows.data ?? []).map((r) => ({ ...r, starred: starred[rowFavorite(r)] ?? r.starred })), [rows.data, starred]);
  const scoped = useMemo(() => (unit ? all.filter((r) => inProject(r, unit)) : all), [all, unit]);
  const membership = useMemo(() => hasMembership(all), [all]);
  const tabs = unit ? PROJECT_TABS.filter((t) => membership || (t.id !== "home" && t.id !== "shared")) : GLOBAL_TABS;
  const shown = useMemo(() => applyFilters(scoped, { unit, tab, q, project: unit ? "" : project, host, language, sort, visited }), [scoped, tab, q, project, unit, host, language, sort, visited]);
  const pages = Math.max(1, Math.ceil(shown.length / PAGE_SIZE));
  const at = Math.min(page, pages);
  const slice = shown.slice((at - 1) * PAGE_SIZE, at * PAGE_SIZE);
  useEffect(() => { if (page > pages) setPage(pages); }, [page, pages, setPage]);
  const projects = useMemo(() => {
    const m = new Map<string, string>();
    for (const r of all) if (r.project) m.set(r.project, r.project_name || r.project);
    return [...m.entries()].sort((a, b) => a[1].localeCompare(b[1]));
  }, [all]);

  const star = async (r: RepoRow) => {
    const item = rowFavorite(r), on = !r.starred;
    setStarred((s) => ({ ...s, [item]: on }));
    try { await repoListApi.star(item, on); } catch (e) { setError(e); setStarred((s) => ({ ...s, [item]: !on })); }
  };

  const T = (s: string) => terms().say(s);
  const title = unit ? `${unit} · Repositories` : "Repositories";
  const actions = unit
    ? (membership
      ? <><LinkButton href={`/units/${encodeURIComponent(unit)}?assign=rules`}>Assignment rules</LinkButton><LinkButton href={`/units/${encodeURIComponent(unit)}?assign=repository`} kind="pri">Assign repositories</LinkButton></>
      : <LinkButton href={`/units/${encodeURIComponent(unit)}/projects/new`} kind="pri">Assign repositories</LinkButton>)
    : <>
      {me?.admin && <LinkButton href="/settings/connections">Connect a Git host</LinkButton>}
      {me?.admin && hosting === "on" && <LinkButton href="/repositories/import">Import</LinkButton>}
      {me?.admin && hosting === "on" && <button type="button" className="btn btn-primary" onClick={() => setCreating(true)}>New repository</button>}
      {!me?.admin && <LinkButton href="/projects/new" kind="pri">Add a repository</LinkButton>}
      {hosting === "on" && <LinkButton href="/repositories/trash">Deleted</LinkButton>}
    </>;
  const filtered = !!(q || project || host || language) || tab !== "all";

  return (
    <div className="page">
      <PageHead eyebrow={unit ? <nav aria-label="Trail" className="rl-trail"><Link href="/units">{T("{Units}")}</Link> › <Link href={`/units/${encodeURIComponent(unit)}`}>{unit}</Link> › Repositories</nav> : undefined}
        title={title}
        sentence={unit ? T("The repositories filed in this {unit}. Add more with Assign repositories.") : "Every repository you can see, across all projects, hosted here or on a connected Git host."}
        actions={actions} />
      <ErrorBox error={error ?? rows.error} />
      <div className="rl-toolbar">
        <PageTabs tabs={tabs} current={tab} onChange={(t) => { setTab(t); setPage(1); }} label="Which repositories" />
        <input className="rl-find" type="search" aria-label="Filter repositories" placeholder="Filter repositories" value={q} onChange={(e) => { setQ(e.target.value); setPage(1); }} />
        <div className="rl-filters">
          {!unit && (
            <select aria-label="Project" value={project} onChange={(e) => { setProject(e.target.value); setPage(1); }}>
              <option value="">{T("{Unit}: all")}</option>
              {projects.map(([id, label]) => <option key={id} value={id}>{label}</option>)}
              <option value="none">Unassigned</option>
            </select>
          )}
          <select aria-label="Host" value={host} onChange={(e) => { setHost(e.target.value); setPage(1); }}>
            <option value="">Host: all</option>
            {distinct(scoped, (r) => r.host).map((h) => <option key={h} value={h}>{h}</option>)}
          </select>
          <select aria-label="Language" value={language} onChange={(e) => { setLanguage(e.target.value); setPage(1); }}>
            <option value="">Language: all</option>
            {distinct(scoped, (r) => r.language).map((l) => <option key={l} value={l}>{l}</option>)}
          </select>
          <select aria-label="Sort" value={sort} onChange={(e) => setSort(e.target.value as Sort)}>
            {SORTS.map((s) => <option key={s.id} value={s.id}>Sort: {s.label.toLowerCase()}</option>)}
          </select>
        </div>
      </div>
      {!rows.data && !rows.error && <div className="loading" role="status">Loading…</div>}
      {rows.data && slice.length === 0 && (
        <Sheet><EmptyState title={filtered ? "No repository matches" : "No repositories yet"}
          action={filtered ? <button type="button" className="btn" onClick={() => { setTab("all"); setQ(""); setProject(""); setHost(""); setLanguage(""); }}>Clear the filters</button>
            : <LinkButton href="/projects/new" kind="pri">Add a repository</LinkButton>}>
          {filtered ? "Change or clear the filters to see more." : "Connect a Git host, import repositories or make a new one, and it is listed here."}
        </EmptyState></Sheet>
      )}
      {slice.length > 0 && (
        <div className="rl-list" role="table" aria-label="Repositories">
          <div className="rl-head" role="row">
            <div role="columnheader">Repository</div><div role="columnheader">{unit ? "In this project" : "Project"}</div><div role="columnheader">{T("Last {run}")}</div>
            <div role="columnheader">Open PRs</div><div role="columnheader">Last change</div><div role="columnheader">Status</div><div role="columnheader"><span className="visually-hidden">Follow</span></div>
          </div>
          {slice.map((r) => <Row key={rowName(r) + r.host} r={r} unit={unit} onStar={() => star(r)} />)}
        </div>
      )}
      {rows.data && (
        <nav className="rl-pager" aria-label="Pages">
          <span className="rl-count" role="status">{shown.length === 0 ? "No repositories" : `Showing ${(at - 1) * PAGE_SIZE + 1} to ${Math.min(at * PAGE_SIZE, shown.length)} of ${shown.length} repositories`}</span>
          {pages > 1 && <>
            <button type="button" className="btn btn-sm" disabled={at <= 1} onClick={() => setPage(at - 1)} aria-label="Previous page">‹</button>
            <span>Page {at} of {pages}</span>
            <button type="button" className="btn btn-sm" disabled={at >= pages} onClick={() => setPage(at + 1)} aria-label="Next page">›</button>
          </>}
        </nav>
      )}
      {creating && <NewRepository onClose={() => setCreating(false)} onMade={(path) => { setCreating(false); navigate(`/repositories/${path}`); }} />}
    </div>
  );
}

function Row({ r, onStar, unit }: { r: RepoRow; onStar: () => void; unit?: string }) {
  const st = rowStatus(r);
  const name = rowName(r);
  return (
    <div className="rl-row" role="row">
      <div className="rl-name" role="cell">
        <Link href={rowHref(r)}>{name}</Link>
        <div className="rl-meta">{r.language ? `${r.language} · ` : ""}{r.host}{r.cmdb_id ? ` · CMDB ${r.cmdb_id}` : ""}{r.visibility ? ` · ${r.visibility}` : ""}{r.archived ? " · archived" : ""}</div>
      </div>
      <div role="cell">{unit
        ? (isShared(r, unit) ? <span className="rl-tag">shared · home in {homeOf(r) || "no project"}</span> : <span className="rl-tag home">home</span>)
        : <>{r.project ? <Link href={`/units/${encodeURIComponent(r.project)}`} className="rl-tag home">{r.project_name || r.project}</Link> : <span className="rl-tag">unassigned</span>}
          {(r.projects ?? []).filter((p) => p !== r.project).map((p) => <Link key={p} href={`/units/${encodeURIComponent(p)}`} className="rl-tag">+ {p}</Link>)}</>}</div>
      <div role="cell">
        {r.last
          ? <><Status state={stateOf(r.last.status as RunStatus)} /> <Link href={`/runs/${r.last.id}`}>#{r.last.number} {r.last.status}</Link></>
          : <span className="faint">{r.name ? "no Flights yet" : "not connected"}</span>}
      </div>
      <div role="cell"><b>{r.path ? r.open_pulls : "—"}</b></div>
      <div role="cell" className="faint">{r.updated_at > 0 ? ago(r.updated_at) : "—"}{r.last?.actor ? ` · ${r.last.actor}` : ""}</div>
      <div role="cell"><span className={`vchip ${st.state === "idle" ? "" : st.state}`}>{st.word}</span></div>
      <div role="cell"><button type="button" className="rl-star" aria-pressed={r.starred} aria-label={`${r.starred ? "Stop following" : "Follow"} ${name}`} title={r.starred ? "Starred" : "Star"} onClick={onStar}>{r.starred ? "★" : "☆"}</button></div>
    </div>
  );
}

function NewRepository({ onClose, onMade }: { onClose: () => void; onMade: (path: string) => void }) {
  const me = useMe();
  const [owner, setOwner] = useState(me?.user ?? "");
  const [name, setName] = useState("");
  const [visibility, setVisibility] = useState("private");
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setError(null);
    try { const r = await repoListApi.create({ owner: owner.trim(), name: name.trim(), visibility }); onMade(r.path); } catch (err) { setError(err); setBusy(false); }
  };
  return (
    <Dialog label="New repository" onClose={onClose}>
      <h2 className="h-sm">New repository</h2>
      <form onSubmit={submit} className="inputs-form" aria-label="New repository">
        <label className="field"><span>Owner</span><input value={owner} required onChange={(e) => setOwner(e.target.value)} /></label>
        <label className="field"><span>Name</span><input value={name} required data-autofocus onChange={(e) => setName(e.target.value)} /></label>
        <label className="field"><span>Visibility</span>
          <select value={visibility} onChange={(e) => setVisibility(e.target.value)}><option value="private">Private</option><option value="internal">Internal</option><option value="public">Public</option></select></label>
        <ErrorBox error={error} />
        <div className="dialog-actions">
          <button type="button" className="btn" onClick={onClose}>Cancel</button>
          <button type="submit" className="btn btn-primary" disabled={busy || !name.trim() || !owner.trim()}>{busy ? "Making…" : "Make repository"}</button>
        </div>
      </form>
    </Dialog>
  );
}

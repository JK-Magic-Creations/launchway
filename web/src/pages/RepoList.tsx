import { useCallback, useMemo, useState } from "react";
import { useMe } from "../auth";
import { Link } from "../components/ui";
import { ago } from "../format";
import { useLoad } from "../guided/useLoad";
import { Dialog } from "../kit/Dialog";
import { ErrorBox } from "../components/ui";
import { Icon } from "../kit/Icon";
import { LinkButton } from "../kit/layout";
import { StateChip, stateOf } from "../kit/Status";
import {
  ListBody, ListHeader, ListRows, ListToolbar, Pager, RowMenu, focusList, paginate, useListView,
  type EmptyCopy, type ListColumn, type ListFilter, type MenuEntry,
} from "../kit/list";
import type { RunStatus } from "../api";
import { oneOf, type Codec } from "../urlState";
import { navigate, onLink } from "../router";
import { projectsApi } from "../projectsApi";
import { repoListApi, rowFavorite, rowHref, rowName, type RepoRow } from "../repoListApi";
import {
  applyFilters, distinct, hasMembership, homeOf, hostLabel, inProject, isShared, GLOBAL_TABS, PAGE_SIZE, PROJECT_TABS, readVisited, SORTS, standing,
} from "../repoListLogic";
import { useHosting } from "./SshKeys";
import { terms } from "../terms";
import "../styles/repolist.css";

const SORT_IDS = SORTS.map((s) => s.id);
/** Where a repository is filed under a Project: the page that moves them, for people who may manage Projects. */
const ORGANIZE = "/units/organize";

/** The Repositories: one page with two ways in. From the sidebar it lists every Repository the person may see; under
 * a Project (unit) it lists that Project's Repositories, with the same columns and filters. It is the shared list kit
 * (kit/list) with this page's rows. */
export function RepoListPage({ unit }: { unit?: string }) {
  const me = useMe();
  const hosting = useHosting();
  const load = useCallback((bg: boolean) => repoListApi.list(bg), []);
  const rows = useLoad(load, 15000);
  const loadProjects = useCallback(() => projectsApi.list(), []);
  const inventory = useLoad(loadProjects);
  const loadDetail = useCallback(() => (unit ? projectsApi.show(unit) : Promise.resolve(null)), [unit]);
  const detail = useLoad(loadDetail);
  const [starred, setStarred] = useState<Record<string, boolean>>({});
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const visited = useMemo(() => readVisited(), []);
  const T = (s: string) => terms().say(s);

  const all = useMemo(() => (rows.data ?? []).map((r) => ({ ...r, starred: starred[rowFavorite(r)] ?? r.starred })), [rows.data, starred]);
  const scoped = useMemo(() => (unit ? all.filter((r) => inProject(r, unit)) : all), [all, unit]);
  const membership = useMemo(() => hasMembership(all), [all]);
  const tabDefs = unit ? PROJECT_TABS.filter((t) => membership || (t.id !== "home" && t.id !== "shared")) : GLOBAL_TABS;
  const tabIds = useMemo(() => tabDefs.map((t) => t.id as string), [tabDefs]);
  const projects = useMemo(() => {
    const m = new Map<string, string>();
    for (const r of all) if (r.project) m.set(r.project, r.project_name || r.project);
    return [...m.entries()].sort((a, b) => a[1].localeCompare(b[1]));
  }, [all]);
  const hosts = useMemo(() => [...new Set(distinct(scoped, (r) => r.host).map(hostLabel))] as string[], [scoped]);
  const languages = useMemo(() => distinct(scoped, (r) => r.language), [scoped]);
  // A value in the address that is not one of the choices reads as "all" (and the page says so) rather than filtering everything out.
  const codecs = useMemo(() => ({
    project: oneOf("none", ...projects.map(([id]) => id)) as Codec<string>,
    host: oneOf(...hosts) as Codec<string>,
    language: oneOf(...languages) as Codec<string>,
  }), [projects, hosts, languages]);
  const view = useListView({ tabs: tabIds, sorts: SORT_IDS, filters: codecs, pageSize: PAGE_SIZE });
  const { project, host, language } = view.filters;
  const refused = rows.data ? Object.entries(view.rejected).filter(([n]) => !(unit && n === "project")) : [];

  const shown = useMemo(
    () => applyFilters(scoped, { unit, tab: view.tab, q: view.q, project: unit ? "" : project, host, language, sort: view.sort as (typeof SORTS)[number]["id"], visited }),
    [scoped, unit, view.tab, view.q, project, host, language, view.sort, visited],
  );
  const counts = useMemo(
    () => Object.fromEntries(tabIds.map((t) => [t, applyFilters(scoped, { unit, tab: t, q: "", project: "", host: "", language: "", sort: "activity", visited }).length])),
    [scoped, tabIds, unit, visited]);
  const page = paginate(shown, view.page, PAGE_SIZE);
  const projectName = unit ? (inventory.data?.projects?.find((p) => p.name === unit)?.display_name || all.find((r) => r.project === unit)?.project_name || unit) : "";

  const filters: ListFilter[] = [
    ...(unit ? [] : [{ id: "project", label: "Project", allLabel: T("{Unit}: all"), value: project,
      options: [...projects.map(([id, label]) => ({ value: id, label })), ...(all.some((r) => !r.project) ? [{ value: "none", label: "No Project" }] : [])] }]),
    { id: "host", label: "Host", allLabel: "Host: all", value: host, options: hosts.map((h) => ({ value: h, label: h })) },
    { id: "language", label: "Language", allLabel: "Language: all", value: language, options: languages.map((l) => ({ value: l, label: l })) },
  ];

  const star = async (r: RepoRow) => {
    const item = rowFavorite(r), on = !r.starred;
    setStarred((s) => ({ ...s, [item]: on }));
    if (!on && view.tab === "starred") setTimeout(() => focusList("repositories"), 0);
    try { await repoListApi.star(item, on); } catch (e) { setError(e); setStarred((s) => ({ ...s, [item]: !on })); }
  };

  const admin = !!me?.admin;
  const canAssign = !!inventory.data?.may_manage;
  const inventoryOn = !!inventory.data && !["", "builtin"].includes(inventory.data.connection?.provider ?? "");
  const mayEdit = !!detail.data?.may_edit;
  const go = (href: string) => () => navigate(href);

  // The header: ONE primary action, the rest behind "More". Nothing is offered that the person may not do.
  let primary: React.ReactNode = null, more: MenuEntry[] = [];
  if (unit) {
    const u = encodeURIComponent(unit);
    if (mayEdit && membership) {
      primary = <LinkButton href={`/units/${u}?assign=repository`} kind="pri">Assign repositories</LinkButton>;
      more.push({ id: "rules", label: "Assignment rules", onChoose: go(`/units/${u}?assign=rules`) });
    } else if (mayEdit) {
      primary = <LinkButton href={`/units/${u}/projects/new`} kind="pri">Add a repository</LinkButton>;
    }
  } else if (admin && hosting === "on") {
    primary = <button type="button" className="btn btn-primary" onClick={() => setCreating(true)}>New repository</button>;
    more = [{ id: "import", label: "Import", onChoose: go("/repositories/import") }, { id: "connect", label: "Connect a Git host", onChoose: go("/settings/connections") }];
  } else if (admin) {
    primary = <LinkButton href="/settings/connections" kind="pri">Connect a Git host</LinkButton>;
  } else {
    primary = <LinkButton href="/projects/new" kind="pri">Add a repository</LinkButton>;
  }
  if (!unit && hosting === "on") more.push({ id: "deleted", label: "Deleted repositories", onChoose: go("/repositories/trash") });

  const where = (r: RepoRow) => {
    if (unit) return isShared(r, unit) ? <span className="rl-tag">shared · home in {homeOf(r) || "no Project"}</span> : <span className="rl-tag home">home</span>;
    if (!r.project) {
      return <><span className="rl-tag">No Project</span>{canAssign && <a href={ORGANIZE} onClick={onLink} className="rl-assign" aria-label={`Assign ${rowName(r)} to a Project`}>Assign</a>}</>;
    }
    const others = (r.projects ?? []).filter((p) => p !== r.project);
    const tag = (p: string) => <Link key={p} href={`/units/${encodeURIComponent(p)}`} className="rl-tag">{p}</Link>;
    return (
      <>
        <Link href={`/units/${encodeURIComponent(r.project)}`} className="rl-tag home">{r.project_name || r.project}</Link>
        {others.length === 1 && <>+ {tag(others[0])}</>}
        {others.length > 1 && <details className="rl-others"><summary>+ {others.length} other Projects</summary>{others.map(tag)}</details>}
      </>
    );
  };

  const columns: ListColumn<RepoRow>[] = [
    { id: "project", header: unit ? "In this Project" : "Project", width: "1.4fr", render: where },
    {
      id: "flight", header: T("Last {run}"), width: "1.3fr",
      render: (r) => r.last
        ? <>
          <Link href={`/runs/${r.last.id}`}>#{r.last.number}</Link> <StateChip state={stateOf(r.last.status as RunStatus)} />
          {r.last.status === "failed" && r.failed_step && <div className="lk-faint">at step {r.failed_step}</div>}
          {r.needs > 0 && <div className="lk-faint">{T(`Waiting for ${r.needs} {clearance}${r.needs > 1 ? "s" : ""}`)}</div>}
        </>
        : <span className="faint">{r.name ? "No Flights yet" : "Not connected"}</span>,
    },
    { id: "pulls", header: "Pull requests", width: ".8fr", render: (r) => (r.path ? <Link href={`${rowHref(r)}/pulls`}><b>{r.open_pulls}</b></Link> : "—") },
    { id: "change", header: "Last change", width: "1.1fr", render: (r) => <span className="faint">{r.updated_at > 0 ? ago(r.updated_at) : "—"}{r.last?.actor ? ` · ${r.last.actor}` : ""}</span> },
    {
      id: "status", header: "Status", width: "1.6fr",
      render: (r) => { const st = standing(r); return <><StateChip state={st.state}>{st.word}</StateChip>{r.error && <div className="lk-faint">{r.error}</div>}</>; },
    },
  ];
  const menuFor = (r: RepoRow): MenuEntry[] => [
    { id: "open", label: "Open", onChoose: go(rowHref(r)) },
    ...(r.path ? [{ id: "settings", label: "Settings", onChoose: go(`${rowHref(r)}/settings`) }] : []),
    ...(canAssign && !r.project ? [{ id: "assign", label: "Assign to a Project", onChoose: go(ORGANIZE) }] : []),
    { id: "star", label: r.starred ? "Unstar" : "Star", onChoose: () => star(r) },
  ];

  const EMPTY: Record<string, string[]> = {
    mine: ["None are yours yet", "Repositories you own or start Flights on are listed here."],
    starred: ["No stars yet", "Star one with the ☆ in its row."],
    visited: ["Nothing opened lately", "The ones you open are listed here, newest first. Kept in this browser only: another browser starts empty."],
    unassigned: ["Every repository has a Project", "One that no Project holds is listed here."],
    home: ["None at home here", "A repository whose home is this Project is listed here."],
    shared: ["Nothing shared in", "A repository from another Project that this one uses is listed here."],
    failing: ["Nothing is failing", "A repository that is failing or cannot be reached is listed here."],
  };
  const [title, text] = EMPTY[view.tab] ?? [];
  const empty: EmptyCopy = title
    ? { title, body: text }
    : unit
      ? { title: `No repositories in ${projectName} yet`, body: "Assign repositories to this Project by hand or by rule.", action: primary }
      : { title: "No repositories yet", body: "Connect a Git host, import repositories or make a new one, and it is listed here.", action: primary };
  const searched = view.q !== "" || Object.values(view.filters).some((v) => v !== "");

  return (
    <div className="page">
      <ListHeader
        title={unit ? `${projectName} · Repositories` : "Repositories"}
        description={unit ? T("The repositories filed in this {unit}. Add more with Assign repositories.") : "Every repository you can see, across all Projects, hosted here or on a connected Git host."}
        primary={primary} more={more} />
      <ErrorBox error={error} />
      <ListToolbar noun="repositories" tabs={tabDefs.map((t) => ({ id: t.id, label: t.label, count: counts[t.id] }))} tab={view.tab} tabHref={view.tabHref} onTab={view.setTab}
        q={view.q} onQ={view.setQ} filters={filters} onFilter={view.setFilter} sorts={SORTS.map((s) => ({ id: s.id, label: s.label }))} sort={view.sort} onSort={view.setSort} />
      {refused.length > 0 && <p className="rl-refused" role="status">{refused.map(([n, v]) => `“${v}” is not a ${n} here`).join("; ")}, so all are shown.</p>}
      <ListBody noun="repositories" loading={rows.loading} loaded={!!rows.data} error={rows.error} onRetry={rows.reload} count={shown.length} narrowed={searched} onClear={view.clear} empty={empty}>
        <ListRows noun="repositories" label="Repositories" nameHeader="Repository" columns={columns} items={page.slice} rowKey={(r) => rowName(r) + r.host}
          name={(r) => <Link href={rowHref(r)}>{rowName(r)}</Link>}
          lines={(r) => [r.description, [r.language, hostLabel(r.host), r.pipelines > 0 ? `${r.pipelines} pipeline${r.pipelines === 1 ? "" : "s"}` : "", inventoryOn && r.cmdb_id ? `Inventory id ${r.cmdb_id}` : "", r.visibility, r.archived ? "archived" : ""].filter(Boolean).join(" · ")]}
          tile={() => <Icon name="code" />}
          star={(r) => <button type="button" className="rl-star" aria-pressed={r.starred} aria-label={`${r.starred ? "Unstar" : "Star"} ${rowName(r)}`} title={r.starred ? "Starred" : "Star"} onClick={() => star(r)}>{r.starred ? "★" : "☆"}</button>}
          menu={(r) => <RowMenu label="⋮" caret={false} ariaLabel={`More for ${rowName(r)}`} entries={menuFor(r)} />} />
      </ListBody>
      {rows.data && <Pager noun="repositories" at={page.at} pages={page.pages} from={page.from} to={page.to} total={page.total} onPage={view.setPage} />}
      {creating && <NewRepository onClose={() => setCreating(false)} onMade={(path) => { setCreating(false); navigate(`/repositories/${path}`); }} />}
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

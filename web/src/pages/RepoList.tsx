import { useCallback, useMemo, useState } from "react";
import { useMe } from "../auth";
import { Link } from "../components/ui";
import { ago } from "../format";
import { useLoad } from "../guided/useLoad";
import { Dialog } from "../kit/Dialog";
import { ErrorBox } from "../components/ui";
import { Icon } from "../kit/Icon";
import { LinkButton } from "../kit/layout";
import { StateChip } from "../kit/Status";
import {
  ListBody, ListHeader, ListRows, ListToolbar, Pager, RowMenu, paginate, useListView,
  type EmptyCopy, type ListColumn, type ListFilter, type ListRow, type MenuEntry,
} from "../kit/list";
import { navigate } from "../router";
import { projectsApi } from "../projectsApi";
import { repoListApi, rowFavorite, rowHref, rowName, type RepoRow } from "../repoListApi";
import {
  applyFilters, distinct, hasMembership, homeOf, hostLabel, inProject, isShared, GLOBAL_TABS, PAGE_SIZE, PROJECT_TABS, readVisited, rowState, SORTS,
} from "../repoListLogic";
import { RepoAssignDialog } from "./RepoAssign";
import { useHosting } from "./SshKeys";
import { terms } from "../terms";
import "../styles/repolist.css";

const SORT_IDS = SORTS.map((s) => s.id);
const FILTERS = ["project", "host", "language"] as const;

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
  const [starred, setStarred] = useState<Record<string, boolean>>({});
  const [creating, setCreating] = useState(false);
  const [assigning, setAssigning] = useState<RepoRow | null>(null);
  const [error, setError] = useState<unknown>(null);
  const visited = useMemo(() => readVisited(), []);
  const T = (s: string) => terms().say(s);

  const all = useMemo(() => (rows.data ?? []).map((r) => ({ ...r, starred: starred[rowFavorite(r)] ?? r.starred })), [rows.data, starred]);
  const scoped = useMemo(() => (unit ? all.filter((r) => inProject(r, unit)) : all), [all, unit]);
  const membership = useMemo(() => hasMembership(all), [all]);
  const tabDefs = unit ? PROJECT_TABS.filter((t) => membership || (t.id !== "home" && t.id !== "shared")) : GLOBAL_TABS;
  const tabIds = useMemo(() => tabDefs.map((t) => t.id as string), [tabDefs]);
  const view = useListView({ tabs: tabIds, sorts: SORT_IDS, filters: FILTERS, pageSize: PAGE_SIZE });
  const { project, host, language } = view.filters;

  const shown = useMemo(
    () => applyFilters(scoped, { unit, tab: view.tab, q: view.q, project: unit ? "" : project, host, language, sort: view.sort as (typeof SORTS)[number]["id"], visited }),
    [scoped, unit, view.tab, view.q, project, host, language, view.sort, visited],
  );
  const counts = useMemo(
    () => Object.fromEntries(tabIds.map((t) => [t, applyFilters(scoped, { unit, tab: t, q: "", project: "", host: "", language: "", sort: "activity", visited }).length])),
    [scoped, tabIds, unit, visited]);
  const page = paginate(shown, view.page, PAGE_SIZE);

  const projects = useMemo(() => {
    const m = new Map<string, string>();
    for (const r of all) if (r.project) m.set(r.project, r.project_name || r.project);
    return [...m.entries()].sort((a, b) => a[1].localeCompare(b[1]));
  }, [all]);
  const filters: ListFilter[] = [
    ...(unit ? [] : [{ id: "project", label: "Project", allLabel: T("{Unit}: all"), value: project,
      options: [...projects.map(([id, label]) => ({ value: id, label })), ...(all.some((r) => !r.project) ? [{ value: "none", label: "No Project" }] : [])] }]),
    { id: "host", label: "Host", allLabel: "Host: all", value: host, options: [...new Set(distinct(scoped, (r) => r.host).map(hostLabel))].map((h) => ({ value: h, label: h })) },
    { id: "language", label: "Language", allLabel: "Language: all", value: language, options: distinct(scoped, (r) => r.language).map((l) => ({ value: l, label: l })) },
  ];

  const star = async (r: RepoRow) => {
    const item = rowFavorite(r), on = !r.starred;
    setStarred((s) => ({ ...s, [item]: on }));
    try { await repoListApi.star(item, on); } catch (e) { setError(e); setStarred((s) => ({ ...s, [item]: !on })); }
  };

  const admin = !!me?.admin;
  const canAssign = !!inventory.data?.may_manage;
  const inventoryOn = !!inventory.data && !["", "builtin"].includes(inventory.data.connection?.provider ?? "");
  const go = (href: string) => () => navigate(href);

  // The header: ONE primary action, the rest behind "More".
  let primary: React.ReactNode, more: MenuEntry[] = [];
  if (unit) {
    const u = encodeURIComponent(unit);
    primary = <LinkButton href={membership ? `/units/${u}?assign=repository` : `/units/${u}/projects/new`} kind="pri">Assign repositories</LinkButton>;
    if (membership) more.push({ id: "rules", label: "Assignment rules", onChoose: go(`/units/${u}?assign=rules`) });
  } else if (admin && hosting === "on") {
    primary = <button type="button" className="btn btn-primary" onClick={() => setCreating(true)}>New repository</button>;
    more = [{ id: "import", label: "Import", onChoose: go("/repositories/import") }, { id: "connect", label: "Connect a Git host", onChoose: go("/settings/connections") }];
  } else if (admin) {
    primary = <LinkButton href="/settings/connections" kind="pri">Connect a Git host</LinkButton>;
  } else {
    primary = <LinkButton href="/projects/new" kind="pri">Add a repository</LinkButton>;
  }
  if (!unit && hosting === "on") more.push({ id: "deleted", label: "Deleted repositories", onChoose: go("/repositories/trash") });

  const body = (r: RepoRow): ListRow => {
    const name = rowName(r);
    const st = rowState(r);
    const pulls = r.path ? `${rowHref(r)}/pulls` : "";
    const facts = [r.language, hostLabel(r.host), inventoryOn && r.cmdb_id ? `Inventory id ${r.cmdb_id}` : "", r.visibility, r.archived ? "archived" : ""].filter(Boolean).join(" · ");
    const others = (r.projects ?? []).filter((p) => p !== r.project);
    const where = unit
      ? (isShared(r, unit) ? <span className="rl-tag">shared · home in {homeOf(r) || "no Project"}</span> : <span className="rl-tag home">home</span>)
      : r.project
        ? <>
          <Link href={`/units/${encodeURIComponent(r.project)}`} className="rl-tag home">{r.project_name || r.project}</Link>
          {others.length === 1 && <Link href={`/units/${encodeURIComponent(others[0])}`} className="rl-tag">+ {others[0]}</Link>}
          {others.length > 1 && <span className="rl-tag" title={others.join(", ")}>+ {others.length} other Projects</span>}
        </>
        : <>
          <span className="rl-tag">No Project</span>
          {canAssign && <button type="button" className="rl-assign" aria-label={`Assign ${name} to a Project`} onClick={() => setAssigning(r)}>Assign</button>}
        </>;
    const entries: MenuEntry[] = [
      { id: "open", label: "Open", onChoose: go(rowHref(r)) },
      ...(r.path ? [{ id: "settings", label: "Settings", onChoose: go(`${rowHref(r)}/settings`) }] : []),
      ...(canAssign && !r.project ? [{ id: "assign", label: "Assign to a Project", onChoose: () => setAssigning(r) }] : []),
      { id: "star", label: r.starred ? "Stop following" : "Follow", onChoose: () => star(r) },
    ];
    return {
      key: name + r.host,
      tile: <Icon name="code" />,
      name: <Link href={rowHref(r)}>{name}</Link>,
      lines: [facts],
      cells: [
        where,
        r.last
          ? <>
            <Link href={`/runs/${r.last.id}`}>#{r.last.number}</Link> <StateChip state={rowState({ ...r, running: 0, needs: 0, error: undefined })} />
            {r.needs > 0 && <div className="lk-faint">{T(`Waiting for ${r.needs} {clearance}${r.needs > 1 ? "s" : ""}`)}</div>}
          </>
          : <span className="faint">{r.name ? "No Flights yet" : "Not connected"}</span>,
        pulls ? <Link href={pulls}><b>{r.open_pulls}</b></Link> : "—",
        <span className="faint">{r.updated_at > 0 ? ago(r.updated_at) : "—"}{r.last?.actor ? ` · ${r.last.actor}` : ""}</span>,
        <StateChip state={st} />,
      ],
      star: <button type="button" className="rl-star" aria-pressed={r.starred} aria-label={`${r.starred ? "Stop following" : "Follow"} ${name}`} title={r.starred ? "Starred" : "Star"} onClick={() => star(r)}>{r.starred ? "★" : "☆"}</button>,
      menu: <RowMenu label="⋮" caret={false} ariaLabel={`More for ${name}`} entries={entries} />,
    };
  };
  const columns: ListColumn[] = [
    { id: "project", header: unit ? "In this project" : "Project", width: "1.4fr" },
    { id: "flight", header: T("Last {run}"), width: "1.3fr" },
    { id: "pulls", header: "Pull requests", width: ".8fr" },
    { id: "change", header: "Last change", width: "1.1fr" },
    { id: "status", header: "Status", width: "1.1fr" },
  ];

  const none: EmptyCopy = unit
    ? { title: `No repositories in ${unit} yet`, body: "Assign repositories to this Project by hand or by rule, and they are listed here.", action: <LinkButton href={`/units/${encodeURIComponent(unit)}?assign=repository`} kind="pri">Assign repositories</LinkButton> }
    : { title: "No repositories yet", body: "Connect a Git host, import repositories or make a new one, and it is listed here.", action: admin ? <LinkButton href="/settings/connections" kind="pri">Connect a Git host</LinkButton> : <LinkButton href="/projects/new" kind="pri">Add a repository</LinkButton> };
  const emptyTab: Record<string, EmptyCopy> = {
    all: none,
    mine: { title: "None of these are yours yet", body: "Repositories you own or start Flights on are listed here." },
    starred: { title: "You have not starred a repository", body: "Star one with the ☆ in its row and it is listed here." },
    visited: { title: "You have not opened a repository lately", body: "The ones you open are listed here, newest first. This list is kept in this browser only, so another browser or device starts empty." },
    unassigned: { title: "Every repository has a Project", body: "A repository that no Project holds is listed here, so you can assign it." },
    home: { title: "No repository is at home here", body: "A repository whose home is this Project is listed here." },
    shared: { title: "Nothing is shared into this Project", body: "A repository from another Project that this one uses is listed here." },
    failing: { title: "Nothing is failing", body: "A repository whose last Flight failed is listed here." },
  };
  const searched = view.q !== "" || Object.values(view.filters).some((v) => v !== "");

  return (
    <div className="page">
      <ListHeader
        eyebrow={unit ? <nav aria-label="Trail" className="rl-trail"><Link href="/units">{T("{Units}")}</Link> › <Link href={`/units/${encodeURIComponent(unit)}`}>{unit}</Link> › Repositories</nav> : undefined}
        title={unit ? `${unit} · Repositories` : "Repositories"}
        description={unit ? T("The repositories filed in this {unit}. Add more with Assign repositories.") : "Every repository you can see, across all projects, hosted here or on a connected Git host."}
        primary={primary} more={more} />
      <ErrorBox error={error} />
      <ListToolbar noun="repositories" tabs={tabDefs.map((t) => ({ id: t.id, label: t.label, count: counts[t.id] }))} tab={view.tab} onTab={view.setTab}
        q={view.q} onQ={view.setQ} filters={filters} onFilter={view.setFilter} sorts={SORTS.map((s) => ({ id: s.id, label: s.label }))} sort={view.sort} onSort={view.setSort} />
      <div role="tabpanel" aria-labelledby={`tab-${view.tab}`}>
        <ListBody noun="repositories" loading={rows.loading} error={rows.error} onRetry={rows.reload} count={shown.length} narrowed={searched} onClear={view.clear}
          empty={emptyTab[view.tab] ?? none}>
          <ListRows label="Repositories" nameHeader="Repository" columns={columns} rows={page.slice.map(body)} />
        </ListBody>
      </div>
      {rows.data && <Pager noun="repositories" at={page.at} pages={page.pages} from={page.from} to={page.to} total={page.total} onPage={view.setPage} />}
      {creating && <NewRepository onClose={() => setCreating(false)} onMade={(path) => { setCreating(false); navigate(`/repositories/${path}`); }} />}
      {assigning && <RepoAssignDialog row={assigning} projects={inventory.data?.projects ?? []} onClose={() => setAssigning(null)} onDone={() => { setAssigning(null); rows.reload(); }} />}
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

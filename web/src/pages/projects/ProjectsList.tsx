import { useCallback, useState } from "react";
import { ErrorBox } from "../../components/ui";
import { useLoad } from "../../guided/useLoad";
import { ago, needLook } from "../../format";
import { Button, EmptyState, LinkButton, PageHead, Sheet } from "../../kit/layout";
import { Chip, type Tone } from "../../kit/Status";
import { Tabs } from "../../kit/Tabs";
import { onLink } from "../../router";
import { projectsApi, type ProjectList, type ProjectRow } from "../../projectsApi";
import { terms } from "../../terms";
import { oneOf, str, useUrlState } from "../../urlState";
import { ConnectDialog } from "./ConnectDialog";
import { NewProjectDialog } from "./NewProjectDialog";
import { HEALTH_WORD, projectHref, starred, toggleStar, visited } from "./shared";
import "../../projects.css";
import { DivLoading, DivPage } from "../../kit/bits";

const TABS = ["all", "mine", "starred", "visited", "pci"] as const;
type Tab = (typeof TABS)[number];
const SORTS = ["activity", "name", "health", "needs"] as const;
type Sort = (typeof SORTS)[number];
const PAGE = 10;
const TONE: Record<ProjectRow["health"], Tone | undefined> = { healthy: "ok", failing: "bad", running: "run", none: undefined };

function sorter(by: Sort): (a: ProjectRow, b: ProjectRow) => number {
  const name = (a: ProjectRow, b: ProjectRow) => (a.display_name || a.name).toLowerCase().localeCompare((b.display_name || b.name).toLowerCase());
  const rank = { failing: 0, running: 1, none: 2, healthy: 3 };
  switch (by) {
    case "activity": return (a, b) => b.last_at - a.last_at || name(a, b);
    case "health": return (a, b) => rank[a.health] - rank[b.health] || name(a, b);
    case "needs": return (a, b) => b.needs - a.needs || name(a, b);
    default: return name;
  }
}

/** Every Project (an application service) with its owner, health and counts; the tabs, the sort and the business
 * application filter are in the address so a view can be bookmarked. */
export function ProjectsListPage() {
  const fn = useCallback(() => projectsApi.list(), []);
  const { data, error, reload } = useLoad<ProjectList>(fn, 30000);
  const [tab, setTab] = useUrlState("tab", "all" as Tab, oneOf<Tab>(...TABS));
  const [sort, setSort] = useUrlState("sort", "activity" as Sort, oneOf<Sort>(...SORTS));
  const [biz, setBiz] = useUrlState("app", "", str);
  const [page, setPage] = useState(0);
  const [stars, setStars] = useState(starred);
  const [dialog, setDialog] = useState<"" | "new" | "connect">("");
  const t = terms();
  if (error && !data) return <DivPage><ErrorBox error={error} /></DivPage>;
  if (!data) return <DivPage><DivLoading>Loading…</DivLoading></DivPage>;

  const all = data.projects ?? [];
  const seen = visited();
  const inTab = (k: Tab, p: ProjectRow) => {
    switch (k) {
      case "mine": return p.mine;
      case "starred": return stars.includes(p.name);
      case "visited": return seen.includes(p.name);
      case "pci": return p.pci_scope;
      default: return true;
    }
  };
  const count = (k: Tab) => all.filter((p) => inTab(k, p)).length;
  let rows = all.filter((p) => inTab(tab, p) && (!biz || p.business_application === biz));
  rows = [...rows].sort(tab === "visited" ? (a, b) => seen.indexOf(a.name) - seen.indexOf(b.name) : sorter(sort));
  const pages = Math.max(1, Math.ceil(rows.length / PAGE));
  const at = Math.min(page, pages - 1);
  const shown = rows.slice(at * PAGE, at * PAGE + PAGE);
  const apps = [...new Set(all.map((p) => p.business_application).filter((x): x is string => !!x))].sort();
  const cmdb = data.connection.provider !== "builtin" && data.connection.provider !== "";
  const sentence = all.length === 0
    ? t.say("A {unit} is an application service: its owner, its repositories and pipelines, and the places it launches to.")
    : t.say("Application services: each with an accountable owner, its repositories, pipelines and places it launches to.");

  return (
    <div className="page pj-page">
      <PageHead eyebrow={t.say("{Units}")} title={t.say("{Units}")} sentence={sentence}
        actions={<>
          <LinkButton href="/units/business-applications">Business applications</LinkButton>
          {data.may_manage ? <>
          <Button onClick={() => setDialog("connect")}>{cmdb ? "CMDB connection" : "Connect a CMDB"}</Button>
          <Button kind="pri" icon="plus" onClick={() => setDialog("new")}>{t.say("New {unit}")}</Button>
        </> : null}</>} />
      {cmdb && (
        <p className="sub" role="status">
          {data.connection.provider} is in charge of the inventory{data.connection.last_synced_at ? <>, last synced {ago(data.connection.last_synced_at)}</> : ", not synced yet"}
          {data.connection.last_status === "failed" && <> (the last sync failed: {data.connection.last_error})</>}
          {data.conflicts > 0 && <>; <b>{data.conflicts} {data.conflicts === 1 ? "difference" : "differences"}</b> from the CMDB left alone</>}.
        </p>
      )}
      {!data.may_manage && data.why && <p className="sq-why">{data.why}</p>}
      <div className="pj-tools">
        <Tabs label={t.say("Filter the {units}")} on={tab} onChange={(id) => { setTab(id as Tab); setPage(0); }}
          tabs={[{ id: "all", label: `All ${count("all")}` }, { id: "mine", label: `Mine ${count("mine")}` }, { id: "starred", label: `Starred ${count("starred")}` },
            { id: "visited", label: `Last visited ${count("visited")}` }, { id: "pci", label: `PCI scope ${count("pci")}` }]} />
        <div className="pj-tools">
          <label>Sort
            <select value={sort} onChange={(e) => setSort(e.target.value as Sort)} disabled={tab === "visited"}>
              <option value="activity">Last activity</option><option value="name">Name</option><option value="health">Health</option><option value="needs">Needs a person</option>
            </select>
          </label>
          {apps.length > 0 && (
            <label>Business application
              <select value={biz} onChange={(e) => { setBiz(e.target.value); setPage(0); }}>
                <option value="">all</option>{apps.map((a) => <option key={a} value={a}>{a}</option>)}
              </select>
            </label>
          )}
        </div>
      </div>
      {all.length === 0 ? (
        <Sheet><EmptyState title={t.say("No {units} yet")} action={data.may_manage ? <Button kind="pri" icon="plus" onClick={() => setDialog("new")}>{t.say("New {unit}")}</Button> : undefined}>
          {t.say("Make one in Launchway's own inventory, or connect a CMDB and make one from an application service in it.")}
        </EmptyState></Sheet>
      ) : (
        <Sheet pad={false}>
          {shown.length === 0 && <p className="sh-b faint">{tab === "all" ? "Nothing matches." : tab === "mine" ? "You are the owner of none yet." : tab === "starred" ? t.say("Star a {unit} to keep it here.") : tab === "visited" ? "Nothing opened in this browser yet." : t.say("No {unit} is in the scope of card-data rules.")}</p>}
          <ul className="rowlist pj-rows">
            {shown.map((p) => (
              <li key={p.name} className="pj-row" data-project={p.name}>
                <span className="pj-tile" aria-hidden="true">{(p.display_name || p.name).slice(0, 1).toUpperCase()}</span>
                <div className="main">
                  <div className="nm"><a href={projectHref(p.name)} onClick={onLink}>{p.display_name || p.name}</a> {p.pci_scope && <span className="pj-tag">PCI scope</span>}</div>
                  <div className="sb">{p.description || p.business_application || ""}</div>
                </div>
                <div className="cell">{p.owner ? <>{p.owner}<div className="sb">{p.support_group || ""}</div></> : <span className="faint">no owner yet</span>}</div>
                <div className="cell">{p.flights} {p.flights === 1 ? t.lower("project") : t.pluralLower("project")}<div className="sb">{p.components} components</div></div>
                <div className="cell sq-chips">
                  <Chip tone={TONE[p.health]}>{HEALTH_WORD[p.health]}</Chip>
                  {p.needs > 0 && <Chip tone="warn">{needLook(p.needs)}</Chip>}
                  <button type="button" className="star" aria-pressed={stars.includes(p.name)} aria-label={`Star ${p.display_name || p.name}`} onClick={() => setStars(toggleStar(p.name))}>{stars.includes(p.name) ? "★" : "☆"}</button>
                </div>
              </li>
            ))}
          </ul>
          <div className="pj-pager">
            <span className="faint">{rows.length === 0 ? "Showing none" : `Showing ${at * PAGE + 1} to ${at * PAGE + shown.length} of ${rows.length}`}</span>
            {pages > 1 && <span>
              <Button sm disabled={at === 0} onClick={() => setPage(at - 1)}>Previous</Button>{" "}
              <Button sm disabled={at >= pages - 1} onClick={() => setPage(at + 1)}>Next</Button>
            </span>}
          </div>
        </Sheet>
      )}
      {data.unassigned > 0 && <p className="sub">{data.unassigned} {data.unassigned === 1 ? "component belongs" : "components belong"} to no {t.lower("unit")} yet. Open a {t.lower("unit")} and choose “Assign repositories and pipelines”.</p>}
      {dialog === "new" && <NewProjectDialog cmdb={cmdb} onClose={() => setDialog("")} onDone={() => { setDialog(""); reload(); }} />}
      {dialog === "connect" && <ConnectDialog onClose={() => { setDialog(""); reload(); }} />}
    </div>
  );
}

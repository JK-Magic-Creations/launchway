import { useCallback } from "react";
import { ErrorBox } from "../../components/ui";
import { useLoad } from "../../guided/useLoad";
import { EmptyState, PageHead, Sheet } from "../../kit/layout";
import { DivLoading, DivPage } from "../../kit/bits";
import { onLink } from "../../router";
import { changesApi } from "../../changesApi";
import { projectsApi } from "../../projectsApi";
import { projectHref } from "../projects/shared";
import "../../projects.css";

const DAY = 86400000;

/** Business applications: each with its owner, its Projects, and the change failure rate and open incidents across them. */
export function BusinessApplicationsPage() {
  const fn = useCallback(async (bg: boolean) => {
    const [list, changes, incidents] = await Promise.all([projectsApi.list(), changesApi.list({ limit: 1000 }, bg), changesApi.incidents({ limit: 1000 }, bg)]);
    return { list, changes, incidents, since: Date.now() - 90 * DAY };
  }, []);
  const { data, error } = useLoad(fn, 60000);
  if (error && !data) return <DivPage><ErrorBox error={error} /></DivPage>;
  if (!data) return <DivPage><DivLoading>Loading…</DivLoading></DivPage>;
  const owners = new Map(data.list.business_applications.map((b) => [b.name, b]));
  const names = [...new Set([...owners.keys(), ...data.list.projects.map((p) => p.business_application).filter((x): x is string => !!x)])].sort();
  const rows = names.map((name) => {
    const projects = data.list.projects.filter((p) => p.business_application === name);
    const set = new Set(projects.map((p) => p.name));
    const changes = data.changes.filter((c) => c.source === "launch" && c.project && set.has(c.project) && c.created_at >= data.since);
    const failed = changes.filter((c) => c.state === "closed_failed" || c.state === "closed_rolled_back").length;
    const open = data.incidents.filter((n) => n.project && set.has(n.project) && n.state !== "resolved" && !n.draft).length;
    return { name, owner: owners.get(name)?.business_owner, projects, changes: changes.length, failed, open };
  });
  return (
    <div className="page pj-page">
      <PageHead eyebrow="Projects" title="Business applications" sentence="What the business calls each application, who owns it, its Projects, and how their changes and incidents have gone in the last 90 days." />
      {rows.length === 0 ? <Sheet><EmptyState title="No business applications yet">Set the business application on a Project's facts, or connect a CMDB.</EmptyState></Sheet> : (
        <Sheet pad={false}>
          <ul className="rowlist pj-rows" aria-label="Business applications">{rows.map((r) => (
            <li key={r.name} className="pj-row" data-business-app={r.name}>
              <div className="main"><div className="nm">{r.name}</div><div className="sb">{r.owner ? `Owned by ${r.owner}` : "no business owner yet"}</div></div>
              <div className="cell">{r.projects.length === 0 ? <span className="faint">no Projects</span> : r.projects.map((p, i) => <span key={p.name}>{i > 0 && ", "}<a href={projectHref(p.name)} onClick={onLink}>{p.display_name || p.name}</a></span>)}</div>
              <div className="cell">{r.changes} changes<div className="sb">{r.changes ? `${Math.round((r.failed / r.changes) * 100)}% failed or rolled back` : "no rate yet"}</div></div>
              <div className="cell">{r.open} open {r.open === 1 ? "incident" : "incidents"}</div>
            </li>))}</ul>
        </Sheet>
      )}
    </div>
  );
}

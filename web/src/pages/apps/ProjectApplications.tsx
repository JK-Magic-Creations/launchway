import { useCallback, useMemo } from "react";
import { ApiError } from "../../api";
import { Empty, ErrorBox } from "../../components/ui";
import { useInstallation } from "../../guided/facts";
import { useLoad } from "../../guided/useLoad";
import { EmptyState, LinkButton, PageHead, Sheet } from "../../kit/layout";
import { SpanHidden } from "../../kit/bits";
import { onLink } from "../../router";
import { projectsApi, type ProjectInventory } from "../../projectsApi";
import { terms } from "../../terms";
import { oneOf, useUrlState } from "../../urlState";
import "../../apps.css";
import { applicationHref, applicationsOf, environmentsOf, matches, reposOf, type AppFilter, type Application } from "./model";
import { CellPills, RuntimeMark, VersionMono } from "./parts";

/** Every application of a Project against the environments it is launched to: its version and health in each, and a way in. */
export function ProjectApplicationsPage({ unit }: { unit: string }) {
  const inst = useInstallation();
  const fn = useCallback(() => projectsApi.show(unit), [unit]);
  const inv = useLoad<ProjectInventory>(fn, 20000);
  const [filter, setFilter] = useUrlState<AppFilter>("show", "all", oneOf<AppFilter>("all", "unhealthy", "drifted"));
  const [runtime, setRuntime] = useUrlState("runtime", "all", oneOf("all", "kubernetes"));
  const [q, setQ] = useUrlState("q", "");
  const t = terms();
  const list = useMemo(() => applicationsOf(inst.environments, inst.applications, reposOf(inv.data)), [inst.environments, inst.applications, inv.data]);
  const shown = list.filter((a) => matches(a, filter, q) && (runtime === "all" || a.runtime === runtime));
  const envs = environmentsOf(list, inst.environments);
  const unhealthy = list.filter((a) => a.cells.some((c) => c.unhealthy)).length;
  const drifted = list.filter((a) => a.cells.some((c) => c.drifted)).length;

  if (inv.error && !inv.data) {
    if (inv.error instanceof ApiError && inv.error.status === 404) return <div className="page"><Empty title={t.say("There is no {unit} called " + unit)}><a href="/units" onClick={onLink}>{t.say("See every {unit}")}</a>.</Empty></div>;
    return <div className="page"><ErrorBox error={inv.error} /></div>;
  }
  if (!inv.data || !inst.loaded) return <div className="page"><div className="loading">Loading…</div></div>;
  return (
    <div className="page ap-page">
      <PageHead eyebrow={<a href={`/units/${encodeURIComponent(unit)}`} onClick={onLink}>{inv.data.display_name || unit}</a>} title="Applications"
        sentence={t.say("What runs where: each application of this {unit} against the {environments} it was {deploy:did} to.")} />
      {list.length === 0 ? (
        <Sheet><EmptyState title="No applications launched yet" action={<LinkButton href={`/units/${encodeURIComponent(unit)}`} icon="arrow">Back to the Project</LinkButton>}>
          {t.say("An application appears here once a pipeline of one of this {unit}'s Repositories has {deploy:did} it.")}
        </EmptyState></Sheet>
      ) : (
        <>
          <div className="ap-tools">
            <div className="pillbtns" role="group" aria-label="Filter">
              <button type="button" aria-pressed={filter === "all"} onClick={() => setFilter("all")}>All<span className="n">{list.length}</span></button>
              <button type="button" aria-pressed={filter === "unhealthy"} onClick={() => setFilter("unhealthy")}>Not healthy<span className="n">{unhealthy}</span></button>
              <button type="button" aria-pressed={filter === "drifted"} onClick={() => setFilter("drifted")}>Drifted<span className="n">{drifted}</span></button>
            </div>
            <label>Runtime
              <select value={runtime} onChange={(e) => setRuntime(e.target.value as "all" | "kubernetes")}>
                <option value="all">All runtimes</option><option value="kubernetes">Kubernetes</option>
              </select>
            </label>
            <label><SpanHidden>Search applications</SpanHidden>
              <input type="search" placeholder="Search applications" value={q} onChange={(e) => setQ(e.target.value)} />
            </label>
          </div>
          <Sheet>
            {/* A table wider than the page scrolls, and a keyboard reaches it only when the region takes focus. */}
            {/* eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex */}
            <div role="region" aria-label="Applications by environment" tabIndex={0} style={{ overflowX: "auto" }}>
              <table className="ap-matrix" data-testid="applications">
                <thead><tr><th scope="col">Application</th>{envs.map((e) => <th scope="col" key={e}>{e}</th>)}<th scope="col"><SpanHidden>Open</SpanHidden></th></tr></thead>
                <tbody>
                  {shown.map((a) => <Row key={a.key} unit={unit} a={a} envs={envs} />)}
                  {shown.length === 0 && <tr><td colSpan={envs.length + 2} className="faint">Nothing matches.</td></tr>}
                </tbody>
              </table>
            </div>
          </Sheet>
          <p className="faint small">{t.say("“Drifted” means the cluster no longer matches Git. “Not healthy” means a degraded or missing object, or a failed {deploy:did}.")}</p>
        </>
      )}
    </div>
  );
}

function Row({ unit, a, envs }: { unit: string; a: Application; envs: string[] }) {
  const first = a.cells.find((c) => c.unhealthy) ?? a.cells[0];
  return (
    <tr data-app={a.key}>
      <th scope="row">
        <div className="ap-name"><a href={applicationHref(unit, a.repo, a.service)} onClick={onLink}>{a.service}</a></div>
        <div className="ap-runtime-row"><RuntimeMark runtime={a.runtime} /> <span className="faint small">of {a.repo}</span></div>
      </th>
      {envs.map((e) => {
        const c = a.cells.find((x) => x.environment === e);
        return <td key={e}>{c ? <div className="ap-cell"><VersionMono v={c.version} /><CellPills cell={c} /></div> : <span className="faint">not {terms().say("{deploy:did}")}</span>}</td>;
      })}
      <td><LinkButton sm href={applicationHref(unit, a.repo, a.service, first?.environment)} icon="arrow">Open<SpanHidden> {a.service}</SpanHidden></LinkButton></td>
    </tr>
  );
}

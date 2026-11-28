import { useCallback, useEffect, useState } from "react";
import { ApiError } from "../../api";
import { Empty, ErrorBox } from "../../components/ui";
import { ago } from "../../format";
import { useLoad } from "../../guided/useLoad";
import { Button, LinkButton, PageHead, Sheet } from "../../kit/layout";
import { Chip } from "../../kit/Status";
import { onLink } from "../../router";
import { projectsApi, type Component, type ProjectInventory } from "../../projectsApi";
import { terms } from "../../terms";
import { useViewTitle } from "../../urlState";
import { ApplicationsCard } from "../apps/ApplicationsCard";
import { addFlightHref } from "../squadrons/shared";
import { AssignDialog } from "./AssignDialog";
import { AllowDialog, FactsDialog, RecordDialog } from "./FactsDialog";
import { ChangesCard, ClearancesCard, EvidenceCard, FlightsCard, IncidentsCard, LaunchesCard, MetricsCard, PipelinesCard, RepositoriesCard } from "./cards";
import { HEALTH_WORD, noteVisit, projectHref, projectSettingsHref } from "./shared";
import "../../projects.css";

type Dialogs = "" | "assign" | "facts" | "change" | "incident";

/** One Project, an application service: its facts, what it launches where, what is in the air, what waits, its
 * repositories and pipelines, changes, incidents, evidence and delivery measures, each as a card. */
export function ProjectInventoryPage({ name }: { name: string }) {
  const fn = useCallback(() => projectsApi.show(name), [name]);
  const { data, error, reload } = useLoad<ProjectInventory>(fn, 20000);
  const [dialog, setDialog] = useState<Dialogs>("");
  const [allow, setAllow] = useState<Component | null>(null);
  const [problem, setProblem] = useState<unknown>(null);
  const t = terms();
  useViewTitle("");
  useEffect(() => { noteVisit(name); }, [name]);

  if (error && !data) {
    if (error instanceof ApiError && error.status === 404) return <div className="page pj-page"><Empty title={t.say("There is no {unit} called " + name)}><a href="/units" onClick={onLink}>{t.say("See every {unit}")}</a>.</Empty></div>;
    return <div className="page pj-page"><ErrorBox error={error} /></div>;
  }
  if (!data) return <div className="page"><div className="loading">Loading…</div></div>;

  const s = data.service;
  const cmdb = data.connection.provider !== "builtin" && data.connection.provider !== "";
  const health = (data.flights ?? []).some((f) => f.last === "failed") ? "failing" : (data.flights ?? []).some((f) => f.running > 0) ? "running" : (data.flights ?? []).length ? "healthy" : "none";
  const done = () => { setDialog(""); setAllow(null); reload(); };
  async function closeIncident(id: string) { try { await projectsApi.closeIncident(id); reload(); } catch (e) { setProblem(e); } }

  return (
    <div className="page pj-page">
      <PageHead eyebrow={t.say("{Units}")} title={data.display_name || data.name}
        sentence={<>{HEALTH_WORD[health]}{s.pci_scope && <> <span className="pj-tag">PCI scope</span></>}</>}
        actions={<>
          {data.may_edit && <Button kind="pri" onClick={() => setDialog("assign")}>Assign repositories and pipelines</Button>}
          {data.may_edit && <Button onClick={() => setDialog("facts")}>Edit facts</Button>}
          <LinkButton href={projectSettingsHref(name)}>Settings</LinkButton>
        </>} />
      {problem != null && <ErrorBox error={problem} />}
      {!data.may_edit && data.why && <p className="sq-why">{data.why}</p>}
      <div className="pj-cards">
        <Sheet title="Service">
          <dl className="pj-facts">
            <dt>Owner (ATC)</dt><dd>{s.owner || <span className="faint">not set</span>}</dd>
            <dt>Support group</dt><dd>{s.support_group || <span className="faint">not set</span>}</dd>
            <dt>Business application</dt><dd>{s.business_application || <span className="faint">not set</span>}</dd>
            <dt>CMDB application service</dt>
            <dd>{s.cmdb_id ? <><span className="pj-mono">{s.cmdb_id}</span> <Chip>{s.source === "cmdb" ? data.connection.provider : s.source}</Chip>{cmdb && data.connection.last_synced_at ? <span className="faint"> synced {ago(data.connection.last_synced_at)}</span> : null}</> : <span className="faint">{cmdb ? "not bound to the CMDB" : "kept in Launchway's inventory"}</span>}</dd>
            <dt>Business unit</dt><dd>{s.organization || <span className="faint">not set</span>}</dd>
          </dl>
        </Sheet>
        <MetricsCard d={data.delivery} days={data.metrics_days} cf={data.change_failure} />
        <LaunchesCard data={data} onAllow={data.may_edit ? setAllow : undefined} />
        <ApplicationsCard unit={name} data={data} />
        <FlightsCard data={data} />
        <ClearancesCard data={data} />
        <RepositoriesCard data={data} project={name} onAssign={data.may_edit ? () => setDialog("assign") : undefined} addHref={data.may_manage ? addFlightHref(name) : undefined} />
        <PipelinesCard data={data} />
        <ChangesCard data={data} onRecord={data.may_edit ? () => setDialog("change") : undefined} />
        <IncidentsCard data={data} onRecord={data.may_edit ? () => setDialog("incident") : undefined} onClose={data.may_edit ? (i) => closeIncident(i.id) : undefined} />
        {data.may_edit && <EvidenceCard project={name} href={(f, to, fmt) => projectsApi.evidenceHref(name, f, to, fmt)} />}
      </div>
      {dialog === "assign" && <AssignDialog project={name} title={data.display_name || name} cmdbId={s.cmdb_id} onClose={() => setDialog("")} onDone={done} />}
      {dialog === "facts" && <FactsDialog project={name} service={s} mayManage={data.may_manage} onClose={() => setDialog("")} onDone={done} />}
      {(dialog === "change" || dialog === "incident") && <RecordDialog kind={dialog} project={name} cmdb={cmdb} changes={data.changes ?? []} onClose={() => setDialog("")} onDone={done} />}
      {allow && <AllowDialog component={allow} environments={data.environments ?? []} onClose={() => setAllow(null)} onDone={done} />}
      <p className="faint small"><a href={projectHref(name) + "/insights"} onClick={onLink}>Insights</a> · <a href={projectSettingsHref(name)} onClick={onLink}>People, shared settings and Operations</a></p>
    </div>
  );
}

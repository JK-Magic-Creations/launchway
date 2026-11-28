import { useCallback, useMemo } from "react";
import { accessApi } from "../../accessApi";
import { EntityLink } from "../../components/EntityLink";
import { ErrorBox } from "../../components/ui";
import { PageTabs, useTab } from "../../components/PageTabs";
import { useInstallation } from "../../guided/facts";
import { useLoad } from "../../guided/useLoad";
import { EmptyState, LinkButton, PageHead, Sheet } from "../../kit/layout";
import { launchApi } from "../../launchApi";
import { useUrlState as useLaunchUrl } from "../../launch/useUrlState";
import { useCrumbLabel } from "../../nav/crumbs";
import { useNow } from "../../live";
import { onLink } from "../../router";
import { terms } from "../../terms";
import { useUrlState } from "../../urlState";
import { ago, shortSha } from "../../format";
import { DivLoading } from "../../kit/bits";
import "../../apps.css";
import type { AppCtx } from "./ctx";
import { ConfigTab, SecretsTab, TogglesTab } from "./DataTabs";
import { AppConfigTab } from "./ConfigurationTab";
import { AccessPane, HistoryPane } from "./HistoryAccess";
import { applicationsHref, applicationsOf, isProduction } from "./model";
import { CellPills, RuntimeMark, VersionMono } from "./parts";
import { ResourcesTab } from "./ResourcesTab";
import { EventsPane, LogsPane, MetricsPane } from "./RuntimeTabs";

const TABS = [
  { id: "resources", label: "Resources" }, { id: "logs", label: "Logs" }, { id: "events", label: "Events" }, { id: "toggles", label: "Feature toggles" },
  { id: "secrets", label: "Secrets" }, { id: "configuration", label: "Configuration" }, { id: "history", label: "History and rollback" },
  { id: "metrics", label: "Metrics" }, { id: "access", label: "Access" },
];
const TAB_IDS = TABS.map((t) => t.id);

/** What is read from the pods of a launch: what the person may do with them, and the live tree of the objects. */
function useWorkload(run: string, dep: string) {
  const accessFn = useCallback(() => (run ? accessApi.view(run, dep) : Promise.reject(new Error("no launch"))), [run, dep]);
  const treeFn = useCallback(() => (run ? launchApi.tree(run, dep, true) : Promise.reject(new Error("no launch"))), [run, dep]);
  return { access: useLoad(accessFn, 60000), tree: useLoad(treeFn, 8000) };
}

/** One application of a Project: an environment picker, what is launched there and by which Flight, and the tabs that look into it and work on it. */
export function ApplicationPage({ unit, repo, service }: { unit: string; repo: string; service: string }) {
  const inst = useInstallation();
  const now = useNow(1000);
  useCrumbLabel(service);
  const app = useMemo(() => applicationsOf(inst.environments, inst.applications, new Set([repo])).find((a) => a.service === service), [inst.environments, inst.applications, repo, service]);
  const names = useMemo(() => (app?.cells ?? []).map((c) => c.environment), [app]);
  const [envParam, setEnv] = useUrlState<string>("env", "");
  const env = names.includes(envParam) ? envParam : (app?.cells.find((c) => c.unhealthy) ?? app?.cells[0])?.environment ?? "";
  const cell = app?.cells.find((c) => c.environment === env);
  const [tab, setTab] = useTab(TAB_IDS, "resources");
  const [, setLog] = useLaunchUrl(["src"] as const);
  const d = cell?.unit.last;
  const run = d?.run_id ?? "", dep = d?.id ?? "";
  const { access, tree } = useWorkload(run, dep);

  if (!inst.loaded) return <div className="page"><DivLoading>Loading…</DivLoading></div>;
  if (!app || !cell) {
    return (
      <div className="page ap-page">
        <PageHead eyebrow={<a href={applicationsHref(unit)} onClick={onLink}>Applications</a>} title={service} />
        <Sheet><EmptyState title="This application has not been launched" action={<LinkButton href={applicationsHref(unit)} icon="arrow">See the applications</LinkButton>}>
          {terms().say("Nothing of ")}{repo} named {service} has been {terms().say("{deploy:did}")} to an {terms().say("{environment}")}. It appears here after its first launch.
        </EmptyState></Sheet>
      </div>
    );
  }
  const ctx: AppCtx = {
    unit, repo, service, environment: env, cell, d, run, dep, access, tree, now, envNames: names, cells: app.cells,
    readLogs: (src) => { setTab("logs"); setLog({ src }); },
  };
  const prod = isProduction(env, cell.protected);
  return (
    <div className="page ap-page">
      <PageHead
        eyebrow={<><a href={`/units/${encodeURIComponent(unit)}`} onClick={onLink}>{unit}</a> · <a href={applicationsHref(unit)} onClick={onLink}>Applications</a></>}
        title={service}
        sentence={<span className="ap-pills"><RuntimeMark runtime={app.runtime} /> <span className="faint">of {repo}</span></span>}
        actions={d ? <LinkButton href={`/runs/${d.run_id}/launch/${d.id}`} icon="arrow">The Launch</LinkButton> : undefined} />

      <div className="ap-env">
        <label><b>Environment</b>{" "}
          <select value={env} onChange={(e) => setEnv(e.target.value, "push")}>{names.map((n) => <option key={n} value={n}>{n}</option>)}</select>
        </label>
        {prod && <span className="ap-prod">production: stricter rules apply</span>}
        <CellPills cell={cell} />
      </div>

      <Sheet>
        <dl className="kvlist" data-testid="launched">
          <dt>Version</dt><dd><VersionMono v={cell.version} /></dd>
          {d && <><dt>{terms().say("Launched by")}</dt><dd><EntityLink kind="run" name={terms().say(`{Run} #${d.run_number}`)} id={d.run_id} /> <span className="faint small">({terms().say("a pipeline run")})</span></dd>
            <dt>Change</dt><dd>{d.commit ? <span className="mono">{shortSha(d.commit)}</span> : <span className="faint">not recorded</span>}{d.branch ? <> on <span className="mono">{d.branch}</span></> : null}</dd>
            <dt>When</dt><dd>{ago(d.deployed_at ?? d.opened_at, now)}</dd></>}
        </dl>
      </Sheet>

      {d == null ? <Sheet><p className="sh-b faint">Nothing has been launched to {env} yet.</p></Sheet> : (
        <>
          <PageTabs tabs={TABS} current={tab} onChange={setTab} label={`Views of ${service} in ${env}`} />
          <div role="tabpanel" id={`pagepanel-${tab}`} aria-labelledby={`pagetab-${tab}`}>
            {tab === "resources" && <ResourcesTab ctx={ctx} />}
            {tab === "logs" && <LogsPane ctx={ctx} />}
            {tab === "events" && <EventsPane ctx={ctx} />}
            {tab === "toggles" && <TogglesTab ctx={ctx} />}
            {tab === "secrets" && <SecretsTab ctx={ctx} />}
            {tab === "configuration" && <><AppConfigTab ctx={ctx} /><ConfigTab ctx={ctx} /></>}
            {tab === "history" && <HistoryPane ctx={ctx} />}
            {tab === "metrics" && <MetricsPane ctx={ctx} />}
            {tab === "access" && <AccessPane ctx={ctx} />}
          </div>
          {access.error != null && !access.data && tab === "resources" && <ErrorBox error={access.error} />}
        </>
      )}
    </div>
  );
}


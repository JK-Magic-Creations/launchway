import { useCallback, useState } from "react";
import { ErrorBox } from "../../components/ui";
import { useLoad } from "../../guided/useLoad";
import { ago } from "../../format";
import { Button, EmptyState, PageHead, Sheet } from "../../kit/layout";
import { Chip } from "../../kit/Status";
import { Tabs } from "../../kit/Tabs";
import { DivLoading, DivPage } from "../../kit/bits";
import { onLink } from "../../router";
import { oneOf, useUrlState } from "../../urlState";
import { changesApi, type IncidentRecord } from "../../changesApi";
import { Timeline, when, words } from "./shared";
import "../../projects.css";

const TABS = ["open", "drafts", "all"] as const;
type Tab = (typeof TABS)[number];

/** Incidents: what went wrong, opened by a failed check or declared by a person. */
export function IncidentsPage() {
  const [tab, setTab] = useUrlState("tab", "open" as Tab, oneOf<Tab>(...TABS));
  const fn = useCallback((bg: boolean) => changesApi.incidents({ open: tab === "open", drafts: tab === "drafts", limit: 200 }, bg), [tab]);
  const { data, error } = useLoad(fn, 30000);
  return (
    <DivPage>
      <div className="page pj-page">
        <PageHead eyebrow="Incidents" title="Incidents" sentence="What went wrong, and which change probably caused it." />
        <Tabs label="Incident views" on={tab} onChange={(v) => setTab(v as Tab)} tabs={[{ id: "open", label: "Open" }, { id: "drafts", label: "Drafts" }, { id: "all", label: "All" }]} />
        <div role="tabpanel" aria-labelledby={`tab-${tab}`}>
          {error && !data ? <ErrorBox error={error} /> : !data ? <DivLoading>Loading…</DivLoading> : data.length === 0
            ? <Sheet><EmptyState title="No incidents">An incident opens when a verification of a Launch fails, or when a person declares one.</EmptyState></Sheet>
            : <Sheet pad={false}><ul className="rowlist pj-rows">{data.map((n: IncidentRecord) => (
              <li key={n.id} className="pj-row" data-incident={n.id}>
                <div className="main"><div className="nm"><a href={`/incidents/${n.id}`} onClick={onLink}>{n.title}</a></div><div className="sb">{n.repository}{n.environment ? ` · ${n.environment}` : ""}</div></div>
                <div className="cell sq-chips">{n.severity && <Chip tone="warn">{n.severity}</Chip>}{n.draft && <Chip>draft</Chip>}<Chip tone={n.state === "resolved" ? "ok" : "bad"}>{n.state}</Chip></div>
                <div className="cell faint" title={when(n.opened_at)}>{ago(n.opened_at)}</div>
              </li>))}</ul></Sheet>}
        </div>
      </div>
    </DivPage>
  );
}

/** One incident: the likely cause with a one-tap confirm, a rollback offered and never started by itself, and the timeline. */
export function IncidentPage({ id }: { id: string }) {
  const fn = useCallback((bg: boolean) => changesApi.incident(id, bg), [id]);
  const { data, error, reload } = useLoad(fn, 15000);
  const [err, setErr] = useState<unknown>(null);
  const [sure, setSure] = useState(false);
  if (error && !data) return <DivPage><ErrorBox error={error} /></DivPage>;
  if (!data) return <DivPage><DivLoading>Loading…</DivLoading></DivPage>;
  const n = data.incident;
  const act = (a: "confirm" | "mitigate" | "resolve" | "rollback" | "link", body = {}) => changesApi.incidentAct(id, a, body).then(() => { setErr(null); setSure(false); reload(); }).catch(setErr);
  const r = data.rollback;
  return (
    <div className="page pj-page" data-incident={n.id}>
      <PageHead eyebrow="Incident" title={n.title} sentence={n.detail || undefined} badge={<Chip tone={n.state === "resolved" ? "ok" : "bad"}>{n.state}</Chip>}
        actions={<>
          {n.draft && <Button onClick={() => act("confirm")}>Confirm it is real</Button>}
          {n.state === "open" && <Button onClick={() => act("mitigate")}>Mitigated</Button>}
          {n.state !== "resolved" && <Button kind="pri" onClick={() => act("resolve")}>Resolve</Button>}
        </>} />
      {err ? <ErrorBox error={err} /> : null}
      {n.draft && <p className="sub" role="status">This is a draft: a failed check opened it. Confirm it, or it becomes real when a second signal agrees.</p>}
      <Sheet title="Likely cause">
        {data.causes.length === 0 ? <p className="faint">No change launched there in the last week.</p> : (
          <ul className="rowlist" aria-label="Likely cause">{data.causes.map((c) => (
            <li key={c.change_id} className="pj-row"><div className="main"><div className="nm"><a href={`/changes/${c.change_id}`} onClick={onLink}>{c.change_id}</a> {c.strong && c.state !== "confirmed" && <Chip tone="warn">likely cause</Chip>}</div><div className="sb">{c.reason}</div></div>
              <div className="cell">{c.state === "confirmed" ? <Chip tone="ok">confirmed{c.decided_by ? ` by ${c.decided_by}` : ""}</Chip> : n.state !== "resolved" ? <Button sm onClick={() => act("link", { change: c.change_id })}>Confirm as the cause</Button> : <span className="faint">score {c.score}</span>}</div></li>))}</ul>)}
      </Sheet>
      {n.state !== "resolved" && r && (
        <Sheet title="Roll back">
          {r.available ? <>
            <p>Back from <b>{r.from_version}</b> to <b>{r.to_version}</b> in {r.environment}. {r.risk}</p>
            <p>{sure ? <><Button kind="pri" onClick={() => act("rollback")}>Roll back to {r.to_version}</Button> <Button onClick={() => setSure(false)}>Not now</Button></> : <Button onClick={() => setSure(true)}>Roll back…</Button>}</p>
            <p className="faint">Nothing is rolled back unless you ask.</p></> : <p className="faint">{r.why}</p>}
        </Sheet>
      )}
      <Sheet title="Facts">
        <p>Opened {when(n.opened_at)} ({words(n.source)}){n.resolved_at ? `, resolved ${when(n.resolved_at)}` : ""}{data.minutes_to_restore !== undefined ? `. Time to restore: ${Math.round(data.minutes_to_restore)} minutes.` : "."}</p>
      </Sheet>
      <Sheet title="Timeline"><Timeline events={data.events} /></Sheet>
    </div>
  );
}

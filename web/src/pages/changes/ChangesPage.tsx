import { useCallback } from "react";
import { ErrorBox } from "../../components/ui";
import { useLoad } from "../../guided/useLoad";
import { ago } from "../../format";
import { EmptyState, PageHead, Sheet } from "../../kit/layout";
import { Chip } from "../../kit/Status";
import { DivLoading, DivPage } from "../../kit/bits";
import { onLink } from "../../router";
import { str, useUrlState } from "../../urlState";
import { changesApi, type Calendar, type ChangeRecord } from "../../changesApi";
import { RiskChip, StateChip, when, words } from "./shared";
import "../../projects.css";

const STATES = ["", "awaiting_clearance", "awaiting_cab", "scheduled", "implementing", "watching", "closed_success", "closed_failed", "closed_rolled_back", "cancelled"];

const Row = ({ c }: { c: ChangeRecord }) => (
  <li className="pj-row" data-change={c.id}>
    <div className="main">
      <div className="nm"><a href={`/changes/${c.id}`} onClick={onLink}>{c.summary || c.id}</a></div>
      <div className="sb">{c.why || c.starter || ""}</div>
    </div>
    <div className="cell">{c.environment || "a link"}<div className="sb">{c.repository}</div></div>
    <div className="cell sq-chips"><StateChip state={c.state} /><RiskChip c={c} />{c.type === "emergency" && <Chip tone="bad">emergency</Chip>}</div>
    <div className="cell faint" title={when(c.created_at)}>{ago(c.created_at)}</div>
  </li>
);

function List() {
  const [state, setState] = useUrlState("state", "", str);
  const [project] = useUrlState("project", "", str);
  const fn = useCallback((bg: boolean) => changesApi.list({ state, project, limit: 200 }, bg), [state, project]);
  const { data, error } = useLoad(fn, 30000);
  if (error && !data) return <ErrorBox error={error} />;
  if (!data) return <DivLoading>Loading…</DivLoading>;
  return (
    <>
      <div className="pj-tools"><label>State
        <select value={state} onChange={(e) => setState(e.target.value)}>{STATES.map((s) => <option key={s} value={s}>{s ? words(s) : "all"}</option>)}</select>
      </label></div>
      {data.length === 0 ? <Sheet><EmptyState title="No changes">A change is made for every Launch to an Environment that asks for one.</EmptyState></Sheet>
        : <Sheet pad={false}><ul className="rowlist pj-rows">{data.map((c) => <Row key={c.id} c={c} />)}</ul></Sheet>}
    </>
  );
}

function days(cal: Calendar): [string, ChangeRecord[]][] {
  const by = new Map<string, ChangeRecord[]>();
  for (const c of cal.changes) { const d = new Date(c.created_at).toISOString().slice(0, 10); by.set(d, [...(by.get(d) ?? []), c]); }
  return [...by.entries()].sort((a, b) => (a[0] < b[0] ? 1 : -1));
}

function CalendarView() {
  const fn = useCallback((bg: boolean) => changesApi.calendar({}, bg), []);
  const { data, error } = useLoad(fn, 30000);
  if (error && !data) return <ErrorBox error={error} />;
  if (!data) return <DivLoading>Loading…</DivLoading>;
  return (
    <>
      <Sheet title="Environments">
        <ul className="rowlist" aria-label="Environments">
          {data.environments.map((e) => (
            <li key={e.name} className="pj-row" data-environment={e.name}>
              <div className="main"><div className="nm">{e.name}</div><div className="sb">{e.tier}, change {e.change}{e.window ? ` · open ${e.window.words}` : ""}</div></div>
              <div className="cell">{e.hold ? <Chip tone="warn">held now: {e.hold.why}</Chip> : <Chip tone="ok">open</Chip>}</div>
            </li>
          ))}
          {data.environments.length === 0 && <li className="faint">No Environment is configured.</li>}
        </ul>
      </Sheet>
      {data.freezes.length > 0 && (
        <Sheet title="Freezes">
          <ul className="rowlist" aria-label="Freezes">
            {data.freezes.map((f) => <li key={f.id} className="pj-row"><div className="main"><div className="nm">{f.reason}</div><div className="sb">{f.environment || "every Environment"} · {when(f.starts_at)} to {when(f.ends_at)}</div></div></li>)}
          </ul>
        </Sheet>
      )}
      {days(data).length === 0 ? <Sheet><EmptyState title="No changes in this span">The calendar shows the last week and the next 30 days.</EmptyState></Sheet>
        : days(data).map(([day, list]) => <Sheet key={day} title={day}><ul className="rowlist pj-rows">{list.map((c) => <Row key={c.id} c={c} />)}</ul></Sheet>)}
    </>
  );
}

/** Change records and the change calendar: every Launch to an Environment that asks for one makes a record; the calendar draws them by day. */
export function ChangesPage({ view }: { view: "calendar" | "records" }) {
  return (
    <DivPage>
      <div className="page pj-page">
        <PageHead eyebrow="Changes" title={view === "calendar" ? "Change calendar" : "Change records"} sentence="What was launched, why, who made it and cleared it, and how it went." />
        {view === "calendar" ? <CalendarView /> : <List />}
      </div>
    </DivPage>
  );
}

import { useState, type ReactNode } from "react";
import { ago } from "../../format";
import { Button, Sheet } from "../../kit/layout";
import { Chip } from "../../kit/Status";
import { onLink } from "../../router";
import type { ChangeLink, Component, Delivery, ChangeFailure, Incident, ProjectInventory } from "../../projectsApi";
import { terms } from "../../terms";

const hours = (s: number) => (s <= 0 ? "n/a" : s < 3600 ? `${Math.round(s / 60)}m` : `${Math.round(s / 3600)}h`);

/** What is launched where: a row for each component, a column for each environment. A cell a component may not launch to says so. */
export function LaunchesCard({ data, onAllow }: { data: ProjectInventory; onAllow?: (c: Component) => void }) {
  const t = terms();
  const rows = data.components.filter((c) => c.kind !== "image");
  const envs = data.environments ?? [];
  return (
    <Sheet title={`Launches by ${t.lower("environment")}`} className="pj-wide">
      {rows.length === 0 || envs.length === 0 ? <p className="sh-b faint">{rows.length === 0 ? "No components yet." : t.say("No {environments} are set up yet, so nothing has launched.")}</p> : (
        // A table wider than the card scrolls, and a keyboard reaches it only when the region takes focus.
        // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
        <div role="region" aria-label={`Launches by ${t.lower("environment")}`} tabIndex={0} style={{ overflowX: "auto" }}>
          <table className="pj-matrix">
            <thead><tr><th scope="col">Component</th>{envs.map((e) => <th scope="col" key={e}>{e}</th>)}{onAllow && <th scope="col"><span className="visually-hidden">Where it may launch</span></th>}</tr></thead>
            <tbody>
              {rows.map((c) => (
                <tr key={c.id}>
                  <th scope="row">{c.name}{c.projects.length > 1 && <span className="faint"> shared</span>}</th>
                  {envs.map((e) => {
                    const cell = data.launches?.[c.id]?.[e];
                    if (cell && !cell.allowed) return <td key={e} className="pj-notallowed" title="This component may not launch to that place (allowed-to-launch rule)">not allowed</td>;
                    return <td key={e}>{cell?.version ? <span className="pj-mono">{cell.version}</span> : <span className="faint">—</span>}</td>;
                  })}
                  {onAllow && <td><Button sm onClick={() => onAllow(c)}>Where it may launch</Button></td>}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="sh-b faint small">“Not allowed” means the component has an allowed-to-launch rule that leaves that place out. A component with no rule may launch anywhere.</p>
    </Sheet>
  );
}

function Count({ n }: { n: number }) { return <span className="faint">{n}</span>; }
function ListCard({ title, count, action, empty, children }: { title: string; count: number; action?: ReactNode; empty: string; children: ReactNode }) {
  return (
    <Sheet title={<>{title} <Count n={count} /></>} actions={action}>
      {count === 0 ? <p className="sh-b faint">{empty}</p> : <ul className="pj-list">{children}</ul>}
    </Sheet>
  );
}

export function FlightsCard({ data }: { data: ProjectInventory }) {
  const t = terms();
  const air = (data.flights ?? []).filter((f) => f.running > 0 || f.last === "running" || f.last === "queued");
  return (
    <ListCard title={`${t.pluralLower("run")} in the air`.replace(/^./, (c) => c.toUpperCase())} count={air.length} empty="Nothing is running.">
      {air.map((f) => <li key={f.name}><a href={f.last_id ? `/runs/${f.last_id}` : `/projects/${encodeURIComponent(f.name)}/pipeline`} onClick={onLink}>{f.name}{f.last_number ? ` #${f.last_number}` : ""}</a><Chip tone="run">{f.running > 0 ? `${f.running} running` : f.last}</Chip></li>)}
    </ListCard>
  );
}

export function ClearancesCard({ data }: { data: ProjectInventory }) {
  const c = data.clearances ?? [];
  return (
    <ListCard title={terms().say("{Clearances}")} count={c.length} empty="Nothing waits for a decision.">
      {c.map((i) => <li key={i.key}><a href={i.href} onClick={onLink}>{i.title}</a><Chip tone={i.tone}>{i.do}</Chip></li>)}
    </ListCard>
  );
}

export function RepositoriesCard({ data, project, onAssign, addHref }: { data: ProjectInventory; project: string; onAssign?: () => void; addHref?: string }) {
  const repos = data.components.filter((c) => c.kind === "repository");
  return (
    <ListCard title="Repositories" count={repos.length} empty="No repositories are under this one yet."
      action={<>{addHref && <a className="btn btn-sm" href={addHref} onClick={onLink}>Add one</a>}{onAssign && <Button sm onClick={onAssign}>Assign</Button>}</>}>
      {repos.map((c) => (
        <li key={c.id}>
          <span><a href={`/projects/${encodeURIComponent(c.flight || c.name)}/pipeline`} onClick={onLink}>{c.name}</a>{" "}
            <Chip>{c.home_project === project ? "home" : c.home_project ? `shared with ${c.home_project}` : "shared"}</Chip></span>
          <span className="pj-mono">{c.cmdb_id ? `CI ${c.cmdb_id}` : "no CMDB id"}</span>
        </li>
      ))}
    </ListCard>
  );
}

export function PipelinesCard({ data }: { data: ProjectInventory }) {
  const ps = data.components.filter((c) => c.kind === "pipeline");
  return (
    <ListCard title="Pipelines" count={ps.length} empty="No pipelines yet.">
      {ps.map((c) => <li key={c.id}><a href={`/projects/${encodeURIComponent(c.flight || c.name)}/pipeline`} onClick={onLink}>{c.name}</a>{c.home_project && c.home_project !== data.name && <span className="faint">assigned from {c.home_project}</span>}</li>)}
    </ListCard>
  );
}

function rate(f: ChangeFailure): ReactNode { return f.available ? `${Math.round(f.rate * 100)}% of ${f.changes} linked changes` : "no linked changes yet"; }

export function ChangesCard({ data, onRecord }: { data: ProjectInventory; onRecord?: () => void }) {
  const ch: ChangeLink[] = data.changes ?? [];
  return (
    <ListCard title="Changes" count={ch.length} empty="No change records are tied to this yet." action={onRecord && <Button sm onClick={onRecord}>Record a change</Button>}>
      {ch.slice(0, 8).map((c) => <li key={c.id}><span><b className="pj-mono">{c.external_id || c.id}</b> {c.summary}</span><span className="faint">{c.state || c.source}{c.approval_note ? ` · approval noted: ${c.approval_note} (not checked)` : ""} · {ago(c.created_at)}</span></li>)}
      <li><span>Change failure rate</span><span>{rate(data.change_failure)}</span></li>
    </ListCard>
  );
}

export function IncidentsCard({ data, onRecord, onClose }: { data: ProjectInventory; onRecord?: () => void; onClose?: (i: Incident) => void }) {
  const inc = data.incidents ?? [];
  return (
    <ListCard title="Incidents" count={inc.length} empty="No incidents are tied to this." action={onRecord && <Button sm onClick={onRecord}>Record an incident</Button>}>
      {inc.slice(0, 8).map((i) => (
        <li key={i.id}>
          <span>{i.severity && <Chip tone="warn">{i.severity}</Chip>} {i.draft && <Chip>draft</Chip>} <b className="pj-mono">{i.external_id || i.id}</b> {i.title}{i.caused_by && <span className="faint"> · likely caused by {i.caused_by}</span>}</span>
          <span>{i.state !== "resolved" && onClose ? <Button sm onClick={() => onClose(i)}>Close</Button> : <Chip tone="ok">{i.state}</Chip>}</span>
        </li>
      ))}
    </ListCard>
  );
}

export function EvidenceCard({ project, href }: { project: string; href: (from: string, to: string, format: "zip" | "ndjson") => string }) {
  const today = new Date();
  const ago90 = new Date(today.getTime() - 90 * 86400000);
  const day = (d: Date) => d.toISOString().slice(0, 10);
  const [from, setFrom] = useState(day(ago90));
  const [to, setTo] = useState(day(today));
  return (
    <Sheet title="Audit evidence">
      <div className="pj-form">
        <p className="sub">{terms().say("One pack for an audit period: the inventory, {deploys} with their {clearances}, changes, incidents, dev access, the {logbook} entries and the result of checking the {logbook}'s hash chain. A manifest holds a hash of every file.")}</p>
        <div className="pj-tools">
          <label>From<input type="date" value={from} onChange={(e) => setFrom(e.target.value)} /></label>
          <label>To<input type="date" value={to} onChange={(e) => setTo(e.target.value)} /></label>
        </div>
        <div className="sq-actions">
          <a className="btn btn-primary" href={href(from, to, "zip")} download aria-label={`Export evidence pack of ${project} as a zip`}>Export evidence pack</a>
          <a className="btn" href={href(from, to, "ndjson")} download>As lines (NDJSON)</a>
        </div>
      </div>
    </Sheet>
  );
}

export function MetricsCard({ d, days, cf }: { d: Delivery | null; days: number; cf: ChangeFailure }) {
  return (
    <Sheet title="Delivery metrics">
      {!d || d.launches === 0 ? <p className="sh-b faint">No Launches in the last {days} days.</p> : (
        <dl className="pj-facts">
          <dt>Launches a week</dt><dd>{d.frequency_per_week.toFixed(1)}</dd>
          <dt>Lead time</dt><dd>{hours(d.lead_time_median_s)}</dd>
          <dt>Change failure rate</dt><dd>{cf.available ? `${Math.round(cf.rate * 100)}% (linked changes)` : `${Math.round(d.change_failure_rate * 100)}% (Launches that failed)`}</dd>
          <dt>Time to restore</dt><dd>{hours(d.time_to_restore_median_s)}</dd>
        </dl>
      )}
      <p className="sh-b faint small">The last {days} days of this Project's repositories.</p>
    </Sheet>
  );
}

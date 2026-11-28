import { Button, PageHead, Sheet } from "../kit/layout";
import { Chip } from "../kit/Status";
import { historyAdminApi, type AuditCheck, type HistoryPolicy } from "../historyApi";
import { useCallback, useEffect, useState } from "react";
import { api, type AuditEntry, type AuditQuery } from "../api";
import { clock } from "../format";
import { useMe } from "../auth";
import { Empty, ErrorBox, Link, Mono } from "../components/ui";
import { terms } from "../terms";
import { BtnPrimary, DivLoading, DivPage, LabelField, SpanFaint } from "../kit/bits";

const ACTIONS = [
  "auth.sign_in", "auth.sign_out", "run.start", "run.cancel", "run.resume",
  "approval.approve", "approval.reject", "token.create", "token.revoke",
];

interface Filters { user: string; project: string; action: string; from: string; to: string }
const EMPTY: Filters = { user: "", project: "", action: "", from: "", to: "" };

function toQuery(f: Filters): AuditQuery {
  // Dates are local days; "to" includes the whole day.
  const day = (s: string) => (s ? new Date(s + "T00:00:00").getTime() : undefined);
  const to = day(f.to);
  return { user: f.user.trim(), project: f.project.trim(), action: f.action, from: day(f.from), to: to && to + 86_400_000 };
}

/** Export the filtered range as NDJSON, check the hash chain and show its head, and the days entries are kept. */
function ChainPanel({ filters }: { filters: Filters }) {
  const [check, setCheck] = useState<AuditCheck | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [policy, setPolicy] = useState<HistoryPolicy | null>(null);
  const [days, setDays] = useState("");
  const [saved, setSaved] = useState("");
  useEffect(() => { historyAdminApi.policy().then((p) => { setPolicy(p); setDays(String(p.audit_days)); }, () => undefined); }, []);
  const verify = async () => {
    setBusy(true); setError(null);
    try { setCheck(await historyAdminApi.verifyAudit()); } catch (e) { setError(e); } finally { setBusy(false); }
  };
  const saveDays = async (e: React.FormEvent) => {
    e.preventDefault(); setError(null); setSaved("");
    try { setPolicy(await historyAdminApi.setPolicy({ audit_days: Number(days) })); setSaved("Saved."); } catch (err) { setError(err); }
  };
  const q = new URLSearchParams();
  if (filters.from) q.set("from", filters.from);
  if (filters.to) q.set("to", filters.to);
  return (
    <Sheet title="Export, chain and retention">
      <div className="sh-b">
        <ErrorBox error={error} />
        <p><a className="btn btn-sm" href={`/api/v1/audit/export?${q.toString()}`} download="audit.ndjson">Export as NDJSON</a>{" "}
          <span className="faint small">One entry per line, oldest first, each with its place in the chain{filters.from || filters.to ? ", for the dates chosen above" : ""}.</span></p>
        <p><Button onClick={verify} disabled={busy}>{busy ? "Checking…" : "Verify the chain"}</Button></p>
        {check && (
          <div role="status" className="card" data-chain={check.ok ? "ok" : "broken"}>
            <p><Chip tone={check.ok ? "ok" : "bad"}>{check.ok ? "The chain holds" : "The chain is broken"}</Chip>{" "}
              {check.entries.toLocaleString()} entries, {check.chained.toLocaleString()} chained{check.pending > 0 ? `, ${check.pending.toLocaleString()} not chained yet (written by an older server)` : ""}.</p>
            {check.head && <p>Head: entry {check.head.id}, <Mono>{check.head.hash}</Mono></p>}
            {check.break && <p><b>First break at entry {check.break.id}:</b> {check.break.reason}</p>}
          </div>
        )}
        {policy && (
          <form onSubmit={saveDays}>
            <LabelField><span>Keep entries for (days, 30 to 3650)</span><input inputMode="numeric" value={days} onChange={(e) => setDays(e.target.value)} /></LabelField>
            <BtnPrimary disabled={String(policy.audit_days) === days}>Save</BtnPrimary>
            {saved && <span role="status" className="faint"> {saved}</span>}
            <p className="faint small">{policy.pruning ? "Older entries are removed from the start of the trail; the chain still verifies." : "Pruning is off, so nothing is removed yet. Turn it on in History and archive."}</p>
          </form>
        )}
      </div>
    </Sheet>
  );
}

// AuditPage shows who did what, for admins.
export function AuditPage() {
  const me = useMe();
  const [draft, setDraft] = useState<Filters>(EMPTY);
  const [filters, setFilters] = useState<Filters>(EMPTY);
  const [entries, setEntries] = useState<AuditEntry[] | null>(null);
  const [next, setNext] = useState(0);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async (before: number) => {
    setBusy(true);
    try {
      const page = await api.audit({ ...toQuery(filters), before, limit: 100 });
      setEntries((prev) => (before && prev ? prev.concat(page.entries) : page.entries));
      setNext(page.next_before);
      setError(null);
    } catch (e) { setError(e); } finally { setBusy(false); }
  }, [filters]);

  useEffect(() => { if (me?.admin) load(0); }, [load, me?.admin]);

  if (!me?.admin) {
    return <DivPage><Empty title={`Only admins can see the ${terms().lower("logbook")}`} /></DivPage>;
  }
  const set = (k: keyof Filters) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setDraft({ ...draft, [k]: e.target.value });

  return (
    <div className="page page-wide">
      <PageHead eyebrow="Activity" title={<>{terms().label("logbook")}</>} sentence={<>Every change made through the API, and every sign-in and sign-out, newest first. Entries are never changed or removed by Launchway.</>} />
      <form className="card auditfilters" onSubmit={(e) => { e.preventDefault(); setFilters(draft); }}>
        <LabelField><span>User</span><input value={draft.user} onChange={set("user")} /></LabelField>
        <LabelField><span>{terms().say("{Project}")}</span><input value={draft.project} onChange={set("project")} /></LabelField>
        <LabelField><span>Action</span>
          <select value={draft.action} onChange={set("action")}>
            <option value="">Any</option>
            {ACTIONS.map((a) => <option key={a} value={a}>{a}</option>)}
          </select>
        </LabelField>
        <LabelField><span>From</span><input type="date" value={draft.from} onChange={set("from")} /></LabelField>
        <LabelField><span>To</span><input type="date" value={draft.to} onChange={set("to")} /></LabelField>
        <div className="auditfilters-actions">
          <BtnPrimary>Show</BtnPrimary>
          <button type="button" className="btn" onClick={() => { setDraft(EMPTY); setFilters(EMPTY); }}>Clear</button>
        </div>
      </form>
      <ChainPanel filters={filters} />
      <ErrorBox error={error} />
      {entries === null && !error && <DivLoading>Loading…</DivLoading>}
      {entries && entries.length === 0 && <Empty title="Nothing matches" />}
      {entries && entries.length > 0 && (
        <div className="card card-flush tablewrap">
          <table className="table audit">
            <thead><tr><th>Time</th><th>Who</th><th>Action</th><th>On</th><th>Detail</th></tr></thead>
            <tbody>
              {entries.map((a) => (
                <tr key={a.id}>
                  <td className="nowrap">{clock(a.at)}</td>
                  <td>{a.user || <SpanFaint>unknown</SpanFaint>}<div className="faint small mono" title="Address">{a.source}</div></td>
                  <td className="audit-action"><Mono>{a.action}</Mono><div><span className={`outcome outcome-${a.outcome}`}>{a.outcome}</span></div></td>
                  <td className="audit-on">
                    {a.project && <div>{a.project}</div>}
                    {a.target.startsWith("run_") ? <Link href={`/runs/${a.target.split("/")[0]}`}><Mono>{a.target}</Mono></Link> : a.target}
                  </td>
                  <td className="audit-detail">{a.detail}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {next > 0 && <button type="button" className="btn" disabled={busy} onClick={() => load(next)}>{busy ? "Loading…" : "Older entries"}</button>}
    </div>
  );
}

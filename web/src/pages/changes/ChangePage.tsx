import { useCallback, useState } from "react";
import { ErrorBox } from "../../components/ui";
import { useLoad } from "../../guided/useLoad";
import { Button, PageHead, Sheet } from "../../kit/layout";
import { Chip } from "../../kit/Status";
import { DivLoading, DivPage } from "../../kit/bits";
import { onLink } from "../../router";
import { terms } from "../../terms";
import { changesApi } from "../../changesApi";
import { RiskChip, StateChip, Timeline, when, words } from "./shared";
import "../../projects.css";

/** One change record: what, why, who, the risk and the reasons for it, the evidence, the Clearances, and how it went. */
export function ChangePage({ id }: { id: string }) {
  const fn = useCallback((bg: boolean) => changesApi.get(id, bg), [id]);
  const { data, error, reload } = useLoad(fn, 15000);
  const [comment, setComment] = useState("");
  const [err, setErr] = useState<unknown>(null);
  if (error && !data) return <DivPage><ErrorBox error={error} /></DivPage>;
  if (!data) return <DivPage><DivLoading>Loading…</DivLoading></DivPage>;
  const c = data.change;
  const waiting = c.state === "awaiting_clearance" || c.state === "awaiting_cab";
  const decide = (approve: boolean) => (approve ? changesApi.approve(id, comment) : changesApi.reject(id, comment)).then(() => { setErr(null); setComment(""); reload(); }).catch(setErr);
  const given = data.approvals.filter((a) => a.decision === "approve").length;
  return (
    <div className="page pj-page" data-change={c.id}>
      <PageHead eyebrow="Change" title={c.summary || c.id} sentence={c.why || undefined} badge={<StateChip state={c.state} />} />
      {err ? <ErrorBox error={err} /> : null}
      {waiting && (
        <Sheet title={terms().say("Waiting for a {clearance}")}>
          <p>{given} of {Math.max(c.needed ?? 1, 1)} given. {c.state === "awaiting_cab" ? "A high-risk change needs the board." : "Someone other than the people who made it must give it."}</p>
          <label className="field">Comment<input value={comment} onChange={(e) => setComment(e.target.value)} /></label>
          <p><Button kind="pri" onClick={() => decide(true)}>Approve</Button> <Button onClick={() => decide(false)}>Reject</Button></p>
        </Sheet>
      )}
      <Sheet title="What">
        <dl className="kv">
          <dt>Environment</dt><dd>{c.environment || "a link kept elsewhere"}{c.tier ? ` (${c.tier})` : ""}</dd>
          <dt>Repository</dt><dd>{c.repository}{c.project ? <> in <a href={`/units/${encodeURIComponent(c.project)}`} onClick={onLink}>{c.project}</a></> : null}</dd>
          <dt>Version</dt><dd>{c.version}{c.previous_version ? <span className="faint"> (was {c.previous_version})</span> : null}</dd>
          <dt>Commit</dt><dd className="pj-mono">{c.commit?.slice(0, 12)}{c.branch ? ` on ${c.branch}` : ""}</dd>
          <dt>Type</dt><dd>{c.type}{c.template ? ` (${c.template})` : ""}{c.emergency_reason ? `: ${c.emergency_reason}` : ""}</dd>
          <dt>Risk</dt><dd><RiskChip c={c} /></dd>
          {c.run_id && <><dt>Flight</dt><dd><a href={`/runs/${c.run_id}`} onClick={onLink}>#{c.run_number}</a></dd></>}
        </dl>
      </Sheet>
      {c.risk_reasons.length > 0 && (
        <Sheet title="Why this risk">
          <ul className="rowlist" aria-label="Risk reasons">{c.risk_reasons.map((r, i) => <li key={i} className="pj-row"><div className="main"><div className="nm">{r.rule}</div>{r.why && <div className="sb">{r.why}</div>}</div><div className="cell">{r.weight ? `+${r.weight}` : "warning"}</div></li>)}</ul>
        </Sheet>
      )}
      <Sheet title="Who">
        <p>Started by <b>{c.starter || "unknown"}</b>. Made by {c.authors.length ? c.authors.join(", ") : "unknown"}.</p>
        {(c.evidence.unmapped_authors?.length ?? 0) > 0 && <p><Chip tone="warn">not known as people</Chip> {c.evidence.unmapped_authors!.join(", ")}</p>}
        {data.approvals.length > 0 && <ul className="rowlist" aria-label={terms().say("{Clearances}")}>{data.approvals.map((a) => <li key={a.actor} className="pj-row"><div className="main"><div className="nm">{a.actor} {a.decision === "approve" ? "cleared it" : "refused it"}</div>{a.comment && <div className="sb">{a.comment}</div>}</div><div className="cell faint">{when(a.at)}</div></li>)}</ul>}
        {c.state === "closed_success" || c.approval_note ? <p className="faint">{c.approval_note}</p> : null}
        {data.needs_review && <p><Chip tone="warn">emergency: review due</Chip> Someone other than the author must review it.</p>}
        {c.reviewed_by && <p>Reviewed by {c.reviewed_by}.</p>}
      </Sheet>
      <Sheet title="Evidence">
        <p>{c.evidence.facts.known_range ? `${c.evidence.facts.files_changed} files changed.` : "The commits could not be read, so the files are not counted."} Tests: {c.evidence.facts.tests}.</p>
        {(c.evidence.steps?.length ?? 0) > 0 && <ul className="rowlist" aria-label="Steps">{c.evidence.steps!.map((s) => <li key={s.step} className="pj-row"><div className="main"><div className="nm">{s.step}</div>{s.detail && <div className="sb">{s.detail}</div>}</div><div className="cell">{s.status}</div></li>)}</ul>}
      </Sheet>
      {(c.back_out || c.result) && (
        <Sheet title="How it went">
          {c.result && <p>Result: <b>{words(c.result)}</b>{c.result_detail ? `. ${c.result_detail}` : ""}</p>}
          {c.back_out && <p className="faint">Back-out: {c.back_out}</p>}
        </Sheet>
      )}
      <Sheet title="Timeline"><Timeline events={data.events} /></Sheet>
    </div>
  );
}

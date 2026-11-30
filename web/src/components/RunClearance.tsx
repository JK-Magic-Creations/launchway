import "../styles/pipes.css";
import { useCallback, useEffect, useState } from "react";
import { api, type RunDetail, type StepView } from "../api";
import { v2bApi } from "../api/v2b";
import { progressText, whoMayDecide, type ApprovalProgress } from "../api/approvals";
import { approvalRefusal } from "../guided/decide";
import { useLoad } from "../guided/useLoad";
import { clock, duration } from "../format";
import { useMe } from "../auth";
import { terms } from "../terms";
import { ErrorBox } from "./ui";
import { seriousLabel, serious } from "./Security";
import { phaseLabel } from "./Deployment";

/** What a person deciding a Clearance wants in front of them, from what the Flight already holds: its tests, findings,
 * whether the image is signed and has an SBOM, and how the guarded Launch looks. */
function useEvidence(run: RunDetail, guard: string | undefined) {
  const fn = useCallback(async () => {
    const [images, arts] = await Promise.all([api.runImages(run.id, true).catch(() => null), api.runArtifacts(run.id, true).catch(() => null)]);
    const built = (images?.images ?? []).filter((i) => i.digest);
    return { signed: built.length ? built.every((i) => i.signed) : null, sbom: arts ? arts.artifacts.some((a) => a.kind === "sbom") : null };
  }, [run.id]);
  const ev = useLoad(fn).data;
  const dep = guard ? (run.deployments ?? []).find((d) => d.step === guard) : (run.deployments ?? []).find((d) => d.environment && d.verdict === "deployed");
  return { ev, dep };
}

/** The Clearance card of a Flight that waits for one: who may clear it, how many, when it expires, the evidence, and the
 * two answers (the same calls as the step's own panel). */
export function ClearanceCard({ run, step, now, mayDecide, onDecided }: { run: RunDetail; step: StepView; now: number; mayDecide: boolean; onDecided?: () => void }) {
  const me = useMe();
  const [comment, setComment] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [settings, setSettings] = useState<{ allow_self: boolean; sign_in: boolean } | null>(null);
  useEffect(() => { v2bApi.approvalSettings().then(setSettings, () => undefined); }, []);
  const { ev, dep } = useEvidence(run, step.deployment);
  const p = step as ApprovalProgress & StepView;
  const who = whoMayDecide(p);
  const needed = p.approvals_needed ?? 1;
  const refusal = approvalRefusal({ project: run.project, started_by: run.actor }, me, settings);
  // Who may clear it: the people and groups it names (anyone with the operator role if it names none), and not twice.
  const named = p.approvers;
  const listed = !named || (!named.users?.length && !named.groups?.length);
  const among = listed || !!me && ((named?.users ?? []).includes(me.user) || (named?.groups ?? []).some((g) => me.groups.includes(g)));
  const already = !!me && (p.approvals ?? []).some((a) => a.actor === me.user);
  const why = already ? "You have already given your approval; it needs someone else."
    : !among ? `Only ${who} may decide this, and you are not among them.` : refusal?.text ?? "";
  // The server refuses everyone outside the named approvers, and a second approval from the same person; Hold is still allowed to the latter.
  const blocked = already || !among;
  const decide = async (go: boolean) => {
    setBusy(true); setError(null);
    try { await (go ? api.approve : api.reject)(run.id, step.id, comment); setComment(""); onDecided?.(); } catch (e) { setError(e); } finally { setBusy(false); }
  };
  const t = run.tests;
  const f = run.findings;
  return (
    <section className="fl-clear" aria-label={terms().say("{Clearance}")}>
      <h2>{terms().say("{Clearance}")}: {step.message || step.id}</h2>
      <div className="faint small">
        {who ? `Only ${who} may clear it` : "Anyone with the operator role may clear it"}
        {needed > 1 ? ` · ${needed} approvals needed${progressText(p) ? ` (${progressText(p)})` : ""}` : ""}
        {settings && !settings.allow_self ? " · not the person who started the Flight" : ""}
        {step.deadline > now ? ` · expires in ${duration(step.deadline - now)} (${clock(step.deadline)})` : step.deadline ? " · expiring now" : ""}
      </div>
      <div className="ev" aria-label="Evidence">
        <span className={t ? "" : "no"}>{t ? `tests ${t.passed.toLocaleString()} passed · ${t.failed + t.errored} failed${t.flaky ? ` · ${t.flaky} flaky` : ""}` : "no test results"}</span>
        <span className={f ? "" : "no"}>{f ? (serious(f) ? seriousLabel(f) + " findings" : (run.could_not_run ?? 0) > 0 ? `no high findings in the scans that ran (${run.could_not_run} could not run)` : "0 high findings") : "no security results"}</span>
        <span className={ev?.signed ? "" : "no"}>{ev?.signed ? "image signed" : ev?.signed === false ? "image not signed" : "no image"}</span>
        <span className={ev?.sbom ? "" : "no"}>{ev?.sbom ? "SBOM" : "no SBOM"}</span>
        <span className={dep ? "" : "no"}>{dep ? `${dep.environment}: ${phaseLabel(dep.phase)}` : "no earlier Launch"}</span>
      </div>
      {!mayDecide && <p className="faint">{refusal?.text ?? `Only people with the operator role on ${run.project} can decide this.`}</p>}
      {mayDecide && blocked && <p className="faint" role="note">{why}</p>}
      {mayDecide && (
        <form onSubmit={(e) => e.preventDefault()}>
          <input disabled={!among} aria-label={`Comment (kept with the ${terms().lower("clearance")})`} placeholder={`Comment (kept with the ${terms().lower("clearance")})`} value={comment} maxLength={2000} onChange={(e) => setComment(e.target.value)} />
          <button type="button" className="btn btn-primary" disabled={busy || blocked || !!refusal} title={why || undefined} onClick={() => decide(true)}>Clear for launch</button>
          <button type="button" className="btn btn-danger-outline" disabled={busy || !among || (!!refusal && !refusal.mayReject)} title={!among ? why : undefined} onClick={() => decide(false)}>Hold</button>
        </form>
      )}
      {refusal && mayDecide && !blocked && <p className="faint small">{refusal.text}</p>}
      <ErrorBox error={error} />
    </section>
  );
}

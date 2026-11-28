import { useEffect, useState } from "react";
import { api, type DeploymentView, type Me } from "../../api";
import { rollbackPlanAction } from "./rollbackAction";
import { canOperate } from "../../auth";
import { RollbackControl } from "../../components/Rollback";
import { forgetHome } from "./data";
import { ErrorBox } from "../../components/ui";
import { Dialog } from "../../kit/Dialog";
import { Icon } from "../../kit/Icon";
import { terms } from "../../terms";
import { showToast } from "./toast";

// The one-click actions on the cards of Home. Each is the call the Flight's or the Launch's own page makes, so the same
// permission checks apply (the server refuses what it would refuse there); a button shows only to a person who has the
// right, and anything that stops or changes work asks first.

const PRODUCTION = /^(prod|production|live)\b/i;
/** Whether an environment is production by its name: the server's protected setting is the authority, this only asks twice sooner. */
export const looksLikeProduction = (env: string) => PRODUCTION.test(env);

function Confirm({ title, children, go, label, danger, onClose }: { title: string; children: React.ReactNode; go: () => Promise<void>; label: string; danger?: boolean; onClose: () => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  return (
    <Dialog label={title} onClose={onClose} className="hconfirm">
      <div className="sh-h"><h2>{title}</h2></div>
      <div className="hconfirm-b">
        {children}
        <ErrorBox error={error} />
        <div className="hconfirm-a">
          <button type="button" className="btn" onClick={onClose} data-autofocus>Not now</button>
          <button type="button" className={"btn " + (danger ? "btn-danger" : "btn-primary")} disabled={busy}
            onClick={() => { setBusy(true); setError(null); go().then(onClose, (e) => { setError(e); setBusy(false); }); }}>{busy ? "Working…" : label}</button>
        </div>
      </div>
    </Dialog>
  );
}

/** Cancel on a Flight that is in the air. */
export function CancelFlight({ id, project, number, me, onDone }: { id: string; project: string; number: number; me: Me; onDone?: () => void }) {
  const [ask, setAsk] = useState(false);
  if (!canOperate(me, project) && !me.admin) return null;
  const name = `${project} #${number}`;
  return (
    <>
      <button type="button" className="btn btn-sm btn-danger-outline" aria-label={`Cancel ${name}`} onClick={() => setAsk(true)}><Icon name="x" size="s" />Cancel</button>
      {ask && (
        <Confirm title={`Cancel ${name}?`} label="Cancel the Flight" danger onClose={() => setAsk(false)}
          go={async () => { await api.cancel(id); forgetHome(); showToast({ text: terms().say(`Cancel asked for ${name}. Steps that already finished stay finished.`), href: `/runs/${id}` }); onDone?.(); }}>
          <p>{terms().say(`The steps of this {run} that are running are told to stop, and the steps after them are skipped. It cannot be undone, but you can run it again from its page.`)}</p>
        </Confirm>
      )}
    </>
  );
}

/** Re-run failed steps on a Flight that failed: the server's plan says what would run and what is reused. */
export function RerunFailed({ id, project, number, me, onDone }: { id: string; project: string; number: number; me: Me; onDone?: () => void }) {
  const [ask, setAsk] = useState(false);
  const [plan, setPlan] = useState<{ run: string[]; reuse: string[] } | null | "no">(null);
  useEffect(() => {
    if (!ask) return;
    api.rerunPlan(id, { failed: true }).then((p) => setPlan({ run: p.run ?? [], reuse: p.reuse ?? [] }), () => setPlan("no"));
  }, [ask, id]);
  if (!canOperate(me, project) && !me.admin) return null;
  const name = `${project} #${number}`;
  return (
    <>
      <button type="button" className="btn btn-sm" aria-label={`Re-run the failed steps of ${name}`} onClick={() => { setPlan(null); setAsk(true); }}>Re-run failed steps</button>
      {ask && (
        <Confirm title={`Re-run the failed steps of ${name}?`} label="Re-run" onClose={() => setAsk(false)}
          go={async () => {
            const re = await api.rerun(id, { failed: true });
            forgetHome();
            showToast({ text: terms().say(`Started {run} #${re.number} of ${project}.`), href: `/runs/${re.id}`, undo: { label: "Undo", run: () => api.cancel(re.id) } });
            onDone?.();
          }}>
          {plan === "no" ? <p>The server says this cannot be re-run now. Open the {terms().say("{run}")} for the reason.</p> : plan === null ? <p>Working out what would run…</p> : (
            <>
              <p>A new {terms().say("{run}")} of {project} at the same commit. It runs <b>{plan.run.join(", ") || "the failed steps"}</b> again and reuses {plan.reuse.length} finished {plan.reuse.length === 1 ? "step" : "steps"}.</p>
              <p className="wmuted">Undo cancels the new {terms().say("{run}")}.</p>
            </>
          )}
        </Confirm>
      )}
    </>
  );
}

/** Roll back on a Launch card: the server's own offer (what to restore, whether it will work, whether it needs a reason or an
 * emergency review), with its own confirmation. Only shown where the server offers one. */
export function RollbackLaunch({ d, me }: { d: DeploymentView; me: Me }) {
  const action = rollbackPlanAction(d);
  if (!action || (!canOperate(me, d.project) && !me.admin)) return null;
  return <RollbackControl action={action} unit={{ project: d.project, service: d.service, environment: d.environment }} compact />;
}

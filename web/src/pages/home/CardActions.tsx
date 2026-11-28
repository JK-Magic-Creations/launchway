import { useState } from "react";
import { type DeploymentView, type Me } from "../../api";
import { rollbackPlanAction } from "./rollbackAction";
import { canOperate } from "../../auth";
import { RollbackControl } from "../../components/Rollback";
import { forgetHome } from "./data";
import RerunDialog from "../../dash/bodies/Rerun";
import { showToast } from "../../dash/toast";

// The one-click actions on the cards of Home that have not moved onto the shared shell (dash/). Each is the call the Flight's
// or the Launch's own page makes, so the same permission checks apply; a button shows only to a person who has the right.

/** Re-run failed steps on a Flight that failed: the server's plan says what would run and what is reused. */
export function RerunFailed({ id, project, number, me }: { id: string; project: string; number: number; me: Me }) {
  const [ask, setAsk] = useState(false);
  if (!canOperate(me, project) && !me.admin) return null;
  return (
    <>
      <button type="button" className="btn btn-sm" aria-label={`Re-run failed steps of ${project} #${number}`} onClick={() => setAsk(true)}>Re-run failed steps</button>
      {ask && <RerunDialog arg={{ id, project, number }} close={() => setAsk(false)} done={(s) => { forgetHome(); showToast(typeof s === "string" ? { text: s } : s); }} />}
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

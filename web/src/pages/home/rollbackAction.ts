import type { DeploymentView } from "../../api";
import type { ServerAction } from "../../apiDeploy";
import "../../apiRollback"; // adds the rollback fields to DeploymentView

/** The rollback the server offers for a Launch, when it names one to restore (or one that would work if it queued). */
export function rollbackPlanAction(d: Pick<DeploymentView, "actions">): ServerAction | undefined {
  const a = d.actions?.find((x) => x.name === "rollback");
  return a && ((a.available && (a.targets?.length ?? 0) > 0) || (a.queueable && (a.targets?.length ?? 0) > 0)) ? a : undefined;
}

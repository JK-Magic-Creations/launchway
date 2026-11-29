import type { ServerAction } from "../../apiDeploy";
import { RollbackDialog } from "../../components/Rollback";
import type { DialogProps } from "../contract";

export interface RollbackArg { action: ServerAction; unit: { project: string; service: string; environment: string }; pick: boolean; queue: boolean }

/** The server's own offer of a roll back, with its confirmation (a reason is required). It starts the roll back Flight and opens it. */
export default function Rollback({ arg, close }: DialogProps) {
  const a = arg as RollbackArg;
  return <RollbackDialog action={a.action} unit={a.unit} pick={a.pick} queue={a.queue} onClose={close} />;
}

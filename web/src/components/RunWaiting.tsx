import { useState } from "react";
import type { RunDetail } from "../api";
import { ErrorBox } from "./ui";
import { historyApi } from "../historyApi";
import { terms } from "../terms";
import { ClearanceCard } from "./RunClearance";
import { InputAnswerCard } from "./RunInput";

/** What a Flight waits on a person for: the Clearance card of an approval step, and the card of an input step. */
export function WaitingCards({ run, now, mayDecide, onDecided }: { run: RunDetail; now: number; mayDecide: boolean; onDecided: () => void }) {
  if (["succeeded", "failed", "canceled"].includes(run.status)) return null;
  const waiting = run.step_list.filter((s) => s.status === "waiting");
  const approval = waiting.find((s) => s.kind === "approval");
  const input = waiting.find((s) => s.kind === "input");
  return (
    <>
      {input && <InputAnswerCard run={run} step={input} now={now} onAnswered={onDecided} />}
      {approval && <ClearanceCard run={run} step={approval} now={now} mayDecide={mayDecide} onDecided={onDecided} />}
    </>
  );
}

/** Keep pins a finished Flight so that pruning never removes it; Unkeep lets its days run out again. */
export function KeepButton({ run, onChanged }: { run: Pick<RunDetail, "id" | "kept">; onChanged: () => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const go = async () => {
    setBusy(true); setError(null);
    try { await historyApi.keep(run.id, !run.kept); onChanged(); } catch (e) { setError(e); } finally { setBusy(false); }
  };
  return (
    <>
      <button type="button" className="btn" disabled={busy} aria-pressed={!!run.kept} onClick={go}
        title={run.kept ? terms().say("Let pruning remove this {run} when its days are up") : terms().say("Never prune this {run}")}>{run.kept ? "Unkeep" : "Keep"}</button>
      <ErrorBox error={error} />
    </>
  );
}

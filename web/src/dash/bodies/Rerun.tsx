import { useEffect, useState } from "react";
import { api } from "../../api";
import { terms } from "../../terms";
import type { DialogProps } from "../contract";
import { Confirm } from "../RowActions";

interface Arg { id: string; project: string; number: number }

/** The plan of a re-run of the failed steps, and the confirmation. Undo cancels the new Flight. */
export default function RerunDialog({ arg, close, done }: Omit<DialogProps, "ctx">) {
  const { id, project, number } = arg as Arg;
  const [plan, setPlan] = useState<{ run: string[]; reuse: string[] } | null | "no">(null);
  useEffect(() => { api.rerunPlan(id, { failed: true }).then((p) => setPlan({ run: p.run ?? [], reuse: p.reuse ?? [] }), () => setPlan("no")); }, [id]);
  return (
    <Confirm title={`Re-run failed steps of ${project} #${number}?`} label="Re-run" disabled={plan === null || plan === "no"} onClose={close}
      go={async () => {
        const re = await api.rerun(id, { failed: true });
        done({ text: terms().say(`Started {run} #${re.number} of ${project}.`), href: `/runs/${re.id}`, undo: { label: "Undo", run: () => api.cancel(re.id) } });
      }}>
      {plan === "no" ? <p>The server says this cannot be re-run now. Open the {terms().say("{run}")} for the reason.</p> : plan === null ? <p>Working out what would run…</p> : (
        <>
          <p>A new {terms().say("{run}")} of {project} at the same commit. It runs <b>{plan.run.join(", ") || "the failed steps"}</b> again and reuses {plan.reuse.length} finished {plan.reuse.length === 1 ? "step" : "steps"}.</p>
          <p className="wmuted">Undo cancels the new {terms().say("{run}")}.</p>
        </>
      )}
    </Confirm>
  );
}

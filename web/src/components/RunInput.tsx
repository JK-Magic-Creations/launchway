import { useEffect, useMemo, useRef, useState } from "react";
import { ApiError, call, type RunDetail, type StepView } from "../api";
import { canOperate, useMe } from "../auth";
import { clock, duration } from "../format";
import { announce } from "../kit/announce";
import { BtnPrimary } from "../kit/bits";
import { checkValue, initialValue, type FormState, type InputValue, type RunInput } from "../triggers";
import { terms } from "../terms";
import { ErrorBox } from "./ui";
import { InputsForm } from "./InputsForm";

const enc = encodeURIComponent;

/** What the card needs of an input step: a step of a Flight, or a waiting entry of the Clearances list. */
export type AskStep = Pick<StepView, "id" | "ask" | "deadline"> & { message?: string; description?: string };

/** The waiting-input card of a Flight: the form an input step asks, the same generated form as a run's, the deadline
 * and what happens if nobody answers. The answer is checked by the server again and any refusal is shown on its field. */
export function InputAnswerCard({ run, step, now, onAnswered, compact }: { run: Pick<RunDetail, "id" | "project" | "number">; step: AskStep; now: number; onAnswered?: () => void; compact?: boolean }) {
  const me = useMe();
  const fields = useMemo<RunInput[]>(() => step.ask?.fields ?? [], [step.ask]);
  const [values, setValues] = useState<Record<string, InputValue>>(() => Object.fromEntries(fields.map((f) => [f.name, initialValue(f)])));
  const [touched, setTouched] = useState<Record<string, boolean>>({});
  const [serverErrors, setServerErrors] = useState<Record<string, string> | undefined>();
  const [form, setForm] = useState<FormState | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  const seq = useRef(0);
  const wired = useMemo(() => Object.fromEntries(Object.entries(values).map(([k, v]) => [k, Array.isArray(v) ? v.filter((x) => x !== "") : v])), [values]);
  const path = `/api/v1/runs/${enc(run.id)}/steps/${enc(step.id)}/inputs/resolve`;

  // The server works the form out again after each change (after a short pause), as it does for a Flight being started.
  useEffect(() => {
    const mine = ++seq.current;
    const t = setTimeout(() => {
      call<FormState>("POST", path, { inputs: wired }).then((f) => { if (mine === seq.current) setForm(f); }).catch(() => undefined);
    }, 250);
    return () => clearTimeout(t);
  }, [path, wired]);

  const may = canOperate(me, run.project);
  const left = step.deadline ? step.deadline - now : 0;
  const onTimeout = step.ask?.on_timeout === "default" ? "goes on with the defaults of its fields" : "fails";
  const set = (name: string, v: InputValue) => {
    setValues((o) => ({ ...o, [name]: v }));
    setServerErrors((e) => { if (!e?.[name]) return e; const n = { ...e }; delete n[name]; return n; });
  };
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setTouched(Object.fromEntries(fields.map((f) => [f.name, true])));
    const shown = fields.filter((f) => form?.fields.find((x) => x.name === f.name)?.visible !== false);
    if (!shown.every((f) => checkValue(f, values[f.name]) === "")) return;
    setBusy(true); setError(null);
    try {
      await call("POST", `/api/v1/runs/${enc(run.id)}/steps/${enc(step.id)}/answer`, { inputs: wired });
      setDone(true); announce("Answered. The Flight goes on."); onAnswered?.();
    } catch (x) {
      if (x instanceof ApiError && x.fields && Object.keys(x.fields).length) setServerErrors(x.fields); else setError(x);
    } finally { setBusy(false); }
  };

  if (done) return <p role="status" className="note">Answered. {terms().say("The {run} goes on.")}</p>;
  return (
    <section className="fl-clear" aria-label="Waiting for an answer" data-input-step={step.id}>
      <h2>{terms().say("{Run}")} #{run.number} waits for an answer: {step.message || step.id}</h2>
      <div className="faint small">
        {step.description ? `${step.description} · ` : ""}
        {step.deadline ? (left > 0 ? `answer within ${duration(left)} (by ${clock(step.deadline)})` : "the time to answer is up") : "no time limit"}
        {` · if nobody answers, the step ${onTimeout}`}
      </div>
      {!may && <p className="faint">{`Only people with the operator role on ${run.project} can answer this.`}</p>}
      {may && (
        <form onSubmit={submit} noValidate={false}>
          <ErrorBox error={error} />
          {!compact && fields.length === 0 && <p className="faint">This step asks nothing; answering lets it go on.</p>}
          <InputsForm inputs={fields} values={values} onChange={set} errors={serverErrors} touched={touched} onTouch={(n) => setTouched((t) => (t[n] ? t : { ...t, [n]: true }))} form={form} />
          <BtnPrimary disabled={busy}>Send the answer</BtnPrimary>
        </form>
      )}
    </section>
  );
}

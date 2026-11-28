import { useEffect, useMemo, useRef, useState } from "react";
import { ErrorBox } from "./ui";
import { InputsForm } from "./InputsForm";
import { checkValue, initialValue, triggersApi, type FormState, type InputsInfo, type InputValue } from "../triggers";
import { DivLoading } from "../kit/bits";

// A call for one field's options leaves the others without; they keep what they had.
function mergeForm(old: FormState | null, f: FormState): FormState {
  if (!old) return f;
  return { ...f, fields: f.fields.map((x) => (x.options ? x : { ...x, options: old.fields.find((o) => o.name === x.name)?.options })) };
}

export interface StartInputsState {
  info: InputsInfo | null;
  loadErr: unknown;
  values: Record<string, InputValue>;
  touched: Record<string, boolean>;
  serverErrors?: Record<string, string>;
  /** The inputs are read and the pipeline at the ref has no problems. */
  ready: boolean;
  set: (name: string, v: InputValue) => void;
  touch: (name: string) => void;
  setServerErrors: (e?: Record<string, string>) => void;
  /** Marks every field touched and reports whether the browser sees no problem. */
  checkAll: () => boolean;
  /** The values to send. */
  wire: () => Record<string, InputValue>;
  /** What the server worked out for the answers so far (shown fields, options, problems, what will run). */
  form: FormState | null;
  search: (name: string, text: string) => void;
}

// useStartInputs reads the inputs of the pipeline at a ref, as the run
// would, and keeps the form's values. When the ref changes, values already
// typed are kept for inputs of the same name and type.
export function useStartInputs(project: string, ref: string, file = ""): StartInputsState {
  const [info, setInfo] = useState<InputsInfo | null>(null);
  const [loadErr, setLoadErr] = useState<unknown>(null);
  const [values, setValues] = useState<Record<string, InputValue>>({});
  const [touched, setTouched] = useState<Record<string, boolean>>({});
  const [serverErrors, setServerErrors] = useState<Record<string, string> | undefined>();

  useEffect(() => {
    if (!ref) return;
    let alive = true;
    setInfo(null); setLoadErr(null); setServerErrors(undefined);
    triggersApi.inputs(project, ref, file).then((i) => {
      if (!alive) return;
      setInfo(i);
      setValues((old) => {
        const next: Record<string, InputValue> = {};
        for (const input of i.inputs) {
          const keep = old[input.name];
          next[input.name] = keep !== undefined && typeof keep === typeof initialValue(input) && Array.isArray(keep) === (input.type === "list" || !!input.multiple)
            ? keep : initialValue(input);
        }
        return next;
      });
    }).catch((e) => alive && setLoadErr(e));
    return () => { alive = false; };
  }, [project, ref, file]);

  const ready = !!info && !info.problems?.length;
  const [form, setForm] = useState<FormState | null>(null);
  const seq = useRef(0);
  const more = useRef<{ field: string; search: string } | null>(null);
  const wired = useMemo(() => Object.fromEntries(Object.entries(values).map(([k, v]) => [k, Array.isArray(v) ? v.filter((x) => x !== "") : v])), [values]);
  // After every change (after a short pause) the server works the form out again; an answer that
  // arrives after a newer question is ignored, and a list still being prepared is asked for again.
  useEffect(() => {
    if (!ready || !ref) return;
    const mine = ++seq.current;
    let timer: ReturnType<typeof setTimeout>;
    const ask = () => {
      triggersApi.resolve(project, ref, wired, more.current ?? undefined, file).then((f) => {
        if (mine !== seq.current) return;
        setForm((old) => mergeForm(old, f));
        if (f.fields.some((x) => x.options?.status === "preparing")) timer = setTimeout(ask, 2000);
      }).catch(() => undefined);
    };
    timer = setTimeout(ask, 250);
    return () => clearTimeout(timer);
  }, [project, ref, ready, wired, file]);
  return {
    form,
    search: (name, text) => { more.current = { field: name, search: text }; seq.current++; triggersApi.resolve(project, ref, wired, more.current, file).then((f) => setForm((old) => mergeForm(old, f))).catch(() => undefined); },
    info, loadErr, values, touched, serverErrors, ready,
    set: (name, v) => {
      setValues((old) => ({ ...old, [name]: v }));
      setServerErrors((e) => { if (!e?.[name]) return e; const n = { ...e }; delete n[name]; return n; });
    },
    touch: (name) => setTouched((t) => (t[name] ? t : { ...t, [name]: true })),
    setServerErrors,
    checkAll: () => {
      if (!info) return false;
      setTouched(Object.fromEntries(info.inputs.map((i) => [i.name, true])));
      return info.inputs.every((i) => checkValue(i, values[i.name]) === "");
    },
    wire: () => {
      const out: Record<string, InputValue> = {};
      for (const i of info?.inputs ?? []) {
        const v = values[i.name];
        out[i.name] = Array.isArray(v) ? v.filter((s) => s !== "") : v;
      }
      return out;
    },
  };
}

// StartInputs shows the inputs form for a ref, or why the pipeline there
// cannot run.
export function StartInputs({ state }: { state: StartInputsState }) {
  const { info, loadErr } = state;
  if (loadErr) return <ErrorBox error={loadErr} />;
  if (!info) return <DivLoading>Reading the pipeline's inputs…</DivLoading>;
  if (info.problems?.length) {
    return (
      <div className="callout callout-bad" role="alert">
        The pipeline at this ref cannot run:{"\n"}
        {info.problems.map((p) => (p.line ? `line ${p.line}: ` : "") + (p.path ? p.path + ": " : "") + p.message).join("\n")}
      </div>
    );
  }
  return <InputsForm inputs={info.inputs} values={state.values} onChange={state.set} errors={state.serverErrors}
    touched={state.touched} onTouch={state.touch} form={state.form} onSearch={state.search} />;
}

import { useEffect, useId, useRef } from "react";
import { useState } from "react";
import { checkValue, type FieldState, type FormOption, type FormState, type InputValue, type RunInput } from "../triggers";
import "../triggers.css";
import { SpanMono } from "../kit/bits";

interface Props {
  inputs: RunInput[];
  values: Record<string, InputValue>;
  onChange: (name: string, v: InputValue) => void;
  /** What the server said is wrong, by input name. */
  errors?: Record<string, string>;
  /** Show what the browser can tell is wrong before the server is asked. */
  touched: Record<string, boolean>;
  onTouch: (name: string) => void;
  /** What the server worked out for the answers so far: which fields are shown, their options and problems. */
  form?: FormState | null;
  /** Asks the server for the options of one field that match a text. */
  onSearch?: (name: string, text: string) => void;
}

// InputsForm renders a pipeline's inputs as a form: a choice as a select,
// a boolean as a switch, a number with its bounds, a string with its
// pattern, a list as values separated by commas. The server checks every
// value again; what it says is shown next to the field.
export function InputsForm({ inputs, values, onChange, errors, touched, onTouch, form, onSearch }: Props) {
  const box = useRef<HTMLDivElement>(null);
  // When the server refuses values, the first field it named gets focus.
  useEffect(() => {
    if (errors && Object.keys(errors).length) box.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus();
  }, [errors]);
  if (inputs.length === 0) return null;
  return (
    <div className="inputs-form" ref={box}>
      <fieldset>
        <legend>Inputs</legend>
        {inputs.map((i) => {
          const f = form?.fields.find((x) => x.name === i.name);
          if (f && !f.visible) return null; // a condition hides it
          return (
            <InputField key={i.name} input={i} value={values[i.name]} onChange={(v) => onChange(i.name, v)} field={f}
              onSearch={onSearch ? (t) => onSearch(i.name, t) : undefined}
              error={errors?.[i.name] || (touched[i.name] ? (f?.error || checkValue(i, values[i.name])) : "")} onBlur={() => onTouch(i.name)} />
          );
        })}
      </fieldset>
      {form && form.plan.some((p) => p.will !== "run") && (
        <div className="callout" role="status" aria-label="What will run">
          <b>What will run</b>
          <ul>{form.plan.map((p) => <li key={p.id}><span className="mono">{p.id}</span>: {p.will === "run" ? "runs" : p.will === "skip" ? "is skipped" : "waits for a person"}{p.why ? ` (${p.why})` : ""}</li>)}</ul>
        </div>
      )}
    </div>
  );
}

function InputField({ input: i, value, onChange, error, onBlur, field, onSearch }: {
  input: RunInput; value: InputValue; onChange: (v: InputValue) => void; error: string; onBlur: () => void;
  field?: FieldState; onSearch?: (text: string) => void;
}) {
  const id = useId();
  const help = id + "-help", err = id + "-err";
  const described = [i.description || hint(i) ? help : "", error ? err : ""].filter(Boolean).join(" ") || undefined;
  const common = { id, "aria-describedby": described, "aria-invalid": error ? true : undefined, "aria-required": i.required || undefined, onBlur };
  let control;
  switch (i.type) {
    case "choice":
      if (i.options_from || i.multiple) {
        control = <OptionsPicker id={id} input={i} value={value} onChange={onChange} field={field} onSearch={onSearch} describedBy={described} invalid={!!error} onBlur={onBlur} />;
        break;
      }
      control = (
        <select {...common} value={String(value)} onChange={(e) => onChange(e.target.value)}>
          {!i.required && i.default === undefined && <option value="">(none)</option>}
          {i.required && i.default === undefined && value === "" && <option value="" disabled>Choose…</option>}
          {i.options?.map((o) => <option key={o} value={o}>{o}</option>)}
        </select>
      );
      break;
    case "boolean":
      control = (
        <button {...common} type="button" role="switch" aria-checked={value === true} className="switch" onClick={() => onChange(!(value === true))}>
          <span className="switch-track" aria-hidden="true" />
          <span>{value === true ? "Yes" : "No"}</span>
        </button>
      );
      break;
    case "date":
      control = <input {...common} type="date" value={String(value)} onChange={(e) => onChange(e.target.value)} />;
      break;
    case "datetime":
      control = <input {...common} type="datetime-local" value={String(value).replace(/:00Z$/, "").replace(/Z$/, "")}
        onChange={(e) => onChange(e.target.value ? new Date(e.target.value).toISOString().replace(/\.\d+Z$/, "Z") : "")} />;
      break;
    case "number":
      control = <input {...common} type="number" inputMode="decimal" step="any" min={i.min} max={i.max} value={String(value)}
        onChange={(e) => onChange(e.target.value)} />;
      break;
    case "list": {
      const items = value as string[];
      control = (
        <>
          <input {...common} type="text" value={items.join(", ")} placeholder="values separated by commas"
            onChange={(e) => onChange(e.target.value.split(",").map((s) => s.trim()).filter((s, n, all) => s !== "" || n < all.length - 1))} />
          {items.filter(Boolean).length > 0 && (
            <div className="list-items" aria-label={`${items.filter(Boolean).length} items`}>
              {items.filter(Boolean).map((s, n) => <span key={n} className="list-item">{s}</span>)}
            </div>
          )}
        </>
      );
      break;
    }
    default:
      control = <input {...common} type="text" value={String(value)} spellCheck={false} autoComplete="off" placeholder={i.placeholder} maxLength={i.max_length}
        onChange={(e) => onChange(e.target.value)} />;
  }
  return (
    <div className="input-field">
      <label className="input-label" htmlFor={id}>
        {i.label ? <b>{i.label}</b> : <SpanMono>{i.name}</SpanMono>}
        {i.required && <span className="input-req" aria-hidden="true" title="required">required</span>}
        <span className="input-type">{typeLabel(i)}</span>
      </label>
      {control}
      {(i.description || hint(i)) && <div className="input-help" id={help}>{[i.description, hint(i)].filter(Boolean).join(" · ")}</div>}
      {error && <div className="input-err" id={err} role="alert">{error}</div>}
    </div>
  );
}

function typeLabel(i: RunInput): string {
  return i.type === "list" ? "list of values" : i.type;
}

function hint(i: RunInput): string {
  const parts: string[] = [];
  if (i.type === "number" && (i.min !== undefined || i.max !== undefined)) {
    parts.push(i.min !== undefined && i.max !== undefined ? `from ${i.min} to ${i.max}` : i.min !== undefined ? `at least ${i.min}` : `at most ${i.max}`);
  }
  if (i.pattern) parts.push(`must match ${i.pattern}`);
  if (i.default !== undefined && i.type !== "boolean") parts.push(`default ${i.type === "list" ? listText(i.default) : i.default || "(empty)"}`);
  return parts.join(", ");
}

function listText(json: string): string {
  try { return (JSON.parse(json) as string[]).join(", ") || "(empty)"; } catch { return json; }
}

// OptionsPicker is a searchable list of the options the server looked up: one
// to pick, or several (multiple). The list is the server's, so a person never
// types a tag or a branch; with allow_custom they may type a value too, and it
// is checked by the pattern. While the server prepares the list, or cannot load
// it, the field says so and the rest of the form works.
function OptionsPicker({ id, input: i, value, onChange, field, onSearch, describedBy, invalid, onBlur }: {
  id: string; input: RunInput; value: InputValue; onChange: (v: InputValue) => void; field?: FieldState;
  onSearch?: (text: string) => void; describedBy?: string; invalid: boolean; onBlur: () => void;
}) {
  const [text, setText] = useState("");
  const list = field?.options;
  const options: FormOption[] = list?.options ?? i.options?.map((o) => ({ value: o })) ?? [];
  const chosen = i.multiple ? (value as string[]) : [String(value)].filter(Boolean);
  const toggle = (v: string) => {
    if (!i.multiple) { onChange(v); return; }
    onChange(chosen.includes(v) ? chosen.filter((x) => x !== v) : [...chosen, v]);
  };
  const shown = onSearch ? options : options.filter((o) => !text || (o.label ?? o.value).toLowerCase().includes(text.toLowerCase()));
  return (
    <div className="options-picker" onBlur={onBlur}>
      <input id={id} type="search" role="combobox" aria-expanded="true" aria-controls={id + "-list"} aria-describedby={describedBy} aria-invalid={invalid || undefined}
        value={i.allow_custom && !i.multiple && text === "" ? String(value) : text} placeholder={i.placeholder || "Search"} autoComplete="off" spellCheck={false}
        onChange={(e) => { setText(e.target.value); onSearch?.(e.target.value); if (i.allow_custom && !i.multiple) onChange(e.target.value); }} />
      {list && list.status !== "ready" && (
        <div className="input-help" role="status">{list.status === "preparing" ? "Preparing the list…" : list.message}</div>
      )}
      <ul id={id + "-list"} role="listbox" aria-multiselectable={i.multiple || undefined} className="options-list">
        {shown.map((o) => (
          <li key={o.value} role="option" aria-selected={chosen.includes(o.value)}>
            <button type="button" className={"option" + (chosen.includes(o.value) ? " option-on" : "")} onClick={() => toggle(o.value)}>
              <span>{o.label || o.value}</span>
              {o.description && <span className="faint small"> {o.description}</span>}
            </button>
          </li>
        ))}
      </ul>
      {list && list.status === "ready" && list.total > options.length && <div className="input-help">{list.total} options; type to narrow the list</div>}
      {list?.as_of ? <div className="input-help">as of {new Date(list.as_of).toLocaleTimeString()}</div> : null}
    </div>
  );
}

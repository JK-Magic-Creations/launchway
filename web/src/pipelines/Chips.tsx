import { useId } from "react";
import type { OptionValue, Step } from "./definition.ts";
import { type OptionField, schemas } from "./schema.ts";
import "./editor.surface.css";

function Chip({
  field,
  value,
  onChange,
}: {
  readonly field: OptionField;
  readonly value: OptionValue | undefined;
  readonly onChange: (v: OptionValue | undefined) => void;
}) {
  const label = field.unit === undefined ? field.label : `${field.label} (${field.unit})`;
  const id = useId();
  return (
    <div className="chip">
      <label htmlFor={id}>{label}</label>
      {field.type === "choice" ? (
        <select
          id={id}
          value={value === undefined ? "" : String(value)}
          onChange={(e) => onChange(e.target.value === "" ? undefined : e.target.value)}
        >
          <option value="">Not set</option>
          {(field.choices ?? []).map((c) => (
            <option key={c} value={c}>
              {c}
            </option>
          ))}
        </select>
      ) : (
        <input
          id={id}
          type="text"
          inputMode={field.type === "number" ? "numeric" : "text"}
          value={value === undefined ? "" : String(value)}
          size={Math.max(6, String(value ?? "").length + 1)}
          onChange={(e) =>
            onChange(
              e.target.value === ""
                ? undefined
                : field.type === "number" && !Number.isNaN(Number(e.target.value))
                  ? Number(e.target.value)
                  : e.target.value,
            )
          }
        />
      )}
    </div>
  );
}

/** Chips are a selected step's main options as a row of small typed controls, so a value can be changed without opening anything. */
export function Chips({
  step,
  onChange,
  onMore,
}: {
  readonly step: Step;
  readonly onChange: (key: string, v: OptionValue | undefined) => void;
  readonly onMore: () => void;
}) {
  const main = schemas[step.kind].fields.filter((f) => f.main);
  return (
    <section className="chips" aria-label={`Main options of ${step.name}`}>
      <strong className="chips-name">{step.name}</strong>
      {main.map((f) => (
        <Chip key={f.key} field={f} value={step.options[f.key]} onChange={(v) => onChange(f.key, v)} />
      ))}
      <button type="button" className="chips-more" onClick={onMore}>
        more…
      </button>
    </section>
  );
}

import { useState } from "react";
import { Button } from "../kit/Button.tsx";
import { Icon } from "../kit/Icon.tsx";
import { type Choice, SelectField } from "../kit/SelectField.tsx";
import { TextField } from "../kit/TextField.tsx";
import type { OptionValue, Step } from "./definition.ts";
import { type OptionField, schemas } from "./schema.ts";
import "./editor.surface.css";

function Field({
  field,
  value,
  onChange,
}: {
  readonly field: OptionField;
  readonly value: OptionValue | undefined;
  readonly onChange: (v: OptionValue | undefined) => void;
}) {
  const hint = field.help;
  if (field.type === "choice") {
    const choices: readonly Choice<string>[] = [
      { value: "", label: "Not set" },
      ...(field.choices ?? []).map((c) => ({ value: c, label: c })),
    ];
    return (
      <SelectField
        label={field.label}
        value={value === undefined ? "" : String(value)}
        choices={choices}
        onChange={(v) => onChange(v === "" ? undefined : v)}
        {...(hint === undefined ? {} : { hint })}
      />
    );
  }
  const label = field.unit === undefined ? field.label : `${field.label} (${field.unit})`;
  return (
    <TextField
      label={label}
      value={value === undefined ? "" : String(value)}
      onChange={(v) =>
        onChange(v === "" ? undefined : field.type === "number" && !Number.isNaN(Number(v)) ? Number(v) : v)
      }
      maxLength={200}
      {...(hint === undefined ? {} : { hint })}
    />
  );
}

/** StepPanel opens beside the picture for the step clicked: its main options, from what its module publishes, and More options for
 * the rest. Moving the step with the buttons does what dragging does, for the keyboard. */
export function StepPanel({
  step,
  canUp,
  canDown,
  canTogether,
  onChange,
  onMove,
  onTogether,
  onRemove,
  onShowInFile,
  onClose,
}: {
  readonly step: Step;
  readonly canUp: boolean;
  readonly canDown: boolean;
  readonly canTogether: boolean;
  readonly onChange: (key: string, value: OptionValue | undefined) => void;
  readonly onMove: (delta: -1 | 1) => void;
  readonly onTogether: () => void;
  readonly onRemove: () => void;
  readonly onShowInFile: () => void;
  readonly onClose: () => void;
}) {
  const [more, setMore] = useState(false);
  const schema = schemas[step.kind];
  const shown = schema.fields.filter((f) => f.main || more);
  return (
    <aside className="step-panel" aria-label={`Options of ${step.name}`}>
      <div className="panel-head">
        <h3>{step.name}</h3>
        <Button kind="quiet" label="Close the options" onClick={onClose}>
          <Icon name="cross" />
        </Button>
      </div>
      {step.fromProject ? <p className="panel-note">This step comes from the project. Its owner changes it.</p> : null}
      <TextField label="Name" value={step.name} onChange={(v) => onChange("name", v)} maxLength={80} />
      {shown.map((f) => (
        <Field key={f.key} field={f} value={step.options[f.key]} onChange={(v) => onChange(f.key, v)} />
      ))}
      {more ? (
        <TextField
          label="Only when"
          value={step.when ?? ""}
          onChange={(v) => onChange("when", v === "" ? undefined : v)}
          maxLength={80}
          hint="For example: only on main."
        />
      ) : null}
      <p className="panel-links">
        <Button kind="quiet" onClick={() => setMore(!more)} expanded={more}>
          {more ? "Fewer options" : "More options"}
        </Button>
        <Button kind="quiet" onClick={onShowInFile}>
          Show in the file
        </Button>
      </p>
      <fieldset className="panel-moves">
        <legend className="visually-hidden">Move this step</legend>
        <Button onClick={() => onMove(-1)} disabled={!canUp}>
          Move up
        </Button>
        <Button onClick={() => onMove(1)} disabled={!canDown}>
          Move down
        </Button>
        <Button onClick={onTogether} disabled={!canTogether}>
          Run together with the step before
        </Button>
        {step.fromProject ? null : (
          <Button kind="danger" onClick={onRemove}>
            Remove
          </Button>
        )}
      </fieldset>
    </aside>
  );
}

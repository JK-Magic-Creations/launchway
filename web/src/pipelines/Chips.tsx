import { useId } from "react";
import type { Key, StepText } from "./outline.ts";
import "./editor.surface.css";

function Chip({
  label,
  value,
  onChange,
}: {
  readonly label: string;
  readonly value: string;
  readonly onChange: (v: string) => void;
}) {
  const id = useId();
  return (
    <div className="chip">
      <label htmlFor={id}>{label}</label>
      <input
        id={id}
        type="text"
        autoComplete="off"
        autoCapitalize="off"
        spellCheck={false}
        value={value}
        size={Math.min(28, Math.max(6, value.length + 1))}
        onChange={(e) => onChange(e.target.value)}
      />
    </div>
  );
}

const chips = [
  ["run", "Command"],
  ["image", "Image"],
  ["when", "Only when"],
] as const;

/** Chips are the chosen step's main options as a row of small boxes above the file, so a value is changed without opening anything.
 * A value written over several lines is changed in the file or in the options. */
export function Chips({
  step,
  onChange,
  onMore,
  more,
}: {
  readonly step: StepText;
  readonly onChange: (key: Key, v: string) => void;
  readonly onMore: () => void;
  readonly more: boolean;
}) {
  return (
    <section className="chips" aria-label={`Main options of ${step.name}`}>
      <strong className="chips-name">{step.name}</strong>
      {chips
        .filter(([key]) => !step.oneLine && !step.fixed.has(key) && !step[key].includes("\n"))
        .map(([key, label]) => (
          <Chip key={key} label={label} value={step[key]} onChange={(v) => onChange(key, v)} />
        ))}
      <button type="button" className="chips-more" onClick={onMore} aria-expanded={more}>
        more…
      </button>
    </section>
  );
}

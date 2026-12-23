import { useId, useState } from "react";
import type { Key, StepText } from "./outline.ts";
import "./editor.surface.css";

function Chip({
  label,
  value,
  placeholder,
  onFocus,
  onChange,
}: {
  readonly label: string;
  readonly value: string;
  /** What applies while the box is empty. */
  readonly placeholder: string;
  readonly onFocus: () => void;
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
        size={Math.min(56, Math.max(6, (value || placeholder).length + 1))}
        placeholder={placeholder === "" ? undefined : placeholder}
        onFocus={onFocus}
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
  fallbackPlace,
  onChange,
  onMore,
  more,
}: {
  readonly step: StepText;
  /** What a step that names no image runs in, in words, or "". */
  readonly fallbackPlace: string;
  readonly onChange: (key: Key, v: string) => void;
  readonly onMore: () => void;
  readonly more: boolean;
}) {
  // A condition has a chip once it has a value; one being erased keeps its chip, so the box does not go while it is typed in.
  const [held, setHeld] = useState("");
  const shown = (key: (typeof chips)[number][0]): boolean =>
    !(step.oneLine || step.fixed.has(key) || step[key].includes("\n")) &&
    (key !== "image" || step.container === "") &&
    (key !== "when" || step.when !== "" || more || held === step.name);
  return (
    <section className="chips" aria-label={`Main options of ${step.name}`}>
      <strong className="chips-name">{step.name}</strong>
      {chips
        .filter(([key]) => shown(key))
        .map(([key, label]) => (
          <Chip
            key={key}
            label={label}
            value={step[key]}
            placeholder={key === "image" ? fallbackPlace : ""}
            onFocus={() => setHeld(key === "when" ? step.name : "")}
            onChange={(v) => onChange(key, v)}
          />
        ))}
      <button type="button" className="chips-more" onClick={onMore} aria-expanded={more}>
        more…
      </button>
    </section>
  );
}

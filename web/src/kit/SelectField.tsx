import { useId } from "react";

/** A choice of a select: the value sent, and the words shown. */
export type Choice<V extends string> = { readonly value: V; readonly label: string };

/** SelectField is a choice of one value from a short, closed list, with its label always visible, and an optional hint and the
 * error that refused the choice, both read with it. A choice that cannot be made now says why in its hint. */
export function SelectField<V extends string>({
  label,
  value,
  choices,
  onChange,
  hint,
  disabled = false,
  error,
}: {
  readonly label: string;
  readonly value: V;
  readonly choices: readonly Choice<V>[];
  readonly onChange: (value: V) => void;
  readonly hint?: string;
  readonly disabled?: boolean;
  readonly error?: string;
}) {
  const id = useId();
  const hintId = `${id}-hint`;
  const errorId = `${id}-error`;
  const described = [hint === undefined ? null : hintId, error === undefined ? null : errorId].filter(
    (d) => d !== null,
  );
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {hint === undefined ? null : (
        <p id={hintId} className="hint">
          {hint}
        </p>
      )}
      <select
        id={id}
        value={value}
        disabled={disabled}
        onChange={(e) => {
          const picked = choices.find((c) => c.value === e.target.value);
          if (picked !== undefined) {
            onChange(picked.value);
          }
        }}
        aria-describedby={described.length === 0 ? undefined : described.join(" ")}
        aria-invalid={error === undefined ? undefined : true}
      >
        {choices.map((c) => (
          <option key={c.value} value={c.value}>
            {c.label}
          </option>
        ))}
      </select>
      {error === undefined ? null : (
        <p id={errorId} className="field-error">
          {error}
        </p>
      )}
    </div>
  );
}

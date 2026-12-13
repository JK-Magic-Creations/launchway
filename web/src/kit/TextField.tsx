import { useId } from "react";

/** TextField is a box for one line of text that is not secret, with its label always visible, an optional hint and the error that
 * refused what was typed, both read with it. What the box takes is said in the hint, never in a placeholder alone. */
export function TextField({
  label,
  value,
  onChange,
  hint,
  error,
  maxLength,
  autoComplete = "off",
  spellCheck = false,
}: {
  readonly label: string;
  readonly value: string;
  readonly onChange: (value: string) => void;
  readonly hint?: string;
  readonly error?: string;
  readonly maxLength?: number;
  readonly autoComplete?: "off" | "organization";
  readonly spellCheck?: boolean;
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
      <input
        id={id}
        type="text"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        aria-describedby={described.length === 0 ? undefined : described.join(" ")}
        aria-invalid={error === undefined ? undefined : true}
        maxLength={maxLength}
        autoComplete={autoComplete}
        autoCapitalize="off"
        spellCheck={spellCheck}
      />
      {error === undefined ? null : (
        <p id={errorId} className="field-error">
          {error}
        </p>
      )}
    </div>
  );
}

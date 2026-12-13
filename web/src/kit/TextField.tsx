import { useId } from "react";

/** TextField is a box for one line of text, with its label always visible, an optional hint and the error that refused what
 * was typed, both read with it. secret marks a value no browser should remember, correct or offer to fill in. */
export function TextField({
  label,
  value,
  onChange,
  hint,
  error,
  maxLength,
  secret = false,
}: {
  readonly label: string;
  readonly value: string;
  readonly onChange: (value: string) => void;
  readonly hint?: string;
  readonly error?: string;
  readonly maxLength?: number;
  readonly secret?: boolean;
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
        autoComplete="off"
        autoCapitalize={secret ? "off" : undefined}
        autoCorrect={secret ? "off" : undefined}
        spellCheck={secret ? false : undefined}
      />
      {error === undefined ? null : (
        <p id={errorId} className="field-error">
          {error}
        </p>
      )}
    </div>
  );
}

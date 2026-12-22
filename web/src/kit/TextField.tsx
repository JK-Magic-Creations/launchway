import { useId } from "react";

/** TextField is a box for one line of text that is not secret, with its label always visible, an optional hint and the error that
 * refused what was typed, both read with it. What the box takes is said in the hint, never in a placeholder alone. A box that
 * cannot be used now says why in its hint, which is read with it. A box of type datetime-local takes a moment in the reader's
 * own time zone, to the second. */
export function TextField({
  label,
  value,
  onChange,
  onBlur,
  hint,
  placeholder,
  error,
  maxLength,
  autoComplete = "off",
  spellCheck = false,
  disabled = false,
  type = "text",
}: {
  readonly label: string;
  readonly value: string;
  readonly onChange: (value: string) => void;
  readonly onBlur?: () => void;
  readonly hint?: string;
  /** What applies while the box is empty; the hint says it too. */
  readonly placeholder?: string;
  readonly error?: string;
  readonly maxLength?: number;
  readonly autoComplete?: "off" | "organization";
  readonly spellCheck?: boolean;
  readonly disabled?: boolean;
  readonly type?: "text" | "datetime-local";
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
        type={type}
        step={type === "datetime-local" ? 1 : undefined}
        value={value}
        placeholder={placeholder}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
        onBlur={onBlur}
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

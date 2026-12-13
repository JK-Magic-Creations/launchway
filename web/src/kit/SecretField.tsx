import { type RefObject, useEffect, useId, useImperativeHandle, useRef } from "react";

/** What a page can do with a secret field: read what was typed when it is sent, empty it, and move the focus to it. */
export type Secret = {
  readonly read: () => string;
  readonly clear: () => void;
  readonly focus: () => void;
};

/** SecretField is a box for one line of secret text, such as a one-time code, with its label always visible, an optional hint
 * and the error that refused what was typed, both read with it. The page never holds the value: it is read from the box when
 * it is sent, so it never reaches the markup (a box whose value the page sets writes it into an attribute), and the box is
 * emptied when the page is done with it and when it leaves. No browser is asked to remember, correct or fill it in. */
export function SecretField({
  label,
  handle,
  hint,
  error,
  maxLength,
}: {
  readonly label: string;
  readonly handle: RefObject<Secret | null>;
  readonly hint?: string;
  readonly error?: string;
  readonly maxLength?: number;
}) {
  const id = useId();
  const box = useRef<HTMLInputElement>(null);
  const hintId = `${id}-hint`;
  const errorId = `${id}-error`;
  useImperativeHandle(
    handle,
    () => ({
      read: () => box.current?.value ?? "",
      clear: () => {
        if (box.current !== null) {
          box.current.value = "";
        }
      },
      focus: () => box.current?.focus(),
    }),
    [],
  );
  useEffect(() => {
    const input = box.current;
    return () => {
      if (input !== null) {
        input.value = "";
      }
    };
  }, []);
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
        ref={box}
        id={id}
        type="text"
        aria-describedby={described.length === 0 ? undefined : described.join(" ")}
        aria-invalid={error === undefined ? undefined : true}
        maxLength={maxLength}
        autoComplete="off"
        autoCapitalize="off"
        autoCorrect="off"
        spellCheck={false}
      />
      {error === undefined ? null : (
        <p id={errorId} className="field-error">
          {error}
        </p>
      )}
    </div>
  );
}

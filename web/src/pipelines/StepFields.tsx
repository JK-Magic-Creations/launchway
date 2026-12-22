import { useState } from "react";
import { TextField } from "../kit/TextField.tsx";

/** DraftField is a text box whose value is written to the file when you leave it or press Enter, not at each letter: a name or a list
 * of names that is half typed is not a file anyone means. A value the file cannot take stays in the box, with why. */
export function DraftField({
  label,
  value,
  onCommit,
  hint,
}: {
  readonly label: string;
  readonly value: string;
  /** Gives nothing when the value was written, else why it was not. */
  readonly onCommit: (value: string) => string | null;
  readonly hint?: string;
}) {
  const [draft, setDraft] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const commit = () => {
    if (draft !== null && draft !== value) {
      const why = onCommit(draft);
      setError(why);
      if (why !== null) {
        return;
      }
    }
    setDraft(null);
  };
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        commit();
      }}
    >
      <TextField
        label={label}
        value={draft ?? value}
        onChange={setDraft}
        onBlur={commit}
        maxLength={200}
        {...(hint === undefined ? {} : { hint })}
        {...(error === null ? {} : { error })}
      />
    </form>
  );
}

import { useState } from "react";
import { Button } from "../kit/Button.tsx";
import { Dialog } from "../kit/Dialog.tsx";
import { Stack } from "../kit/layout.tsx";
import { SelectField } from "../kit/SelectField.tsx";
import { TextField } from "../kit/TextField.tsx";
import type { Outline } from "./outline.ts";
import { lineDiff, review } from "./review.ts";

/** One commit of files to a branch, or to a new branch with a pull request (the shape of the server's commit operation). */
type Commit = {
  readonly branch?: string;
  readonly new_branch?: string;
  readonly base: string;
  readonly title: string;
  readonly changes: readonly { readonly path: string; readonly content: string; readonly blob?: string }[];
  readonly pull_request?: { readonly title: string };
};

/** Saves a commit. It fails with a message a person can read, as when the file changed since it was read. */
export type FileSave = (commit: Commit) => Promise<void>;

/** Where the file being edited is: what a save would commit to. */
export type FileAt = { readonly path: string; readonly branch: string; readonly blob?: string };

function ChangeView({
  before,
  after,
  saved,
  text,
}: {
  readonly before: Outline | null;
  readonly after: Outline | null;
  readonly saved: string;
  readonly text: string;
}) {
  const r = review(before, after);
  const lines = lineDiff(saved, text)
    .map((l, n) => ({ ...l, id: `diff-${n}` }))
    .filter((l) => l.kind !== "same");
  return (
    <section aria-label="The change">
      <Stack>
        {r.flags.length === 0 ? null : (
          <ul className="flags" aria-label="Look at these first">
            {r.flags.map((f) => (
              <li key={f}>{f}</li>
            ))}
          </ul>
        )}
        <ul className="change-list">
          {r.changes.map((c) => (
            <li key={c}>{c}</li>
          ))}
        </ul>
        <section aria-label="The change in the file">
          <pre className="file-view">
            {lines.map((l) => (
              <span key={l.id} className={l.kind === "add" ? "line add" : "line del"}>
                {l.kind === "add" ? "+ " : "- "}
                {l.text}
                {"\n"}
              </span>
            ))}
          </pre>
        </section>
      </Stack>
    </section>
  );
}

function CommitDialog({
  name,
  at,
  text,
  save,
  onSaved,
  onClose,
}: {
  readonly name: string;
  readonly at: FileAt;
  readonly text: string;
  readonly save: FileSave;
  readonly onSaved: () => void;
  readonly onClose: () => void;
}) {
  const [where, setWhere] = useState<"new" | "same">("new");
  const [message, setMessage] = useState(`${name}: change the pipeline`);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const commit = () => {
    setBusy(true);
    setError(null);
    const changes = [{ path: at.path, content: text, ...(at.blob === undefined ? {} : { blob: at.blob }) }];
    const to =
      where === "same"
        ? { branch: at.branch }
        : { new_branch: `pipeline/${name}`, pull_request: { title: message.trim() } };
    save({ ...to, base: at.branch, title: message.trim(), changes }).then(onSaved, (e: unknown) => {
      setBusy(false);
      setError(e instanceof Error ? e.message : "The server did not save the file.");
    });
  };
  return (
    <Dialog title="Save the change" onClose={onClose}>
      <SelectField
        label="Branch"
        value={where}
        onChange={setWhere}
        choices={[
          { value: "new", label: `A new branch, with a pull request into ${at.branch}` },
          { value: "same", label: at.branch },
        ]}
      />
      <TextField label="Message" value={message} onChange={setMessage} maxLength={120} />
      {error === null ? null : (
        <p role="alert" className="field-error">
          {error}
        </p>
      )}
      <div className="actions">
        <Button kind="primary" onClick={commit} busy={busy} disabled={message.trim() === ""}>
          Commit
        </Button>
        <Button onClick={onClose}>Cancel</Button>
      </div>
    </Dialog>
  );
}

/** SaveBar is what stands under the editor while the text differs from the file: how many changes, the change itself, a way back, and,
 * where the server can commit a file, the commit. With nothing to save it with, there is no button for it. */
export function SaveBar({
  name,
  at,
  saved,
  text,
  before,
  after,
  save,
  onSaved,
  onDiscard,
}: {
  readonly name: string;
  readonly at: FileAt;
  readonly saved: string;
  readonly text: string;
  readonly before: Outline | null;
  readonly after: Outline | null;
  readonly save: FileSave | undefined;
  readonly onSaved: (text: string) => void;
  readonly onDiscard: () => void;
}) {
  const [seeing, setSeeing] = useState(false);
  const [committing, setCommitting] = useState(false);
  const changes = review(before, after).changes;
  const summary = changes.slice(0, 2).join(", ") + (changes.length > 2 ? `, and ${changes.length - 2} more` : "");
  return (
    <>
      <section className="savebar" aria-label="Unsaved changes">
        <strong>
          {changes.length === 0 ? "Changed" : `${changes.length} ${changes.length === 1 ? "change" : "changes"}`}
        </strong>
        <span className="savebar-summary">{summary}</span>
        <span className="savebar-end">
          <Button onClick={() => setSeeing(!seeing)} expanded={seeing}>
            See the change
          </Button>
          <Button kind="quiet" onClick={onDiscard}>
            Discard
          </Button>
          {save === undefined ? null : <Button onClick={() => setCommitting(true)}>Save…</Button>}
        </span>
      </section>
      {seeing ? <ChangeView before={before} after={after} saved={saved} text={text} /> : null}
      {committing && save !== undefined ? (
        <CommitDialog
          name={name}
          at={at}
          text={text}
          save={save}
          onClose={() => setCommitting(false)}
          onSaved={() => {
            setCommitting(false);
            setSeeing(false);
            onSaved(text);
          }}
        />
      ) : null}
    </>
  );
}

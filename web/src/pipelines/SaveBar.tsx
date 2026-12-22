import { useState } from "react";
import { Button } from "../kit/Button.tsx";
import { Dialog } from "../kit/Dialog.tsx";
import { Stack } from "../kit/layout.tsx";
import { CommitPanel, type Committed } from "./CommitForm.tsx";
import type { Outline } from "./outline.ts";
import { lineDiff, review } from "./review.ts";
import type { Saving } from "./saving.ts";

/** Where a save goes, on a page that can commit: the repository, the commit the file was read at, and the branch a pull request is
 * proposed into. */
export type SaveTarget = {
  readonly saving: Saving;
  readonly commit: string;
  readonly target: string;
  /** Hears of a commit that was made. */
  readonly onSaved: (made: Committed) => void;
  /** The person takes the repository's file in place of their own text: the page reads it again. */
  readonly onTheirs: () => void;
};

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

/** mark is a short name for a text (FNV-1a): not a proof of anything, only the same for the same text. */
function mark(text: string): string {
  let hash = 0x811c9dc5;
  for (let i = 0; i < text.length; i += 1) {
    hash = Math.imul(hash ^ text.charCodeAt(i), 0x01000193) >>> 0;
  }
  return hash.toString(16).padStart(8, "0");
}

function CommitDialog({
  name,
  at,
  read,
  text,
  save,
  onSaved,
  onClose,
}: {
  readonly name: string;
  readonly at: FileAt;
  readonly read: string;
  readonly text: string;
  readonly save: SaveTarget;
  readonly onSaved: (made: Committed, text: string) => void;
  readonly onClose: () => void;
}) {
  const { saving, target } = save;
  // The change is in the branch's name: another change asks for another branch, and the same change asked twice for the same one.
  const proposed = `pipeline/${name}-${mark(`${save.commit}\n${text}`)}`;
  return (
    <Dialog title="Save the change" onClose={onClose}>
      <CommitPanel
        saving={saving}
        branch={at.branch}
        target={target}
        path={at.path}
        text={text}
        version={{ blob: at.blob, base: save.commit }}
        message={`${name}: change the pipeline`}
        proposed={proposed}
        first={at.branch === target ? "new" : "same"}
        label="Commit"
        read={read}
        takeWords="Take theirs and drop mine"
        onMade={onSaved}
        onTake={() => {
          onClose();
          save.onTheirs();
        }}
        onCancel={onClose}
      />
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
  refused,
  onSaved,
  onDiscard,
}: {
  readonly name: string;
  readonly at: FileAt;
  readonly saved: string;
  readonly text: string;
  readonly before: Outline | null;
  readonly after: Outline | null;
  readonly save: SaveTarget | undefined;
  /** The server refuses the text as it stands. */
  readonly refused: boolean;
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
          <Button kind="quiet" onClick={() => setSeeing(!seeing)} expanded={seeing}>
            See the change
          </Button>
          <Button kind="quiet" onClick={onDiscard}>
            Discard
          </Button>
          {save === undefined ? null : (
            <Button kind="primary" onClick={() => setCommitting(true)} disabled={refused}>
              Save…
            </Button>
          )}
        </span>
      </section>
      {save !== undefined && refused ? (
        <p role="note" className="muted">
          The server refuses this file, so a run of it would fail. Fix the lines named above, then save.
        </p>
      ) : null}
      {seeing ? <ChangeView before={before} after={after} saved={saved} text={text} /> : null}
      {committing && save !== undefined ? (
        <CommitDialog
          name={name}
          at={at}
          read={saved}
          text={text}
          save={save}
          onClose={() => setCommitting(false)}
          onSaved={(made, committed) => {
            setCommitting(false);
            setSeeing(false);
            onSaved(committed);
            save.onSaved(made);
          }}
        />
      ) : null}
    </>
  );
}

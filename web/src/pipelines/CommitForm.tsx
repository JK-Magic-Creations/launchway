import { useState } from "react";
import { Failure } from "../access/Failure.tsx";
import { ApiError } from "../api/http.ts";
import { Button } from "../kit/Button.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { Stack } from "../kit/layout.tsx";
import { SelectField } from "../kit/SelectField.tsx";
import { TextField } from "../kit/TextField.tsx";
import { lineDiff } from "./review.ts";
import { commitWords, type Held, isConflict, type Made, type NewCommit, type Saving } from "./saving.ts";

/** Where a commit is asked to go: on the branch that was read, or on a new one with a pull request. */
type Where = "new" | "same";

/** What the person chose in the save panel. */
type Choices = {
  readonly where: Where;
  readonly setWhere: (w: Where) => void;
  readonly branch: string;
  readonly setBranch: (b: string) => void;
  readonly message: string;
  readonly setMessage: (m: string) => void;
};

function useChoices(message: string, branch: string, first: Where): Choices {
  const [where, setWhere] = useState<Where>(first);
  const [typed, setBranch] = useState<string | null>(null);
  const [said, setMessage] = useState<string | null>(null);
  return { where, setWhere, branch: typed ?? branch, setBranch, message: said ?? message, setMessage };
}

function ChoiceFields({
  choices,
  branch,
  target,
}: {
  readonly choices: Choices;
  /** The branch the file was read from. */
  readonly branch: string;
  /** The branch a pull request is proposed into. */
  readonly target: string;
}) {
  return (
    <>
      <SelectField<Where>
        label="Where to commit"
        value={choices.where}
        onChange={choices.setWhere}
        choices={[
          {
            value: "same",
            label: branch === target ? `On ${branch}` : `On ${branch}, proposed for ${target}`,
          },
          { value: "new", label: "New branch with a pull request" },
        ]}
      />
      {choices.where === "new" ? (
        <TextField label="New branch name" value={choices.branch} onChange={choices.setBranch} maxLength={255} />
      ) : null}
      <TextField label="Commit message" value={choices.message} onChange={choices.setMessage} maxLength={256} />
    </>
  );
}

/** The fields of a commit that say where it goes. */
function destination(
  choices: Choices,
  branch: string,
  target: string,
): Pick<NewCommit, "branch" | "new_branch" | "title" | "pull_request"> {
  const title = choices.message.trim();
  if (choices.where === "new") {
    return { branch, new_branch: choices.branch.trim(), title, pull_request: { target_branch: target } };
  }
  return branch === target ? { branch, title } : { branch, title, pull_request: { target_branch: target } };
}

/** Whether the panel holds enough to commit. */
const ready = (c: Choices): boolean => c.message.trim() !== "" && (c.where === "same" || c.branch.trim() !== "");

function Difference({ label, from, to }: { readonly label: string; readonly from: string; readonly to: string }) {
  const lines = lineDiff(from, to)
    .map((l, n) => ({ ...l, id: `theirs-${n}` }))
    .filter((l) => l.kind !== "same");
  return (
    <section aria-label={label}>
      <h3>{label}</h3>
      {lines.length === 0 ? (
        <p className="muted">No line differs.</p>
      ) : (
        <pre className="file-view">
          {lines.map((l) => (
            <span key={l.id} className={l.kind === "add" ? "line add" : "line del"}>
              {l.kind === "add" ? "+ " : "- "}
              {l.text}
              {"\n"}
            </span>
          ))}
        </pre>
      )}
    </section>
  );
}

/** Theirs says that the file changed after it was read, shows both changes, and asks which text stands. Nothing is written until
 * the person answers. */
function Theirs({
  path,
  branch,
  theirs,
  read,
  mine,
  busy,
  takeWords,
  keepWords,
  onKeep,
  onTake,
}: {
  readonly path: string;
  readonly branch: string;
  /** The file as the branch holds it now, or null when it was deleted. */
  readonly theirs: Held | null;
  /** The text this page started from, or nothing for a file the page meant to add. */
  readonly read: string;
  readonly mine: string;
  readonly busy: boolean;
  readonly takeWords: string;
  /** What keeping one's own change is called; not offered when there is nothing left to apply it to. */
  readonly keepWords: string | null;
  readonly onKeep: () => void;
  readonly onTake: () => void;
}) {
  const [seeing, setSeeing] = useState(false);
  return (
    <div className="state error" role="alert">
      <h3>Someone else changed this file</h3>
      <p>
        {theirs === null
          ? `${path} is no longer on ${branch}.`
          : `${path} on ${branch} is not the file this page started from.`}{" "}
        Nothing was saved.
      </p>
      <div className="actions">
        {theirs === null ? null : (
          <Button onClick={() => setSeeing(!seeing)} expanded={seeing}>
            See theirs
          </Button>
        )}
        {keepWords === null ? null : (
          <Button onClick={onKeep} busy={busy}>
            {keepWords}
          </Button>
        )}
        <Button kind="quiet" onClick={onTake}>
          {takeWords}
        </Button>
      </div>
      {keepWords === null ? null : (
        <p className="muted">{keepWords} puts your change in a new commit over theirs. Theirs stays in the history.</p>
      )}
      {seeing && theirs !== null ? (
        <Stack gap="tight">
          <Difference label="What they changed" from={read} to={theirs.content} />
          <Difference label="What yours would change in theirs" from={theirs.content} to={mine} />
        </Stack>
      ) : null}
    </div>
  );
}

/** NotSaved says why a commit was not made. */
function NotSaved({ error, onBranch }: { readonly error: unknown; readonly onBranch: boolean }) {
  if (!(error instanceof ApiError)) {
    return <Failure error={error} />;
  }
  const words = commitWords(error, onBranch);
  return words === undefined ? <Failure error={error} /> : <ErrorState error={error} wording={words} />;
}

/** What one change to one file is: its text now, and the version of it that was read (none for a file that is added). */
type Version = { readonly blob?: string | undefined; readonly base?: string | undefined };

type State =
  | { readonly at: "asking" }
  | { readonly at: "failed"; readonly error: unknown }
  | { readonly at: "conflict"; readonly theirs: Held | null };

/** What became of a commit that was made: the answer, and when it was asked for. */
export type Committed = { readonly made: Made; readonly at: number };

type Asked = {
  readonly saving: Saving;
  /** The branch the file was read from, and the one a pull request is proposed into. */
  readonly branch: string;
  readonly target: string;
  readonly path: string;
  readonly text: string;
  readonly version?: Version | undefined;
  /** The commit removes the file instead of writing text to it. */
  readonly remove?: boolean;
  readonly onMade: (c: Committed, text: string) => void;
};

/** The change one commit makes to the file: its removal, its new text over the version read, or the adding of it. */
function editOf(path: string, text: string, blob: string | undefined, remove: boolean): NewCommit["changes"][number] {
  if (blob === undefined) {
    return { action: "add", path, text };
  }
  return remove ? { action: "delete", path, blob } : { action: "update", path, text, blob };
}

/** useCommit sends the commit of one file. A file changed since it was read is never written over unasked: the branch is looked at
 * first when the commit is to start a new branch (which the server would make from the old version without a word), and the server
 * answers a conflict for a commit on the branch itself. */
function useCommit({ saving, branch, target, path, text, version, remove = false, onMade }: Asked) {
  const [state, setState] = useState<State>({ at: "asking" });
  const [busy, setBusy] = useState(false);
  /** Says what a refused commit was refused for. A file that is there when it was to be added is refused as a rule, not as a
   * conflict, so the branch is looked at for it. */
  const refused = async (error: unknown, added: boolean) => {
    const taken = added && error instanceof ApiError && error.status === 422;
    if (!(taken || isConflict(error))) {
      setState({ at: "failed", error });
      return;
    }
    const theirs = await saving.read(branch, path);
    setState(theirs === null && taken ? { at: "failed", error } : { at: "conflict", theirs });
  };
  /** Whether a new branch would start from a version that is no longer the branch's: the server would not say. */
  const overtaken = async (choices: Choices, blob: string | undefined) => {
    if (choices.where === "same" || blob === undefined) {
      return false;
    }
    const now = await saving.read(branch, path);
    if (now?.blob === blob) {
      return false;
    }
    setState({ at: "conflict", theirs: now });
    return true;
  };
  /** Commits the text over the version read, or, given theirs, over the one the branch holds now. */
  const send = async (choices: Choices, theirs?: Held | null) => {
    const over = theirs === undefined ? (version ?? {}) : { blob: theirs?.blob, base: theirs?.commit };
    setBusy(true);
    try {
      if (await overtaken(choices, over.blob)) {
        return;
      }
      const base = over.base ?? (await saving.head(branch));
      const edit = editOf(path, text, over.blob, remove);
      const at = Date.now();
      const made = await saving.commit({
        ...destination(choices, branch, target),
        ...(base === undefined ? {} : { base }),
        changes: [edit],
      });
      onMade({ made, at }, text);
    } catch (error) {
      await refused(error, over.blob === undefined).catch((again: unknown) => setState({ at: "failed", error: again }));
    } finally {
      setBusy(false);
    }
  };
  return { state, busy, send };
}

/** CommitPanel asks where a commit goes and with what message, sends it, and, when someone else changed the file, asks which text
 * stands. */
export function CommitPanel({
  message,
  proposed,
  first,
  label,
  read,
  takeWords,
  busy = false,
  onTake,
  onCancel,
  ...asked
}: Asked & {
  /** The message and the branch name filled in, and where the commit goes unless the person says otherwise. */
  readonly message: string;
  readonly proposed: string;
  readonly first: Where;
  readonly label: string;
  /** The text the page started from. */
  readonly read: string;
  readonly takeWords: string;
  readonly busy?: boolean;
  readonly onTake: () => void;
  readonly onCancel?: () => void;
}) {
  const choices = useChoices(message, proposed, first);
  const commit = useCommit(asked);
  const { state } = commit;
  const sending = commit.busy || busy;
  return (
    <>
      <ChoiceFields choices={choices} branch={asked.branch} target={asked.target} />
      {state.at === "failed" ? <NotSaved error={state.error} onBranch={choices.where === "same"} /> : null}
      {state.at === "conflict" ? (
        <Theirs
          path={asked.path}
          branch={asked.branch}
          theirs={state.theirs}
          read={read}
          mine={asked.text}
          busy={sending}
          takeWords={takeWords}
          keepWords={asked.remove === true ? (state.theirs === null ? null : "Delete it anyway") : "Keep mine"}
          onKeep={() => void commit.send(choices, state.theirs)}
          onTake={onTake}
        />
      ) : null}
      <div className="actions foot">
        {state.at === "conflict" ? null : (
          <Button kind="primary" onClick={() => void commit.send(choices)} busy={sending} disabled={!ready(choices)}>
            {label}
          </Button>
        )}
        {onCancel === undefined ? null : <Button onClick={onCancel}>Cancel</Button>}
      </div>
    </>
  );
}

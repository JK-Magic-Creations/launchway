import { useState } from "react";
import { Failure, type Wording } from "../access/Failure.tsx";
import { useAction } from "../app/useAction.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { FocusHere } from "../kit/FocusHere.tsx";
import { Stack } from "../kit/layout.tsx";
import { TextAreaField } from "../kit/TextAreaField.tsx";
import { TextField } from "../kit/TextField.tsx";
import type { Blocker, Mergeability, MergeMethod, MergeRequest } from "./merge.ts";
import { Name } from "./Name.tsx";

const methodWords: Readonly<Record<MergeMethod, string>> = {
  merge: "Merge commit",
  squash: "Squash",
  rebase: "Rebase",
};

const whoseWords: Readonly<Record<Blocker["whose"], string>> = {
  author: "For the author",
  reviewers: "For the reviewers",
  machine: "Running by itself",
};

const stateTitles: Readonly<Record<Mergeability["state"], string>> = {
  ready: "Ready to merge",
  waiting: "Waiting",
  blocked: "Blocked",
  checking: "Being looked at",
  merged: "Merged",
  closed: "Closed",
};

const refusedWording: Wording = {
  conflict: {
    title: "It was not merged",
    advice: "Nothing changed. The server says why below. Look again before you try once more.",
  },
};

/** What the rules still want, each in the server's own words, by who has to act. */
function Wants({ blockers }: { readonly blockers: readonly Blocker[] }) {
  if (blockers.length === 0) {
    return <p>Nothing is in the way.</p>;
  }
  return (
    <ul className="plain wants" aria-label="What it still needs">
      {blockers.map((b) => (
        <li key={`${b.code} ${b.text}`}>
          {b.text} <span className="muted">({whoseWords[b.whose]})</span>
        </li>
      ))}
    </ul>
  );
}

function Conflicts({ files, more }: { readonly files: readonly string[]; readonly more: boolean }) {
  return files.length === 0 ? null : (
    <section aria-label="Conflicts">
      <p role="note">
        <strong>The branches change the same lines.</strong> Merge the target branch into yours, put the lines right and
        push. These files conflict:
      </p>
      <ul>
        {files.map((f) => (
          <li key={f}>
            <code>
              <Name>{f}</Name>
            </code>
          </li>
        ))}
      </ul>
      {more ? <p className="muted">And more than are listed.</p> : null}
    </section>
  );
}

function How({
  merge,
  title,
  onMerge,
  onAgain,
}: {
  readonly onAgain: () => void;
  readonly merge: Mergeability;
  readonly title: string;
  readonly onMerge: (request: MergeRequest) => Promise<void>;
}) {
  const [method, setMethod] = useState<MergeMethod>(merge.default_method);
  const [subject, setSubject] = useState(title);
  const [body, setBody] = useState("");
  const [drop, setDrop] = useState(false);
  const action = useAction();
  const request: MergeRequest = {
    head: merge.head,
    method,
    delete_branch: drop,
    ...(method === "rebase" ? {} : { title: subject, ...(body === "" ? {} : { body }) }),
  };
  return (
    <Stack gap="tight">
      <FilterTabs<MergeMethod>
        label="How to merge"
        value={method}
        onChange={setMethod}
        options={merge.methods.map((m) => ({ id: m, label: methodWords[m] }))}
      />
      {method === "rebase" ? (
        <p className="muted">Each commit is put on top of the target as it is.</p>
      ) : (
        <>
          <TextField label="Commit title" value={subject} onChange={setSubject} maxLength={256} />
          <TextAreaField label="Commit message" hint="Optional." value={body} onChange={setBody} rows={3} />
        </>
      )}
      <label className="viewed-mark">
        <input type="checkbox" checked={drop} onChange={(e) => setDrop(e.target.checked)} /> Delete the branch after it
        is merged
      </label>
      {action.error === null ? null : (
        <FocusHere>
          <Failure
            error={action.error}
            wording={refusedWording}
            action={<Button onClick={onAgain}>Look again</Button>}
          />
        </FocusHere>
      )}
      <div className="actions">
        <Button kind="primary" busy={action.busy} onClick={() => void action.run(() => onMerge(request))}>
          Merge pull request
        </Button>
      </div>
    </Stack>
  );
}

/** MergeBox says whether it can be merged, what is in the way, and merges it. It offers no button the server would refuse. */
export function MergeBox({
  merge,
  title,
  onMerge,
  onAgain,
}: {
  readonly merge: Mergeability;
  /** Reads the pull request and this again. */
  readonly onAgain: () => void;
  /** The pull request's title, which the commit's title starts as. */
  readonly title: string;
  readonly onMerge: (request: MergeRequest) => Promise<void>;
}) {
  const over = merge.state === "merged" || merge.state === "closed";
  return (
    <Card title={stateTitles[merge.state]}>
      <Stack>
        {over ? null : <Wants blockers={merge.blockers} />}
        {merge.state === "checking" ? (
          <>
            <p role="status">The server has not said yet. Look again in a moment.</p>
            <div className="actions">
              <Button onClick={onAgain}>Look again</Button>
            </div>
          </>
        ) : null}
        <Conflicts files={merge.conflicts} more={merge.conflicts_more} />
        {over || (merge.checks_judged && merge.checks_text === "") ? null : (
          <p role="note">{merge.checks_text === "" ? "Required checks are not judged yet." : merge.checks_text}</p>
        )}
        {over || merge.state === "checking" ? null : merge.can_merge ? (
          <How merge={merge} title={title} onMerge={onMerge} onAgain={onAgain} />
        ) : merge.state === "ready" ? (
          <p className="muted">You may not merge it: ask somebody who may.</p>
        ) : null}
      </Stack>
    </Card>
  );
}

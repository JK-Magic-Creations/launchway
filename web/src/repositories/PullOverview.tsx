import { lazy, Suspense, useEffect, useState } from "react";
import { Failure, type Wording } from "../access/Failure.tsx";
import { part } from "../app/lazyPart.tsx";
import { useAction } from "../app/useAction.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { FocusHere } from "../kit/FocusHere.tsx";
import { warnBeforeLeaving } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Stack } from "../kit/layout.tsx";
import { TextAreaField } from "../kit/TextAreaField.tsx";
import { TextField } from "../kit/TextField.tsx";
import type { Pulls, VersionedPull } from "./pulls.ts";

// How the words are drawn is loaded when there are words to draw.
const Markdown = lazy(() => part(import("./Markdown.tsx")).then((m) => ({ default: m.Markdown })));

const changedWording: Wording = {
  precondition_failed: {
    title: "Someone else changed this pull request",
    advice: "Nothing was changed, and what you wrote is kept here. Read it again, then make your change.",
  },
};

const leave = "The description is not saved. Leave and lose your changes?";

/** What a change of a pull request does, and says once it is done. */
type Change = { readonly run: () => Promise<void>; readonly done: string };

type Shared = {
  readonly pulls: Pulls;
  readonly held: VersionedPull;
  /** Reads the pull request again, saying what was done. */
  readonly onChanged: (done: string) => void;
};

function useChange(onChanged: (done: string) => void) {
  const action = useAction();
  const make = (change: Change) =>
    action.run(async () => {
      await change.run();
      warnBeforeLeaving(null);
      onChanged(change.done);
    });
  return { ...action, make };
}

function Refused({ error, onAgain }: { readonly error: unknown; readonly onAgain: () => void }) {
  return error === null ? null : (
    <FocusHere>
      <Failure error={error} wording={changedWording} action={<Button onClick={onAgain}>Read it again</Button>} />
    </FocusHere>
  );
}

function Editing({ pulls, held, onChanged, onCancel }: Shared & { readonly onCancel: () => void }) {
  const { pull, etag } = held;
  const [title, setTitle] = useState(pull.title);
  const [body, setBody] = useState(pull.body);
  const change = useChange(onChanged);
  const changed = title !== pull.title || body !== pull.body;
  useEffect(() => {
    warnBeforeLeaving(changed ? leave : null);
    return () => warnBeforeLeaving(null);
  }, [changed]);
  return (
    <Stack>
      <TextField label="Title" value={title} onChange={setTitle} maxLength={256} />
      <TextAreaField label="Description" hint="Markdown." value={body} onChange={setBody} rows={10} />
      <Refused error={change.error} onAgain={() => onChanged("")} />
      <div className="actions">
        <Button
          kind="primary"
          busy={change.busy}
          disabled={!changed || title.trim() === ""}
          onClick={() =>
            void change.make({
              run: () => pulls.change(pull.number, { title: title.trim(), body }, etag),
              done: "Saved.",
            })
          }
        >
          Save
        </Button>
        <Button onClick={onCancel}>Cancel</Button>
      </div>
    </Stack>
  );
}

/** Description is the pull request's words, which a person who may write can change while it is open. */
export function Description({ mayWrite, ...shared }: Shared & { readonly mayWrite: boolean }) {
  const { pulls, held } = shared;
  const { pull } = held;
  const [editing, setEditing] = useState(false);
  return (
    <Card title="Description">
      {editing ? (
        <Editing {...shared} onCancel={() => setEditing(false)} />
      ) : (
        <Stack>
          {pull.body.trim() === "" ? (
            <p className="muted">No description.</p>
          ) : (
            <Suspense fallback={<Loading what="the description" />}>
              <Markdown text={pull.body} place={{ repository: pulls.repository, folder: "", folders: new Set() }} />
            </Suspense>
          )}
          {mayWrite && pull.state === "open" ? (
            <div className="actions">
              <Button onClick={() => setEditing(true)}>Edit title and description</Button>
            </div>
          ) : null}
        </Stack>
      )}
    </Card>
  );
}

/** What can be done with a pull request as it stands: nothing is offered that the server would refuse for its state. */
export function PullActions({ pulls, held, onChanged }: Shared) {
  const { pull, etag } = held;
  const change = useChange(onChanged);
  const [closing, setClosing] = useState(false);
  const draft = (next: boolean): Change => ({
    run: () => pulls.change(pull.number, { draft: next }, etag),
    done: next ? "It is a draft again." : "It is marked ready for review.",
  });
  if (pull.state !== "open" && pull.state !== "closed") {
    return null;
  }
  return (
    <Card title="Change">
      <Stack gap="tight">
        <Refused error={change.error} onAgain={() => onChanged("")} />
        {pull.state === "closed" ? (
          <div className="actions">
            <Button
              busy={change.busy}
              onClick={() => void change.make({ run: () => pulls.reopen(pull.number, etag), done: "Reopened." })}
            >
              Reopen
            </Button>
          </div>
        ) : closing ? (
          <fieldset className="confirm quiet">
            <legend>Close without merging?</legend>
            <p>The branches stay as they are, and it can be reopened.</p>
            <div className="actions">
              <Button
                busy={change.busy}
                onClick={() => void change.make({ run: () => pulls.close(pull.number, etag), done: "Closed." })}
              >
                Close it
              </Button>
              <Button onClick={() => setClosing(false)}>Keep it open</Button>
            </div>
          </fieldset>
        ) : (
          <div className="actions">
            <Button busy={change.busy} onClick={() => void change.make(draft(!pull.draft))}>
              {pull.draft ? "Mark ready for review" : "Back to draft"}
            </Button>
            <Button onClick={() => setClosing(true)}>Close pull request</Button>
          </div>
        )}
      </Stack>
    </Card>
  );
}

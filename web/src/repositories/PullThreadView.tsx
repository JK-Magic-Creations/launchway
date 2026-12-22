import { part } from "../app/lazyPart.tsx";
import { lazy, Suspense, useState } from "react";
import { Failure } from "../access/Failure.tsx";
import { useAction } from "../app/useAction.ts";
import { Button } from "../kit/Button.tsx";
import { FocusHere } from "../kit/FocusHere.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Stack } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { TextAreaField } from "../kit/TextAreaField.tsx";
import { Time } from "../kit/Time.tsx";
import { hasHidden } from "./code.ts";
import { HiddenNote, Name } from "./Name.tsx";
import type { PullComment, Pulls, PullThread } from "./pulls.ts";
import { personWords } from "./reviewWords.ts";
import { suggests } from "./suggestion.ts";
import { useKey } from "./useKey.ts";

const Markdown = lazy(() => part(import("./Markdown.tsx")).then((m) => ({ default: m.Markdown })));

export type ThreadContext = {
  readonly pulls: Pulls;
  readonly number: string;
  readonly head: string;
  readonly me: string | null;
  /** Whether the reader may write, and whether suggestions may still be applied. */
  readonly mayWrite: boolean;
  readonly open: boolean;
  readonly onChanged: (done: string) => void;
};

/** placeWords says where a thread stands, and whether the lines are still there. */
function placeWords(t: PullThread): string {
  const line = t.now?.line ?? t.line;
  return line === undefined ? "" : `, line ${line}`;
}

const applicable = (t: PullThread, c: PullComment, context: ThreadContext): boolean =>
  context.mayWrite &&
  context.open &&
  c.deleted_at === undefined &&
  t.side === "new" &&
  t.now?.state === "current" &&
  suggests(c.body);

function Written({
  thread,
  comment,
  context,
}: {
  readonly thread: PullThread;
  readonly comment: PullComment;
  readonly context: ThreadContext;
}) {
  const { pulls, number, me } = context;
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState(comment.body);
  const [deleting, setDeleting] = useState(false);
  const action = useAction();
  const run = (work: () => Promise<void>, done: string) =>
    action.run(async () => {
      await work();
      context.onChanged(done);
    });
  const mine = comment.writer === me && comment.deleted_at === undefined;
  return (
    <li className="comment">
      <p className="muted">
        {personWords(comment.writer, comment.writer_kind, me)} <Time at={comment.created_at} relative={true} />
        {comment.edited_at === undefined ? "" : ", edited"}
      </p>
      {comment.deleted_at !== undefined ? (
        <p className="muted">This comment was deleted.</p>
      ) : editing ? (
        <>
          <TextAreaField label="Change your comment" value={text} onChange={setText} rows={4} />
          <div className="actions">
            <Button
              kind="primary"
              busy={action.busy}
              disabled={text.trim() === ""}
              onClick={() => void run(() => pulls.editComment(number, thread.id, comment.id, text), "Saved.")}
            >
              Save comment
            </Button>
            <Button onClick={() => setEditing(false)}>Cancel</Button>
          </div>
        </>
      ) : (
        <>
          {hasHidden(comment.body) ? <HiddenNote what="name" /> : null}
          <Suspense fallback={<Loading what="the comment" />}>
            <Markdown text={comment.body} place={{ repository: pulls.repository, folder: "", folders: new Set() }} />
          </Suspense>
        </>
      )}
      {action.error === null ? null : (
        <FocusHere>
          <Failure error={action.error} />
        </FocusHere>
      )}
      <div className="actions">
        {applicable(thread, comment, context) ? (
          <Button
            busy={action.busy}
            onClick={() =>
              void run(
                () => pulls.apply(number, [comment.id], context.head),
                "Applied: it is a new commit on the branch.",
              )
            }
          >
            Apply suggestion
          </Button>
        ) : null}
        {mine && !editing && !deleting ? (
          <>
            <Button onClick={() => setEditing(true)}>Edit</Button>
            <Button onClick={() => setDeleting(true)}>Delete</Button>
          </>
        ) : null}
        {deleting ? (
          <>
            <Button
              busy={action.busy}
              onClick={() => void run(() => pulls.deleteComment(number, thread.id, comment.id), "Deleted.")}
            >
              Delete for good
            </Button>
            <Button onClick={() => setDeleting(false)}>Keep it</Button>
          </>
        ) : null}
      </div>
    </li>
  );
}

function Reply({ thread, context }: { readonly thread: PullThread; readonly context: ThreadContext }) {
  const [text, setText] = useState("");
  const action = useAction();
  const key = useKey({ thread: thread.id, text });
  const send = (work: () => Promise<void>, done: string) =>
    action.run(async () => {
      await work();
      context.onChanged(done);
    });
  return (
    <Stack gap="tight">
      <TextAreaField label="Reply" value={text} onChange={setText} rows={2} />
      {action.error === null ? null : (
        <FocusHere>
          <Failure error={action.error} />
        </FocusHere>
      )}
      <div className="actions">
        <Button
          busy={action.busy}
          disabled={text.trim() === ""}
          onClick={() => void send(() => context.pulls.reply(context.number, thread.id, text, key), "Replied.")}
        >
          Send reply
        </Button>
        <Button
          busy={action.busy}
          onClick={() =>
            void send(
              () => context.pulls.resolve(context.number, thread.id, !thread.resolved),
              thread.resolved ? "Opened again." : "Resolved.",
            )
          }
        >
          {thread.resolved ? "Open again" : "Resolve"}
        </Button>
      </div>
    </Stack>
  );
}

/** ThreadView is one thread: what it is about, what was said, and what can be answered. A resolved one is folded. */
export function ThreadView({ thread, context }: { readonly thread: PullThread; readonly context: ThreadContext }) {
  const [open, setOpen] = useState(!thread.resolved);
  const where = thread.path === undefined ? null : thread.path;
  return (
    <article
      className="thread"
      aria-label={where === null ? "Comment thread" : `Thread on ${where}${placeWords(thread)}`}
    >
      <div className="thread-head">
        {where === null ? null : (
          <code>
            <Name>{where}</Name>
            {placeWords(thread)}
          </code>
        )}
        {thread.now?.state === "outdated" ? <Pill tone="neutral">Outdated: the lines changed</Pill> : null}
        {thread.resolved ? (
          <>
            <Pill tone="neutral">Resolved</Pill>
            <Button expanded={open} onClick={() => setOpen(!open)}>
              {open ? "Hide" : "Show"}
            </Button>
          </>
        ) : null}
      </div>
      {open ? (
        <>
          {thread.lines === undefined || thread.lines === "" ? null : (
            <pre className="thread-lines">{thread.lines}</pre>
          )}
          <ul className="plain">
            {thread.comments.map((c) => (
              <Written key={c.id} thread={thread} comment={c} context={context} />
            ))}
          </ul>
          {context.mayWrite ? <Reply thread={thread} context={context} /> : null}
        </>
      ) : null}
    </article>
  );
}

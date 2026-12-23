import { lazy, Suspense, useCallback } from "react";
import { part } from "../app/lazyPart.tsx";
import { useRead } from "../app/useRead.ts";
import { Card } from "../kit/Card.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Stack } from "../kit/layout.tsx";
import { Time } from "../kit/Time.tsx";
import { hasHidden } from "./code.ts";
import { HiddenNote } from "./Name.tsx";
import { NewComment } from "./PullNewComment.tsx";
import { type ThreadContext, ThreadView } from "./PullThreadView.tsx";
import type { PullReview, Pulls, PullThread } from "./pulls.ts";
import { dismissedWords, personWords, verdictWords } from "./reviewWords.ts";
import { Failed } from "./shared.tsx";

const Markdown = lazy(() => part(import("./Markdown.tsx")).then((m) => ({ default: m.Markdown })));

type Entry =
  | { readonly at: string; readonly review: PullReview; readonly thread?: never }
  | { readonly at: string; readonly thread: PullThread; readonly review?: never };

/** A review that only comments and says nothing is told by its comments. */
const worthShowing = (r: PullReview) => r.verdict !== "comment" || r.body !== "";

function ReviewEntry({ review, context }: { readonly review: PullReview; readonly context: ThreadContext }) {
  return (
    <article className="thread" aria-label="Review">
      <p>
        <strong>{personWords(review.reviewer, review.reviewer_kind, context.me)}</strong>:{" "}
        {verdictWords[review.verdict].toLowerCase()} <Time at={review.created_at} relative={true} />
        {review.for_head ? "" : " (of an older commit)"}
      </p>
      {review.body === "" ? null : (
        <>
          {hasHidden(review.body) ? <HiddenNote what="name" /> : null}
          <Suspense fallback={<Loading what="the review" />}>
            <Markdown
              text={review.body}
              place={{ repository: context.pulls.repository, folder: "", folders: new Set() }}
            />
          </Suspense>
        </>
      )}
      {review.dismissed === undefined ? null : <p className="muted">{dismissedWords(review.dismissed, context.me)}</p>}
    </article>
  );
}

async function talk(pulls: Pulls, number: string, signal: AbortSignal) {
  const [threads, reviews] = await Promise.all([pulls.threads(number, signal), pulls.reviews(number, signal)]);
  const entries: Entry[] = [
    ...threads.items.map((thread) => ({ at: thread.created_at, thread })),
    ...reviews.items.filter(worthShowing).map((review) => ({ at: review.created_at, review })),
  ].sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
  return { entries, more: threads.more || reviews.more };
}

/** Conversation is everything said about a pull request, oldest first, and the box to say more. */
export function Conversation({ context }: { readonly context: ThreadContext }) {
  const { pulls, number } = context;
  const read = useRead(useCallback((signal: AbortSignal) => talk(pulls, number, signal), [pulls, number]));
  return (
    <Card title="Conversation">
      {read.state === "loading" ? <Loading what="the conversation" /> : null}
      {read.state === "failed" ? <Failed error={read.error} what="The conversation" /> : null}
      {read.state === "done" ? (
        <Stack>
          {read.value.entries.length === 0 ? <p className="muted">Nothing has been said yet.</p> : null}
          {read.value.entries.map((e) =>
            e.thread === undefined ? (
              <ReviewEntry key={e.review.id} review={e.review} context={context} />
            ) : (
              <ThreadView key={e.thread.id} thread={e.thread} context={context} />
            ),
          )}
          {read.value.more ? (
            <p role="note" className="muted">
              There is more than is shown here: only the oldest threads and reviews are read.
            </p>
          ) : null}
          {context.mayWrite ? <NewComment context={context} /> : null}
        </Stack>
      ) : null}
    </Card>
  );
}

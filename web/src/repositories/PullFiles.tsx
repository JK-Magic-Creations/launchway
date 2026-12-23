import { lazy, Suspense, useCallback, useState } from "react";
import { Failure } from "../access/Failure.tsx";
import { part } from "../app/lazyPart.tsx";
import { useAction } from "../app/useAction.ts";
import { useRead } from "../app/useRead.ts";
import { Card } from "../kit/Card.tsx";
import { FocusHere } from "../kit/FocusHere.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Stack } from "../kit/layout.tsx";
import type { Reviewing } from "./Changes.tsx";
import { NewComment, type Spot } from "./PullNewComment.tsx";
import { Owners } from "./PullOwners.tsx";
import { type ThreadContext, ThreadView } from "./PullThreadView.tsx";
import type { PullChanges, PullThread } from "./pulls.ts";
import { Failed } from "./shared.tsx";
import type { CodeSource } from "./source.ts";

// The view of a change is loaded when the files are first looked at.
const Changes = lazy(() => part(import("./Changes.tsx")).then((m) => ({ default: m.Changes })));

const count = (n: number, one: string) => `${n.toLocaleString("en-US")} ${one}${n === 1 ? "" : "s"}`;

/** Totals is how much a pull request changes. */
export function Totals({ changes }: { readonly changes: PullChanges }) {
  return (
    <p>
      {count(changes.files.length, "file")}, {count(changes.additions, "line")} added and {changes.deletions} removed.
    </p>
  );
}

/** Where a thread stands on the lines shown: only one whose lines are still there is drawn beside them. */
const placedAt = (t: PullThread, path: string, side: "old" | "new", line: number): boolean =>
  t.path === path && t.side === side && t.now?.state === "current" && (t.now.line ?? t.line) === line;

function Shown({
  changes,
  source,
  context,
  threads,
}: {
  readonly changes: PullChanges;
  readonly source: CodeSource;
  readonly context: ThreadContext;
  readonly threads: readonly PullThread[];
}) {
  const { pulls, number, mayWrite } = context;
  const [spot, setSpot] = useState<Spot | null>(null);
  const [marks, setMarks] = useState<Readonly<Record<string, boolean>>>({});
  const action = useAction();
  const patchOf = useCallback(
    (path: string, signal: AbortSignal) => pulls.patch(number, path, signal),
    [pulls, number],
  );
  const fileOf = (path: string) => changes.files.find((f) => f.path === path);
  const review: Reviewing = {
    viewedOf: (path) => {
      const mark = marks[path];
      if (mark !== undefined) {
        return mark ? "viewed" : "no";
      }
      const state = fileOf(path)?.viewed;
      return state === "changed" ? "changed" : state === "yes" ? "viewed" : "no";
    },
    onViewed: mayWrite
      ? (path, viewed) => {
          setMarks((m) => ({ ...m, [path]: viewed }));
          void action.run(async () => {
            await pulls.viewed(number, { path, viewed, change: fileOf(path)?.change ?? "" });
          });
        }
      : undefined,
    notesOf: (path) => ({
      add: mayWrite ? (side, line, text) => setSpot({ path, side, line, text }) : undefined,
      under: (side, line) => {
        const here = threads.filter((t) => placedAt(t, path, side, line));
        const writing = spot !== null && spot.path === path && spot.side === side && spot.line === line;
        return here.length === 0 && !writing ? null : (
          <Stack gap="tight">
            {here.map((t) => (
              <ThreadView key={t.id} thread={t} context={context} />
            ))}
            {writing ? <NewComment context={context} spot={spot} onClose={() => setSpot(null)} /> : null}
          </Stack>
        );
      },
    }),
  };
  return (
    <>
      {action.error === null ? null : (
        <FocusHere>
          <Failure error={action.error} />
        </FocusHere>
      )}
      <Suspense fallback={<Loading what="the files" />}>
        <Changes
          source={source}
          repository={pulls.repository}
          base={changes.base}
          head={changes.head}
          files={changes.files}
          truncated={changes.files_truncated}
          patchOf={patchOf}
          review={review}
        />
      </Suspense>
    </>
  );
}

/** PullFiles is what a pull request changes, with what was said on its lines. */
export function PullFiles({
  changes,
  source,
  context,
}: {
  readonly changes: PullChanges;
  readonly source: CodeSource;
  readonly context: ThreadContext;
}) {
  const { pulls, number } = context;
  const read = useRead(useCallback((signal: AbortSignal) => pulls.threads(number, signal), [pulls, number]));
  const viewed = changes.files.filter((f) => f.viewed === "yes").length;
  return (
    <Card title="Files changed">
      <Totals changes={changes} />
      {viewed === 0 ? null : (
        <p className="muted">
          You have viewed {viewed} of {count(changes.files.length, "file")}.
        </p>
      )}
      <Owners owners={changes.owners} />
      {read.state === "failed" ? <Failed error={read.error} what="The comments on the lines" /> : null}
      <Shown
        changes={changes}
        source={source}
        context={context}
        threads={read.state === "done" ? read.value.items : []}
      />
    </Card>
  );
}

import { useCallback } from "react";
import { useRead } from "../app/useRead.ts";
import { Card } from "../kit/Card.tsx";
import { Loading } from "../kit/Loading.tsx";
import { MergeBox } from "./MergeBox.tsx";
import type { MergeMade, MergeRequest } from "./merge.ts";
import type { Pulls } from "./pulls.ts";
import { Failed } from "./shared.tsx";

/** What is said once it is merged, with why the branch is still there when it was to go. */
const said = (made: MergeMade): string =>
  made.branch_kept === undefined ? "Merged." : `Merged. The branch was kept: ${made.branch_kept}`;

/** PullMerge asks the server whether the pull request can be merged and merges it. */
export function PullMerge({
  pulls,
  number,
  title,
  onChanged,
}: {
  readonly pulls: Pulls;
  readonly number: string;
  readonly title: string;
  readonly onChanged: (done: string) => void;
}) {
  const read = useRead(useCallback((signal: AbortSignal) => pulls.mergeability(number, signal), [pulls, number]));
  if (read.state !== "done") {
    return (
      <Card title="Merge">
        {read.state === "loading" ? (
          <Loading what="whether it can be merged" />
        ) : (
          <Failed error={read.error} what="Whether it can be merged" />
        )}
      </Card>
    );
  }
  const merge = async (request: MergeRequest) => {
    onChanged(said(await pulls.merge(number, request)));
  };
  return <MergeBox merge={read.value} title={title} onMerge={merge} onAgain={() => onChanged("")} />;
}

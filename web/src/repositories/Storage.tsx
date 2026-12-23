import { Failure } from "../access/Failure.tsx";
import { csrf, memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { useAction } from "../app/useAction.ts";
import { Button } from "../kit/Button.tsx";
import { Stack } from "../kit/layout.tsx";
import { keepShown, usePoller } from "../pipelines/poll.ts";
import type { CodeSource } from "./source.ts";

/** How often a repository that is being made is read again, in milliseconds. It is usually there within a second. */
const madeEvery = 1000;

/** Storage is what stands in place of a repository's code until the Git server has made it: it reads the repository again while it is
 * being made and hands each read on, so that the page moves on by itself, and offers to ask again for one that was not made. */
export function Storage({
  slug,
  source,
  repo,
  mayChange,
  onRead,
}: {
  readonly slug: string;
  readonly source: CodeSource;
  readonly repo: Schemas["GitRepository"];
  readonly mayChange: boolean;
  readonly onRead: (repo: Schemas["GitRepository"]) => void;
}) {
  const action = useAction();
  const preparing = repo.storage === "preparing";
  usePoller(
    async (signal) => {
      const read = await source.repository(signal);
      onRead(read);
      return read.storage === "preparing" ? madeEvery : "stop";
    },
    preparing,
    madeEvery,
    keepShown,
  );
  const again = () =>
    void action.run(async (signal) => {
      const { data } = await memberCall(
        "gitPrepareRepository",
        { path: { organization: slug, repository: repo.name }, headers: csrf, body: {} },
        signal,
      );
      onRead(data);
    });
  return (
    <Stack>
      <p role="status">
        <strong>{preparing ? "Being made" : "Not made"}</strong> {repo.storage_detail}
      </p>
      {action.error === null ? null : <Failure error={action.error} />}
      {preparing || !mayChange ? null : (
        <div className="actions">
          <Button kind="primary" busy={action.busy} onClick={again}>
            Try again
          </Button>
        </div>
      )}
    </Stack>
  );
}

/** notMade says the repository has no code to show yet. */
export function notMade(repo: Schemas["GitRepository"]): boolean {
  return repo.storage === "preparing" || repo.storage === "failed";
}

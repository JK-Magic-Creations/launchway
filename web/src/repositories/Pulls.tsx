import { useMemo } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import { useMayChange } from "../app/viewer.ts";
import { EmptyState } from "../kit/EmptyState.tsx";
import type { RepositoryView } from "./addresses.ts";
import { PullList } from "./PullList.tsx";
import { PullNew } from "./PullNew.tsx";
import { PullPage } from "./PullPage.tsx";
import { serverPulls } from "./pulls.ts";
import type { CodeSource } from "./source.ts";

/** PullsScreen is the Pull requests tab of a repository: the list, one pull request, or the writing of a new one. */
export function PullsScreen({
  slug,
  source,
  repo,
  view,
}: {
  readonly slug: string;
  readonly source: CodeSource;
  readonly repo: Schemas["GitRepository"];
  readonly view: RepositoryView;
}) {
  const pulls = useMemo(() => serverPulls(slug, repo.name), [slug, repo.name]);
  const mayWrite = useMayChange() && !repo.archived;
  if (view.pull !== undefined) {
    return (
      <PullPage
        key={view.pull}
        organization={slug}
        pulls={pulls}
        source={source}
        repo={repo}
        view={view}
        number={view.pull}
        mayWrite={mayWrite}
      />
    );
  }
  if (view.act === "new") {
    return mayWrite ? (
      <PullNew pulls={pulls} source={source} view={view} defaultBranch={repo.default_branch ?? ""} />
    ) : (
      <EmptyState title="You cannot open a pull request here">
        {repo.archived ? "The repository is archived." : "Your role reads this repository and does not change it."}
      </EmptyState>
    );
  }
  return <PullList pulls={pulls} which={view.which ?? "open"} mayOpen={mayWrite} />;
}

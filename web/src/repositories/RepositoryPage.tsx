import { useState } from "react";
import { useParam, useQuery } from "../app/router.ts";
import { useRead } from "../app/useRead.ts";
import { EmptyState } from "../kit/EmptyState.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { Facts } from "../kit/Facts.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Page } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { Tabs } from "../kit/Tabs.tsx";
import { projectAddress, projectsAddress } from "../projects/addresses.ts";
import { ProjectMark, SampleBadge } from "../projects/parts.tsx";
import { type RepositoryTab, repositoriesAddress, repositoryAddress, repositoryTabs } from "./addresses.ts";
import { BranchesTab } from "./BranchesTab.tsx";
import { CodeTab } from "./CodeTab.tsx";
import type { Repository } from "./model.ts";
import { PullsTab } from "./PullsTab.tsx";
import { repositoriesSource } from "./source.ts";

const tabWords: Readonly<Record<RepositoryTab, string>> = {
  code: "Code",
  pulls: "Pull requests",
  branches: "Branches",
};
const visibilityWords = { private: "Private", internal: "Internal", public: "Public" } as const;
const none = () => Promise.resolve<readonly Repository[] | null>(null);

function Clone({ repo }: { readonly repo: Repository }) {
  return (
    <details className="clone">
      <summary>Clone</summary>
      <div className="clone-panel">
        <Facts
          items={[
            { name: "HTTPS", value: <code>{repo.clone.https}</code> },
            { name: "SSH", value: <code>{repo.clone.ssh}</code> },
          ]}
        />
      </div>
    </details>
  );
}

function Content({ repo }: { readonly repo: Repository }) {
  const query = useQuery();
  const asked = query.get("tab");
  const tab = repositoryTabs.find((t) => t === asked) ?? "code";
  const [picked, setPicked] = useState(query.get("branch"));
  const branch =
    repo.branches.find((b) => b.name === picked) ?? repo.branches.find((b) => b.isDefault) ?? repo.branches[0];
  if (branch === undefined) {
    return <EmptyState title="This repository has no branch yet">Push one to see its code.</EmptyState>;
  }
  return (
    <Page
      crumbs={[
        ...(repo.product === null ? [] : [{ label: repo.product, to: projectsAddress }]),
        ...(repo.project === null ? [] : [{ label: repo.project.name, to: projectAddress(repo.project.id) }]),
        { label: "Repositories", to: repositoriesAddress },
      ]}
      here={repo.name}
      title={repo.name}
      lead={repo.summary}
      mark={<ProjectMark name={repo.name} mark="▤" large={true} />}
      badge={
        <>
          <Pill>{visibilityWords[repo.visibility]}</Pill>
          {repo.starred ? (
            <span className="starred">
              <Icon name="star" />
              <span className="visually-hidden">Starred</span>
            </span>
          ) : null}
          <SampleBadge />
        </>
      }
      actions={<Clone repo={repo} />}
    >
      <Tabs
        label={`${repo.name} sections`}
        current={tab}
        tabs={repositoryTabs.map((t) => ({
          id: t,
          label: tabWords[t],
          to: repositoryAddress(repo.name, t),
          ...(t === "pulls" ? { count: repo.pulls.length } : t === "branches" ? { count: repo.branches.length } : {}),
        }))}
      />
      {tab === "code" ? <CodeTab repo={repo} branch={branch} onBranch={setPicked} /> : null}
      {tab === "branches" ? <BranchesTab repo={repo} /> : null}
      {tab === "pulls" ? <PullsTab repo={repo} /> : null}
    </Page>
  );
}

/** RepositoryPage is one repository, in three screens: Code, Pull requests and Branches. What they show beyond the repository's name
 * and visibility has no server operation yet, so the page is part of a build only with sample data on. */
export function RepositoryPage() {
  const name = useParam("repository");
  const source = repositoriesSource();
  const read = useRead(source === null ? none : source.repositories);
  if (read.state === "loading") {
    return <Loading what="the repository" />;
  }
  if (read.state === "failed") {
    return <ErrorState error={read.error} />;
  }
  const repo = read.value?.find((r) => r.name === name);
  return repo === undefined ? (
    <Page title="Repository not found">
      <EmptyState title="No repository has this name">
        <Link to={repositoriesAddress}>Back to all repositories</Link>.
      </EmptyState>
    </Page>
  ) : (
    <Content key={repo.name} repo={repo} />
  );
}

import { lazy, type ReactNode, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useOrganizationSlug } from "../access/memberSession.ts";
import { csrf, memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { ApiError } from "../api/http.ts";
import { part } from "../app/lazyPart.tsx";
import { useParam, useQueryString } from "../app/router.ts";
import { useAction } from "../app/useAction.ts";
import { useRead } from "../app/useRead.ts";
import { useMayChange } from "../app/viewer.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Page } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { Tabs } from "../kit/Tabs.tsx";
import { type RepositoryView, repositoriesAddress, viewAddress, viewOf } from "./addresses.ts";
import { orEmpty, serverCode } from "./code.ts";
import { NewMenu } from "./NewMenu.tsx";
import { ServerBranches } from "./ServerBranches.tsx";
import { ServerCode } from "./ServerCode.tsx";
import { ServerCommits } from "./ServerCommits.tsx";
import { notMade, Storage } from "./Storage.tsx";
import { Failed, type Standing, standingOf } from "./shared.tsx";
import type { CodeSource } from "./source.ts";

const visibilityWords = { private: "Private", internal: "Internal", public: "Public" } as const;
const tabWords = {
  code: "Code",
  pulls: "Pull requests",
  branches: "Branches",
  commits: "Commits",
  compare: "Compare",
  settings: "Settings",
} as const;

const FileChange = lazy(() => part(import("../pipelines/ServerPages.tsx")).then((m) => ({ default: m.FileChange })));
const PullsScreen = lazy(() => part(import("./Pulls.tsx")).then((m) => ({ default: m.PullsScreen })));
const Compare = lazy(() => part(import("./Compare.tsx")).then((m) => ({ default: m.Compare })));
const Settings = lazy(() => part(import("./Manage.tsx")).then((m) => ({ default: m.Settings })));

/** Landing is where the keyboard and a screen reader go when the screen inside a repository changes without the page changing: another
 * folder, ref or tab only changes the address's query, which the frame does not follow. It takes the focus on a change, never when the
 * page first appears (the frame has put it on the heading then). */
function Landing({
  place,
  label,
  children,
}: {
  readonly place: string;
  readonly label: string;
  readonly children: ReactNode;
}) {
  const here = useRef<HTMLDivElement>(null);
  const first = useRef(place);
  useEffect(() => {
    if (first.current !== place) {
      first.current = place;
      here.current?.focus();
    }
  }, [place]);
  return (
    <section ref={here} tabIndex={-1} className="focus-here" aria-label={label}>
      {children}
    </section>
  );
}

/** NoDefault says that the default branch has no commit and where the code is, so that nobody takes it for lost. */
function NoDefault({
  slug,
  repo,
  standing,
  mayWrite,
  onRead,
}: {
  readonly slug: string;
  readonly repo: Schemas["GitRepository"];
  readonly standing: Extract<Standing, { kind: "no_default" }>;
  readonly mayWrite: boolean;
  readonly onRead: (repo: Schemas["GitRepository"]) => void;
}) {
  const action = useAction();
  const make = () =>
    void action.run(async (signal) => {
      // Read only when pressed: the page stays inside its request budget (WD-71).
      const { readVersion } = await part(import("./version.ts"));
      const { etag } = await readVersion(slug, repo.name, signal);
      const { data } = await memberCall(
        "gitUpdateRepository",
        {
          path: { organization: slug, repository: repo.name },
          headers: { ...csrf, "If-Match": etag },
          body: { default_branch: standing.shown },
        },
        signal,
      );
      onRead(data);
    });
  return (
    <Card title={`${orEmpty(repo.default_branch)} has no commits yet`}>
      <p>
        {standing.only ? "The code is on " : "The newest other branch is "}
        <code>{standing.shown}</code>, shown below.
      </p>
      {mayWrite ? (
        <div className="actions">
          <Button onClick={make} busy={action.busy}>
            Make this the default branch
          </Button>
        </div>
      ) : null}
      {action.error instanceof ApiError ? <Failed error={action.error} what="The default branch" /> : null}
    </Card>
  );
}

/** Stood reads what the repository has before a screen of it: an empty one says how to push to it, and one whose default branch has no
 * commit shows the newest other branch and says so. */
function Stood({
  slug,
  source,
  repo,
  view,
  mayWrite,
  onRead,
  children,
}: {
  readonly slug: string;
  readonly source: CodeSource;
  readonly repo: Schemas["GitRepository"];
  readonly view: RepositoryView;
  readonly mayWrite: boolean;
  readonly onRead: (repo: Schemas["GitRepository"]) => void;
  readonly children: (view: RepositoryView, defaultBranch: string, standing: Standing["kind"]) => ReactNode;
}) {
  const branch = orEmpty(repo.default_branch);
  const read = useRead(useCallback((signal: AbortSignal) => standingOf(source, branch, signal), [source, branch]));
  if (read.state === "loading") {
    return <Loading what="the repository" />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what="The repository's list of branches" />;
  }
  const standing = read.value;
  const tab = view.tab ?? "code";
  if (standing.kind === "empty") {
    return tab === "code" ? (
      children(view, branch, standing.kind)
    ) : (
      <EmptyState title="This repository is empty">
        <Link to={viewAddress(repo.name)}>How to push to it</Link>
      </EmptyState>
    );
  }
  if (standing.kind !== "no_default") {
    return children(view, branch, standing.kind);
  }
  // A ref in the address is the reader's own choice; without one the newest other branch stands in for the default.
  const shown = view.ref === undefined && tab !== "branches" ? { ...view, ref: standing.shown } : view;
  return (
    <>
      <NoDefault slug={slug} repo={repo} standing={standing} mayWrite={mayWrite} onRead={onRead} />
      {children(shown, standing.shown, standing.kind)}
    </>
  );
}

function Sections({
  slug,
  source,
  repo,
  onRead,
}: {
  readonly slug: string;
  readonly source: CodeSource;
  readonly repo: Schemas["GitRepository"];
  readonly onRead: (repo: Schemas["GitRepository"]) => void;
}) {
  const search = useQueryString();
  const view = useMemo(() => viewOf(new URLSearchParams(search)), [search]);
  const tab = view.tab ?? "code";
  const clone = { https: repo.clone_https, ssh: repo.clone_ssh };
  const mayWrite = useMayChange() && !repo.archived;
  return (
    <>
      <Tabs
        label={`${repo.name} sections`}
        current={tab}
        tabs={(["code", "pulls", "branches", "commits", "compare", "settings"] as const).map((t) => ({
          id: t,
          label: tabWords[t],
          to: viewAddress(repo.name, { tab: t }),
        }))}
      />
      <Landing place={search} label={tabWords[tab]}>
        {tab === "code" && view.act !== undefined ? (
          <Suspense fallback={<Loading what="the editor" />}>
            <FileChange key={search} slug={slug} source={source} repo={repo} view={view} mayWrite={mayWrite} />
          </Suspense>
        ) : null}
        {/* One commit is read by its id, whatever the branches are. */}
        {tab === "commits" && view.commit !== undefined ? (
          <ServerCommits source={source} name={repo.name} defaultBranch={repo.default_branch} view={view} />
        ) : null}
        {(tab === "code" && view.act === undefined) ||
        tab === "branches" ||
        tab === "compare" ||
        (tab === "commits" && view.commit === undefined) ? (
          <Stood slug={slug} source={source} repo={repo} view={view} mayWrite={mayWrite} onRead={onRead}>
            {(shown, defaultBranch, standing) => {
              if (tab === "code") {
                return (
                  <ServerCode
                    source={source}
                    repo={repo}
                    view={shown}
                    clone={clone}
                    mayWrite={mayWrite}
                    standing={standing}
                  />
                );
              }
              if (tab === "branches") {
                return <ServerBranches source={source} name={repo.name} />;
              }
              if (tab === "commits") {
                return <ServerCommits source={source} name={repo.name} defaultBranch={defaultBranch} view={shown} />;
              }
              return (
                <Suspense fallback={<Loading what="the comparison" />}>
                  <Compare
                    source={source}
                    repository={repo.name}
                    defaultBranch={defaultBranch}
                    view={shown}
                    mayOpen={mayWrite}
                  />
                </Suspense>
              );
            }}
          </Stood>
        ) : null}
        {tab === "pulls" ? (
          <Suspense fallback={<Loading what="the pull requests" />}>
            <PullsScreen slug={slug} source={source} repo={repo} view={view} />
          </Suspense>
        ) : null}
        {tab === "settings" ? (
          <Suspense fallback={<Loading what="the settings" />}>
            <Settings slug={slug} name={repo.name} onRead={onRead} />
          </Suspense>
        ) : null}
      </Landing>
    </>
  );
}

/** newActions is the header's menu of new things, for a repository that can take them. */
function newActions(repo: Schemas["GitRepository"] | null, mayChange: boolean): { readonly actions?: ReactNode } {
  return repo === null || repo.archived || !mayChange || notMade(repo) ? {} : { actions: <NewMenu name={repo.name} /> };
}

/** Inside is what the page shows of a repository that has been read: its sections, or where its making stands. */
function Inside(props: {
  readonly slug: string;
  readonly source: CodeSource;
  readonly repo: Schemas["GitRepository"];
  readonly mayChange: boolean;
  readonly onRead: (repo: Schemas["GitRepository"]) => void;
}) {
  return notMade(props.repo) ? <Storage {...props} /> : <Sections {...props} />;
}

/** Loaded draws the one page the whole time the repository is read, so that its heading, where the frame has put the focus, is the same
 * heading when the repository has arrived. */
function Loaded({
  slug,
  name,
  source,
  onRetry,
}: {
  readonly slug: string;
  readonly name: string;
  readonly source: CodeSource;
  readonly onRetry: () => void;
}) {
  const read = useRead(source.repository);
  // What the settings read after a change is newer than what the page first read.
  const [changed, setChanged] = useState<Schemas["GitRepository"] | null>(null);
  const repo = changed ?? (read.state === "done" ? read.value : null);
  const mayChange = useMayChange();
  const title =
    read.state === "failed" && read.error.kind === "not_found" ? "Repository not found" : (repo?.name ?? name);
  return (
    <Page
      crumbs={[{ label: "Repositories", to: repositoriesAddress }]}
      here={title}
      title={title}
      {...newActions(repo, mayChange)}
      {...(repo === null
        ? {}
        : {
            ...(orEmpty(repo.default_branch) === "" ? {} : { lead: `Default branch ${repo.default_branch}.` }),
            badge: (
              <>
                <Pill>{visibilityWords[repo.visibility]}</Pill>
                {repo.archived ? <Pill>Archived</Pill> : null}
              </>
            ),
          })}
    >
      {read.state === "loading" ? <Loading what="the repository" /> : null}
      {read.state === "failed" ? (
        <Failed
          error={read.error}
          what="This repository"
          action={
            <>
              <Button onClick={onRetry}>Try again</Button>{" "}
              <Link to={repositoriesAddress}>Back to all repositories</Link>
            </>
          }
        />
      ) : null}
      {repo === null ? null : (
        <Inside slug={slug} source={source} repo={repo} mayChange={mayChange} onRead={setChanged} />
      )}
    </Page>
  );
}

function Reading({ slug, name }: { readonly slug: string; readonly name: string }) {
  const [round, setRound] = useState(0);
  const source = useMemo(() => serverCode(slug, name), [slug, name]);
  return <Loaded key={round} slug={slug} name={name} source={source} onRetry={() => setRound(round + 1)} />;
}

/** ServerRepository is one repository on real data: its name, who may read it and where to clone it, and its code, its branches and
 * tags, and its commits, each read from the server's own operations. */
export function ServerRepository() {
  const name = useParam("repository");
  const slug = useOrganizationSlug();
  if (slug === null) {
    return null;
  }
  return <Reading key={`${slug}/${name}`} slug={slug} name={name} />;
}

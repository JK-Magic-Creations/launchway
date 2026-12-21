import { useCallback, useState } from "react";
import { useOrganizationSlug } from "../access/memberSession.ts";
import { memberCall } from "../access/operatorCall.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { useKeyset } from "../app/useKeyset.ts";
import { useRead } from "../app/useRead.ts";
import { Button } from "../kit/Button.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Page, Row, Toolbar } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { SearchField } from "../kit/SearchField.tsx";
import { Time } from "../kit/Time.tsx";
import { SampleBadge } from "../projects/parts.tsx";
import { repositoryAddress } from "./addresses.ts";
import type { Repository } from "./model.ts";
import { repositoriesSource } from "./source.ts";

type Listed = Schemas["GitRepository"];
type Tab = "all" | "private" | "archived";

const visibilityWords = { private: "Private", internal: "Internal", public: "Public" } as const;

function RepoRow({ repo, extra }: { readonly repo: Listed; readonly extra: Repository | undefined }) {
  const body = (
    <>
      <span className="repo-main">
        <span className="repo-name">
          {repo.name} <Pill>{visibilityWords[repo.visibility]}</Pill>
          {repo.archived ? <Pill>Archived</Pill> : null}
        </span>
        <span className="repo-sub">
          {extra === undefined ? `Default branch ${repo.default_branch}` : extra.summary}
        </span>
      </span>
      <span className="repo-cell">{extra?.project?.name ?? <span className="repo-sub">No project</span>}</span>
      <span className="repo-cell">
        <Time at={repo.updated_at} relative={true} />
        <span className="repo-sub">last change</span>
      </span>
      <span className="repo-cell">
        {extra === undefined ? null : <Pill tone={extra.latest.tone}>{extra.latest.words}</Pill>}
        {extra === undefined ? null : <span className="repo-sub">latest pipeline</span>}
      </span>
    </>
  );
  return (
    <li>
      {extra === undefined ? (
        <Row columns={4}>{body}</Row>
      ) : (
        <Row columns={4} to={repositoryAddress(repo.name)}>
          {body}
        </Row>
      )}
    </li>
  );
}

function List({ slug, onRetry }: { readonly slug: string; readonly onRetry: () => void }) {
  const load = useCallback(
    async (cursor: string | undefined, signal: AbortSignal) => {
      const { data } = await memberCall(
        "gitListRepositories",
        { path: { organization: slug }, query: { ...(cursor === undefined ? {} : { cursor }), limit: 50 } },
        signal,
      );
      return { items: data.items, next: data.next_cursor };
    },
    [slug],
  );
  const read = useKeyset(load);
  const source = repositoriesSource();
  const extras = useRead(
    useCallback(
      (signal: AbortSignal) => (source === null ? Promise.resolve([]) : source.repositories(signal)),
      [source],
    ),
  );
  const [tab, setTab] = useState<Tab>("all");
  const [query, setQuery] = useState("");
  if (read.state === "loading") {
    return <Loading what="the repositories" />;
  }
  if (read.state === "failed") {
    return <ErrorState error={read.error} action={<Button onClick={onRetry}>Try again</Button>} />;
  }
  const items = read.items;
  const details = new Map((extras.state === "done" ? extras.value : []).map((r) => [r.name, r]));
  const live = items.filter((r) => !r.archived);
  const shown = items.filter(
    (r) =>
      (tab === "archived" ? r.archived : !r.archived && (tab === "all" || r.visibility === "private")) &&
      r.name.toLowerCase().includes(query.toLowerCase()),
  );
  return (
    <>
      <Toolbar>
        <FilterTabs<Tab>
          label="Which repositories"
          value={tab}
          onChange={setTab}
          options={[
            { id: "all", label: "All", count: live.length },
            { id: "private", label: "Private" },
            { id: "archived", label: "Archived" },
          ]}
        />
        <div className="field grow">
          <SearchField label="Filter by name" value={query} onChange={setQuery} />
        </div>
      </Toolbar>
      {shown.length === 0 ? (
        <EmptyState title={items.length === 0 ? "No repositories yet" : "No repository matches"}>
          {items.length === 0
            ? "Make a repository, or push one here, and it is listed."
            : "Clear the filter, or choose another tab."}
        </EmptyState>
      ) : (
        <ul className="repo-list" aria-label="Repositories" data-kit="focal" data-weight="focal" data-focal="">
          {shown.map((r) => (
            <RepoRow key={r.id} repo={r} extra={details.get(r.name)} />
          ))}
        </ul>
      )}
      <ShowMore
        shown={items.length}
        more={read.more}
        reading={read.reading}
        failed={read.failed}
        onMore={read.readMore}
      />
    </>
  );
}

/** RepositoriesList is the way in to every repository of the Organization, from the server's own list. With sample data on, each row
 * also names its project and the result of its latest pipeline, and opens the repository's page. */
export function RepositoriesList() {
  const slug = useOrganizationSlug();
  const [round, setRound] = useState(0);
  return (
    <Page
      title="Repositories"
      lead="Every repository of the Organization, with who may read it and when it last changed."
      {...(repositoriesSource() === null ? {} : { badge: <SampleBadge /> })}
    >
      {slug === null ? (
        <EmptyState title="Name your Organization first">
          <Link to="/organization">Open your Organization</Link> to read its repositories.
        </EmptyState>
      ) : (
        <List key={round} slug={slug} onRetry={() => setRound(round + 1)} />
      )}
    </Page>
  );
}

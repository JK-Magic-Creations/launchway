import { useCallback, useState } from "react";
import { useMemberId } from "../access/memberSession.ts";
import { useKeyset } from "../app/useKeyset.ts";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Stack, Toolbar } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { SearchField } from "../kit/SearchField.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { Tabs } from "../kit/Tabs.tsx";
import { Time } from "../kit/Time.tsx";
import { viewAddress } from "./addresses.ts";
import { hasHidden } from "./code.ts";
import { Failed } from "./Failed.tsx";
import { HiddenNote, Name } from "./Name.tsx";
import { openedBy, type PullQuery, type PullSummary, type Pulls, pullState } from "./pulls.ts";

type Which = "open" | "mine" | "merged" | "closed";

const words: Readonly<Record<Which, string>> = { open: "Open", mine: "Mine", merged: "Merged", closed: "Closed" };

const empty: Readonly<Record<Which, string>> = {
  open: "No pull request is open",
  mine: "You have opened no pull request here",
  merged: "No pull request has been merged",
  closed: "No pull request was closed without merging",
};

function queryOf(which: Which, me: string | null): PullQuery {
  return which === "mine" ? { author: me ?? "" } : { state: which };
}

function rowOf(p: PullSummary, repository: string, me: string | null): ListRow {
  const state = pullState(p);
  return {
    id: String(p.number),
    title: (
      <>
        <Name>{p.title}</Name> <span className="pull-number">#{p.number}</span>
      </>
    ),
    detail: (
      <>
        <code>
          <Name>{p.source_branch}</Name>
        </code>{" "}
        →{" "}
        <code>
          <Name>{p.target_branch}</Name>
        </code>{" "}
        · opened by {openedBy(p, me)} <Time at={p.created_at} relative={true} />
      </>
    ),
    code: false,
    end: <Pill tone={state.tone}>{state.words}</Pill>,
    to: viewAddress(repository, { tab: "pulls", pull: String(p.number) }),
  };
}

/** The pull requests of one choice, a page at a time. The server has no search of titles, so the filter narrows the rows shown. */
function Rows({ pulls, which, me }: { readonly pulls: Pulls; readonly which: Which; readonly me: string | null }) {
  const read = useKeyset(
    useCallback(
      (cursor: string | undefined, signal: AbortSignal) => pulls.list(queryOf(which, me), cursor, signal),
      [pulls, which, me],
    ),
  );
  const [filter, setFilter] = useState("");
  if (read.state === "loading") {
    return <Loading what="the pull requests" />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what="The list of pull requests" />;
  }
  if (read.items.length === 0) {
    return <EmptyState title={empty[which]} />;
  }
  const q = filter.trim().toLowerCase();
  const shown = read.items.filter((p) =>
    `#${p.number} ${p.title} ${p.source_branch} ${p.target_branch}`.toLowerCase().includes(q),
  );
  return (
    <>
      <SearchField label="Filter by title, number or branch" value={filter} onChange={setFilter} />
      {q !== "" && read.more ? (
        <p role="note" className="muted">
          Only the {read.items.length} pull requests read so far are filtered. Show more to filter older ones too.
        </p>
      ) : null}
      {hasHidden(...shown.map((p) => p.title)) ? <HiddenNote what="name" /> : null}
      {shown.length === 0 ? (
        <EmptyState title="No pull request shown matches" />
      ) : (
        <RowList label="Pull requests" rows={shown.map((p) => rowOf(p, pulls.repository, me))} />
      )}
      <ShowMore
        shown={read.items.length}
        more={read.more}
        reading={read.reading}
        failed={read.failed}
        onMore={read.readMore}
        label="Show older"
        after="older ones"
      />
    </>
  );
}

/** PullList is the pull requests of a repository: the open ones (drafts among them), the person's own, the merged and the closed. */
export function PullList({
  pulls,
  which,
  mayOpen,
}: {
  readonly pulls: Pulls;
  readonly which: Which;
  readonly mayOpen: boolean;
}) {
  const me = useMemberId();
  const to = (w: Which) => viewAddress(pulls.repository, { tab: "pulls", ...(w === "open" ? {} : { which: w }) });
  return (
    <Stack>
      <Toolbar>
        <Tabs
          label="Which pull requests"
          current={which}
          tabs={(Object.keys(words) as Which[]).map((w) => ({ id: w, label: words[w], to: to(w) }))}
        />
        {mayOpen ? (
          <Link className="button secondary" to={viewAddress(pulls.repository, { tab: "pulls", act: "new" })}>
            New pull request
          </Link>
        ) : null}
      </Toolbar>
      <Card title={`${words[which]} pull requests`} focal={true}>
        <Rows key={which} pulls={pulls} which={which} me={me} />
      </Card>
    </Stack>
  );
}

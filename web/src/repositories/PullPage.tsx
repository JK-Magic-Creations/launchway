import { useCallback, useState } from "react";
import { useMemberId } from "../access/memberSession.ts";
import type { Schemas } from "../api/contract.gen.ts";
import { useRead } from "../app/useRead.ts";
import { Card } from "../kit/Card.tsx";
import { Facts } from "../kit/Facts.tsx";
import { FocusHere } from "../kit/FocusHere.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Focal, Split, Stack } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { Tabs } from "../kit/Tabs.tsx";
import { Time } from "../kit/Time.tsx";
import { type RepositoryView, viewAddress } from "./addresses.ts";
import { Conversation } from "./Conversation.tsx";
import { hasHidden } from "./code.ts";
import { Failed } from "./Failed.tsx";
import { MergeRecord } from "./MergeRecord.tsx";
import { HiddenNote, LineCounts, Name } from "./Name.tsx";
import { PullFiles, Totals } from "./PullFiles.tsx";
import { PullMerge } from "./PullMerge.tsx";
import { Description, PullActions } from "./PullOverview.tsx";
import { Owners } from "./PullOwners.tsx";
import { ReviewForm } from "./PullReviewForm.tsx";
import { PullRuns } from "./PullRuns.tsx";
import { StandingCard } from "./PullStandingCard.tsx";
import type { ThreadContext } from "./PullThreadView.tsx";
import { openedBy, type PullChanges, type Pulls, pullState, type VersionedPull } from "./pulls.ts";
import type { CodeSource } from "./source.ts";

type Part = "overview" | "commits" | "files" | "runs";
const parts: Readonly<Record<Part, string>> = {
  overview: "Conversation",
  commits: "Commits",
  files: "Files changed",
  runs: "Checks",
};

type Props = {
  readonly organization: string;
  readonly pulls: Pulls;
  readonly source: CodeSource;
  readonly repo: Schemas["GitRepository"];
  readonly view: RepositoryView;
  readonly number: string;
  readonly mayWrite: boolean;
};

function Commits({ changes, repository }: { readonly changes: PullChanges; readonly repository: string }) {
  const rows: ListRow[] = changes.commits.map((c) => ({
    id: c.id,
    title: <Name>{c.subject}</Name>,
    detail: (
      <>
        <Name>{c.author}</Name> · {c.id.slice(0, 10)}
      </>
    ),
    code: false,
    end: <Time at={c.authored_at} relative={true} />,
    to: viewAddress(repository, { tab: "commits", commit: c.id }),
  }));
  return (
    <Card title="Commits">
      <p>
        {changes.ahead} ahead of and {changes.behind} behind the target{changes.counts_bounded ? ", at least" : ""}.
      </p>
      {hasHidden(...changes.commits.map((c) => c.author)) ? <HiddenNote what="name" /> : null}
      {rows.length === 0 ? <p>No commit that the target lacks.</p> : <RowList label="Commits" rows={rows} />}
      {changes.commits_truncated ? (
        <p role="note" className="muted">
          There are more commits than are listed.
        </p>
      ) : null}
    </Card>
  );
}

/** What depends on the read of the changes, which is made when a part that shows them is opened. */
function WithChanges({
  pulls,
  number,
  children,
}: {
  readonly pulls: Pulls;
  readonly number: string;
  readonly children: (changes: PullChanges) => React.ReactNode;
}) {
  const read = useRead(useCallback((signal: AbortSignal) => pulls.changes(number, signal), [pulls, number]));
  if (read.state === "loading") {
    return <Loading what="what it changes" />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what="What this pull request changes" />;
  }
  return children(read.value);
}

/** The most files named on the overview, and the most pipelines whose runs it reads: the page keeps within its budget of
 * requests however many pipelines a repository has. */
const glanceFiles = 8;
const glancePipelines = 2;

/** AtAGlance is what a reviewer wants first of a pull request that says nothing of itself: what it changes and how the runs of
 * its newest commit stand. */
function AtAGlance({
  organization,
  pulls,
  repo,
  number,
  pull,
  files,
  runs,
}: Props & { readonly pull: VersionedPull["pull"]; readonly files: string; readonly runs: string }) {
  return (
    <>
      <Card title="Files changed" go={{ label: "See the differences", to: files }}>
        <WithChanges pulls={pulls} number={number}>
          {(c) => (
            <>
              <Totals changes={c} />
              <ul className="glance-files">
                {c.files.slice(0, glanceFiles).map((file) => (
                  <li key={file.path}>
                    <code>
                      <Name>{file.path}</Name>
                    </code>{" "}
                    <LineCounts file={file} />
                  </li>
                ))}
              </ul>
              {c.files.length > glanceFiles ? <p className="muted">And {c.files.length - glanceFiles} more.</p> : null}
              <Owners owners={c.owners} />
            </>
          )}
        </WithChanges>
      </Card>
      <Card title="Runs of the newest commit" go={{ label: "All its runs", to: runs }}>
        <PullRuns
          organization={organization}
          repository={repo.id}
          head={pull.head}
          branch={pull.source_branch}
          most={glancePipelines}
        />
      </Card>
    </>
  );
}

/** Branches is where the changes come from and go to. */
function Branches({ held, repository }: { readonly held: VersionedPull; readonly repository: string }) {
  const { pull } = held;
  const link = (branch: string) => (
    <Link to={viewAddress(repository, { ref: branch })}>
      <Name>{branch}</Name>
    </Link>
  );
  return (
    <Card title="Branches">
      <Facts
        items={[
          { name: "From", value: link(pull.source_branch) },
          { name: "Into", value: link(pull.target_branch) },
          { name: "Head", value: <code>{pull.head.slice(0, 10)}</code> },
          { name: "Revisions", value: String(pull.revisions) },
        ]}
      />
    </Card>
  );
}

/** The part of the pull request that is shown. */
function Main({
  held,
  part,
  to,
  me,
  onChanged,
  ...props
}: Props & {
  readonly held: VersionedPull;
  readonly part: Part;
  readonly to: (part: Part) => string;
  readonly me: string | null;
  readonly onChanged: (done: string) => void;
}) {
  const { pulls, source, repo, number, mayWrite, organization } = props;
  const { pull } = held;
  const open = pull.state === "open" || pull.state === "queued";
  const context: ThreadContext = { pulls, number, head: pull.head, me, mayWrite, open, onChanged };
  return (
    <Stack>
      {part === "overview" && pull.body.trim() === "" ? (
        <AtAGlance {...props} pull={pull} files={to("files")} runs={to("runs")} />
      ) : null}
      {part === "overview" ? <Description pulls={pulls} held={held} onChanged={onChanged} mayWrite={mayWrite} /> : null}
      {part === "overview" ? <Conversation context={context} /> : null}
      {part === "overview" && open ? (
        <PullMerge pulls={pulls} number={number} title={pull.title} onChanged={onChanged} />
      ) : null}
      {part === "overview" && pull.state === "merged" ? (
        <MergeRecord
          method={pull.merge_method}
          commit={pull.merge_commit}
          by={pull.merged_by}
          at={pull.merged_at}
          me={me}
        />
      ) : null}
      {part === "commits" ? (
        <WithChanges pulls={pulls} number={number}>
          {(c) => <Commits changes={c} repository={repo.name} />}
        </WithChanges>
      ) : null}
      {part === "files" ? (
        <WithChanges pulls={pulls} number={number}>
          {(c) => <PullFiles changes={c} source={source} context={context} />}
        </WithChanges>
      ) : null}
      {part === "runs" ? (
        <Card title="Checks">
          <PullRuns organization={organization} repository={repo.id} head={pull.head} branch={pull.source_branch} />
        </Card>
      ) : null}
      {mayWrite && (part === "overview" || part === "files") ? (
        <ReviewForm pulls={pulls} held={held} me={me} onChanged={onChanged} />
      ) : null}
    </Stack>
  );
}

function Loaded({
  held,
  done,
  onChanged,
  ...props
}: Props & { readonly held: VersionedPull; readonly done: string; readonly onChanged: (done: string) => void }) {
  const { pulls, repo, view, number, mayWrite } = props;
  const { pull } = held;
  const me = useMemberId();
  const part: Part = view.show ?? "overview";
  const to = (p: Part) =>
    viewAddress(repo.name, { tab: "pulls", pull: number, ...(p === "overview" ? {} : { show: p }) });
  const state = pullState(pull);
  const shared = { pulls, held, onChanged };
  // The side column is where the state of the pull request and what can be done with it stand.
  const side = (
    <Stack>
      {part === "overview" ? <StandingCard pulls={pulls} number={number} /> : null}
      <Branches held={held} repository={repo.name} />
      {mayWrite ? <PullActions {...shared} /> : null}
    </Stack>
  );
  return (
    <Stack>
      <Focal>
        <h2 className="pull-heading">
          <Name>{pull.title}</Name> <span className="pull-number">#{pull.number}</span>
        </h2>
        <p className="pull-meta">
          <Pill tone={state.tone}>{state.words}</Pill> opened by {openedBy(pull, me)}{" "}
          <Time at={pull.created_at} relative={true} />
        </p>
      </Focal>
      {done === "" ? null : (
        <FocusHere>
          <p role="status">{done}</p>
        </FocusHere>
      )}
      {hasHidden(pull.title, pull.body) ? <HiddenNote what="name" /> : null}
      <Tabs
        label="Parts of the pull request"
        current={part}
        tabs={(Object.keys(parts) as Part[]).map((p) => ({ id: p, label: parts[p], to: to(p) }))}
      />
      <Split ratio="2:1" single={part === "files"}>
        <Main {...props} held={held} part={part} to={to} me={me} onChanged={onChanged} />
        {side}
      </Split>
    </Stack>
  );
}

/** Reading reads the pull request: again after each change, as the change is made against the version read. */
function Reading({
  done,
  onChanged,
  ...props
}: Props & { readonly done: string; readonly onChanged: (done: string) => void }) {
  const { pulls, number } = props;
  const read = useRead(useCallback((signal: AbortSignal) => pulls.read(number, signal), [pulls, number]));
  if (read.state === "loading") {
    return <Loading what="the pull request" />;
  }
  if (read.state === "failed") {
    return (
      <Failed
        error={read.error}
        what="This pull request"
        action={<Link to={viewAddress(pulls.repository, { tab: "pulls" })}>All pull requests</Link>}
      />
    );
  }
  return <Loaded {...props} held={read.value} done={done} onChanged={onChanged} />;
}

/** PullPage is one pull request: its words, its commits, what it changes and the runs of its newest commit. */
export function PullPage(props: Props) {
  const [at, setAt] = useState({ round: 0, done: "" });
  return (
    <Reading {...props} key={at.round} done={at.done} onChanged={(done) => setAt({ round: at.round + 1, done })} />
  );
}

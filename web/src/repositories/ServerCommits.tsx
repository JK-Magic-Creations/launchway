import { useCallback } from "react";
import { ApiError } from "../api/http.ts";
import { useKeyset } from "../app/useKeyset.ts";
import { useRead } from "../app/useRead.ts";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Facts } from "../kit/Facts.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Stack, Toolbar } from "../kit/layout.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { Table } from "../kit/Table.tsx";
import { Time } from "../kit/Time.tsx";
import { type RepositoryView, viewAddress } from "./addresses.ts";
import { commitIdPattern, hasHidden } from "./code.ts";
import { Failed } from "./Failed.tsx";
import { HiddenNote, Name } from "./Name.tsx";
import { RefPicker } from "./RefPicker.tsx";
import type { CodeSource } from "./source.ts";

const statusWords: Readonly<Record<string, string>> = {
  A: "Added",
  M: "Changed",
  D: "Deleted",
  R: "Renamed",
  C: "Copied",
  T: "Type changed",
};

function Read({
  source,
  name,
  view,
  id,
}: {
  readonly source: CodeSource;
  readonly name: string;
  readonly view: RepositoryView;
  readonly id: string;
}) {
  const read = useRead(useCallback((signal: AbortSignal) => source.commit(id, signal), [source, id]));
  const back = viewAddress(name, { tab: "commits", ...(view.ref === undefined ? {} : { ref: view.ref }) });
  if (read.state === "loading") {
    return <Loading what="the commit" />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what="This commit" action={<Link to={back}>Back to the commits</Link>} />;
  }
  const c = read.value;
  return (
    <Card title={c.subject} focal={true}>
      <p>
        <Link to={back}>Back to the commits</Link>
      </p>
      {hasHidden(c.author, c.committer, ...c.files.map((f) => f.path)) ? <HiddenNote what="name" /> : null}
      {c.message === c.subject ? null : <pre className="command">{c.message}</pre>}
      <Facts
        items={[
          { name: "Commit", value: <code>{c.id}</code> },
          {
            name: "Author",
            value: (
              <>
                <Name>{c.author}</Name>, <Time at={c.authored_at} relative={true} />
              </>
            ),
          },
          {
            name: "Committer",
            value: (
              <>
                <Name>{c.committer}</Name>, <Time at={c.committed_at} relative={true} />
              </>
            ),
          },
          {
            name: "Parents",
            value:
              c.parents.length === 0
                ? "None: the first commit"
                : c.parents.map((p) => (
                    <span key={p}>
                      <Link
                        to={viewAddress(name, {
                          tab: "commits",
                          ...(view.ref === undefined ? {} : { ref: view.ref }),
                          commit: p,
                        })}
                      >
                        <code>{p.slice(0, 10)}</code>
                      </Link>{" "}
                    </span>
                  )),
          },
          { name: "Signature", value: c.signature.present ? "Carries a signature, which is not checked here" : "None" },
          { name: "Changed", value: `${c.additions} lines added, ${c.deletions} removed` },
        ]}
      />
      {c.files.length === 0 ? (
        <p>This commit changed no file.</p>
      ) : (
        <Table
          caption="Files this commit changed"
          rowKey={(f) => f.path}
          rows={c.files}
          columns={[
            {
              heading: "File",
              cell: (f) =>
                f.status === "D" ? (
                  <code>
                    <Name>{f.path}</Name>
                  </code>
                ) : (
                  <Link to={viewAddress(name, { ref: c.id, file: f.path })}>
                    <code>
                      <Name>{f.path}</Name>
                    </code>
                  </Link>
                ),
            },
            { heading: "Change", cell: (f) => statusWords[f.status] ?? f.status },
            {
              heading: "Lines",
              cell: (f) => (f.binary ? "Binary file" : `+${f.additions} −${f.deletions}`),
            },
          ]}
        />
      )}
      {c.files_truncated ? (
        <p role="note" className="muted">
          This commit changed more files than are listed: the server lists the first {c.files.length}.
        </p>
      ) : null}
    </Card>
  );
}

/** A commit id that the contract does not allow is not sent: it is not found, as the server would say. */
const notAllowed = new ApiError({
  kind: "not_found",
  status: 404,
  code: "not_found",
  detail: null,
  requestId: null,
  violations: [],
  retryAfter: null,
});

function Opened({
  source,
  name,
  view,
  id,
}: {
  readonly source: CodeSource;
  readonly name: string;
  readonly view: RepositoryView;
  readonly id: string;
}) {
  if (!commitIdPattern.test(id)) {
    const back = viewAddress(name, { tab: "commits", ...(view.ref === undefined ? {} : { ref: view.ref }) });
    return <Failed error={notAllowed} what="This commit" action={<Link to={back}>Back to the commits</Link>} />;
  }
  return <Read source={source} name={name} view={view} id={id} />;
}

function List({
  source,
  name,
  view,
}: {
  readonly source: CodeSource;
  readonly name: string;
  readonly view: RepositoryView;
}) {
  const load = useCallback(
    (cursor: string | undefined, signal: AbortSignal) =>
      source.commits(
        {
          ...(view.ref === undefined ? {} : { ref: view.ref }),
          ...(view.path === undefined ? {} : { path: view.path }),
        },
        cursor,
        signal,
      ),
    [source, view.ref, view.path],
  );
  const read = useKeyset(load);
  if (read.state === "loading") {
    return <Loading what="the commits" />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what="The history" />;
  }
  const rows: ListRow[] = read.items.map((c) => ({
    id: c.id,
    title: c.subject,
    detail: (
      <>
        <Name>{c.author}</Name> · {c.id.slice(0, 10)}
      </>
    ),
    code: false,
    end: <Time at={c.authored_at} relative={true} />,
    to: viewAddress(name, { tab: "commits", ...(view.ref === undefined ? {} : { ref: view.ref }), commit: c.id }),
  }));
  return (
    <>
      {hasHidden(...read.items.map((c) => c.author)) ? <HiddenNote what="name" /> : null}
      {view.path === undefined ? null : (
        <p>
          Only the commits that changed <code>{view.path}</code>.{" "}
          <Link to={viewAddress(name, { tab: "commits", ...(view.ref === undefined ? {} : { ref: view.ref }) })}>
            Show them all
          </Link>
        </p>
      )}
      {rows.length === 0 ? (
        <EmptyState title="No commits">Nothing here has been committed at this ref.</EmptyState>
      ) : (
        <RowList label="Commits" rows={rows} />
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

/** ServerCommits is the history of a branch, a tag or a path, newest first, a page at a time; each commit opens with its message and
 * the files it changed. */
export function ServerCommits({
  source,
  name,
  defaultBranch,
  view,
}: {
  readonly source: CodeSource;
  readonly name: string;
  readonly defaultBranch: string;
  readonly view: RepositoryView;
}) {
  if (view.commit !== undefined) {
    return <Opened key={view.commit} source={source} name={name} view={view} id={view.commit} />;
  }
  return (
    <Stack>
      <Toolbar>
        <RefPicker
          source={source}
          current={view.ref ?? defaultBranch}
          to={(ref) => viewAddress(name, { tab: "commits", ref })}
        />
      </Toolbar>
      <Card title={`Commits on ${view.ref ?? defaultBranch}`} focal={true}>
        <List key={`${view.ref ?? ""}:${view.path ?? ""}`} source={source} name={name} view={view} />
      </Card>
    </Stack>
  );
}

import { useCallback } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import { useRead } from "../app/useRead.ts";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Facts } from "../kit/Facts.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { Split, Stack, Toolbar } from "../kit/layout.tsx";
import { Time } from "../kit/Time.tsx";
import { type RepositoryView, viewAddress } from "./addresses.ts";
import { CloneCard } from "./Clone.tsx";
import { sizeWords } from "./code.ts";
import { Failed } from "./Failed.tsx";
import { FileView } from "./FileView.tsx";
import { RefPicker } from "./RefPicker.tsx";
import type { CodeSource } from "./source.ts";

type Repo = Schemas["GitRepository"];
type Entry = Schemas["GitTreeEntry"];
type Clone = { readonly https: string; readonly ssh: string };

/** Where each part of a path is, as links from the root of the repository to the place shown. */
function Path({
  name,
  view,
  path,
  isFile,
}: {
  readonly name: string;
  readonly view: RepositoryView;
  readonly path: string;
  readonly isFile: boolean;
}) {
  const parts = path === "" ? [] : path.split("/");
  const upto = (n: number) => parts.slice(0, n).join("/");
  return (
    <nav className="path" aria-label="Where in the repository">
      <Link to={viewAddress(name, view.ref === undefined ? {} : { ref: view.ref })}>{name}</Link>
      {parts.map((part, i) => {
        const last = i === parts.length - 1;
        const here = upto(i + 1);
        return (
          <span key={here}>
            {" / "}
            {last ? (
              <span aria-current="page">{part}</span>
            ) : (
              <Link to={viewAddress(name, { ...(view.ref === undefined ? {} : { ref: view.ref }), path: here })}>
                {part}
              </Link>
            )}
          </span>
        );
      })}
      {isFile ? <span className="visually-hidden"> (a file)</span> : null}
    </nav>
  );
}

const kindWords = { submodule: "Submodule", symlink: "Link", dir: "", file: "" } as const;

/** rowOf is one entry of a folder: a folder opens the folder, a file or a link opens the file, and a submodule opens nothing here. */
function rowOf(e: Entry, name: string, ref: string | undefined): ListRow {
  const refPart = ref === undefined ? {} : { ref };
  return {
    id: e.path,
    icon: { name: e.kind === "dir" ? "folder" : "code", tone: "neutral" },
    title: e.name,
    detail: e.last_commit?.subject ?? (e.kind === "file" ? sizeWords(e.size) : kindWords[e.kind]),
    ...(e.last_commit === undefined ? {} : { end: <Time at={e.last_commit.authored_at} relative={true} /> }),
    ...(e.kind === "submodule"
      ? {}
      : { to: viewAddress(name, { ...refPart, ...(e.kind === "dir" ? { path: e.path } : { file: e.path }) }) }),
  };
}

function Directory({
  source,
  name,
  view,
}: {
  readonly source: CodeSource;
  readonly name: string;
  readonly view: RepositoryView;
}) {
  const dir = view.path ?? "";
  const read = useRead(
    useCallback((signal: AbortSignal) => source.tree(view.ref, dir, signal), [source, view.ref, dir]),
  );
  if (read.state === "loading") {
    return <Loading what="the files" />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what={dir === "" ? "The repository's files" : "This folder"} />;
  }
  const tree = read.value;
  const rows = tree.entries.map((e) => rowOf(e, name, view.ref));
  return (
    <>
      <Path name={name} view={view} path={dir} isFile={false} />
      {rows.length === 0 ? (
        <EmptyState title="This folder is empty" />
      ) : (
        <RowList label={dir === "" ? "Files" : `Files in ${dir}`} rows={rows} />
      )}
      {tree.truncated ? (
        <p role="note" className="muted">
          This folder holds more than the {tree.entries.length} entries listed. The server lists no more of one folder.
        </p>
      ) : null}
      {tree.last_bounded ? (
        <p className="muted">
          The last change of some entries is not shown: finding it took longer than the server allows.
        </p>
      ) : null}
    </>
  );
}

function File({
  source,
  name,
  view,
  file,
}: {
  readonly source: CodeSource;
  readonly name: string;
  readonly view: RepositoryView;
  readonly file: string;
}) {
  const read = useRead(
    useCallback((signal: AbortSignal) => source.blob(view.ref, file, signal), [source, view.ref, file]),
  );
  const history = viewAddress(name, {
    tab: "commits",
    ...(view.ref === undefined ? {} : { ref: view.ref }),
    path: file,
  });
  return (
    <>
      <Path name={name} view={view} path={file} isFile={true} />
      {read.state === "loading" ? <Loading what="the file" /> : null}
      {read.state === "failed" ? <Failed error={read.error} what="This file" /> : null}
      {read.state === "done" ? (
        <>
          <FileView blob={read.value} />
          <p>
            <Link to={history}>History of this file</Link>
          </p>
        </>
      ) : null}
    </>
  );
}

function About({ repo }: { readonly repo: Repo }) {
  return (
    <Card title="About">
      <Facts
        items={[
          { name: "Default branch", value: <code>{repo.default_branch}</code> },
          { name: "Made", value: <Time at={repo.created_at} relative={true} /> },
          { name: "Last changed", value: <Time at={repo.updated_at} relative={true} /> },
        ]}
      />
    </Card>
  );
}

function Empty({ repo, clone }: { readonly repo: Repo; readonly clone: Clone }) {
  const text = [
    "git init",
    "git add .",
    'git commit -m "First commit"',
    `git branch -M ${repo.default_branch}`,
    `git remote add origin ${clone.https}`,
    `git push -u origin ${repo.default_branch}`,
  ].join("\n");
  return (
    <Card title="This repository is empty" focal={true}>
      <p>Nothing has been pushed to it yet. From a folder of files, push them here:</p>
      <pre className="command">
        <code>{text}</code>
      </pre>
      <p className="muted">Or, for a repository you have cloned, push its branch to the address on the right.</p>
    </Card>
  );
}

/** ServerCode is the Code screen on real data: the branch or tag to look at, the folder or the file at it, and what to clone. A
 * repository that has no branch yet says how to push to it. */
export function ServerCode({
  source,
  repo,
  view,
  clone,
}: {
  readonly source: CodeSource;
  readonly repo: Repo;
  readonly view: RepositoryView;
  readonly clone: Clone;
}) {
  const explicit = view.ref !== undefined;
  const probe = useRead(
    useCallback(
      (signal: AbortSignal) =>
        explicit
          ? Promise.resolve(true)
          : source.refs({ kind: "branch", limit: 1 }, undefined, signal).then((p) => p.items.length > 0),
      [source, explicit],
    ),
  );
  if (probe.state === "loading") {
    return <Loading what="the repository" />;
  }
  if (probe.state === "failed") {
    return <Failed error={probe.error} what="The repository's branches" />;
  }
  const side = (
    <Stack>
      <CloneCard {...clone} />
      <About repo={repo} />
    </Stack>
  );
  if (!probe.value) {
    return (
      <Split ratio="2:1">
        <Empty repo={repo} clone={clone} />
        {side}
      </Split>
    );
  }
  const shown = view.ref ?? repo.default_branch;
  const file = view.file;
  return (
    <Stack>
      <Toolbar>
        <RefPicker source={source} current={shown} to={(ref) => viewAddress(repo.name, { ref })} />
      </Toolbar>
      <Split ratio="2:1">
        <Card title={file === undefined ? `Files on ${shown}` : `File on ${shown}`} focal={true}>
          {file === undefined ? (
            <Directory key={`${shown}:${view.path ?? ""}`} source={source} name={repo.name} view={view} />
          ) : (
            <File key={`${shown}:${file}`} source={source} name={repo.name} view={view} file={file} />
          )}
        </Card>
        {side}
      </Split>
    </Stack>
  );
}

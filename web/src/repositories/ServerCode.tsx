import { lazy, type ReactNode, Suspense, useCallback, useState } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import { part } from "../app/lazyPart.tsx";
import { useRead } from "../app/useRead.ts";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Facts } from "../kit/Facts.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Split, Stack, Toolbar } from "../kit/layout.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { Time } from "../kit/Time.tsx";
import { type RepositoryView, viewAddress } from "./addresses.ts";
import { isBranch } from "./branches.ts";
import { type CloneAddresses, CloneCard, CopyText } from "./Clone.tsx";
import { hasHidden, orEmpty, shellWord, sizeWords } from "./code.ts";
import { Failed } from "./Failed.tsx";
import { HiddenNote, Name } from "./Name.tsx";
import { RefPicker } from "./RefPicker.tsx";
import type { CodeSource } from "./source.ts";

// The form that uploads a file is loaded for one who may write.
const UploadFile = lazy(() => part(import("./UploadFile.tsx")).then((m) => ({ default: m.UploadFile })));

// How a file and a read-me are shown is loaded when the first of them is opened.
const RepoFile = lazy(() => part(import("./RepoFile.tsx")).then((m) => ({ default: m.RepoFile })));
const Readme = lazy(() => part(import("./Readme.tsx")).then((m) => ({ default: m.Readme })));

type Repo = Schemas["GitRepository"];
type Entry = Schemas["GitTreeEntry"];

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
      <Link to={viewAddress(name, view.ref === undefined ? {} : { ref: view.ref })}>
        <Name>{name}</Name>
      </Link>
      {parts.map((part, i) => {
        const last = i === parts.length - 1;
        const here = upto(i + 1);
        return (
          <span key={here}>
            {" / "}
            {last ? (
              <span aria-current="page">
                <Name>{part}</Name>
              </span>
            ) : (
              <Link to={viewAddress(name, { ...(view.ref === undefined ? {} : { ref: view.ref }), path: here })}>
                <Name>{part}</Name>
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
    title: <Name>{e.name}</Name>,
    detail: e.last_commit?.subject ?? (e.kind === "file" ? sizeWords(e.size) : kindWords[e.kind]),
    ...(e.last_commit === undefined ? {} : { end: <Time at={e.last_commit.authored_at} relative={true} /> }),
    ...(e.kind === "submodule"
      ? {}
      : { to: viewAddress(name, { ...refPart, ...(e.kind === "dir" ? { path: e.path } : { file: e.path }) }) }),
  };
}

/** RootLink is the way out of a folder or a file that is not at the ref: the root of the repository at the same ref. */
function RootLink({ name, view }: { readonly name: string; readonly view: RepositoryView }) {
  return (
    <Link to={viewAddress(name, view.ref === undefined ? {} : { ref: view.ref })}>Open the top of the repository</Link>
  );
}

/** readmeOf is the read-me of a folder: the Markdown one before a plain one. */
function readmeOf(entries: readonly Entry[]): Entry | undefined {
  const found = entries.filter((e) => e.kind === "file" && /^readme(\.(md|markdown|txt))?$/i.test(e.name));
  return found.find((e) => /\.(md|markdown)$/i.test(e.name)) ?? found[0];
}

/** foldersOf are the folders of a list, which a link of the read-me opens as folders. */
function foldersOf(entries: readonly Entry[]): ReadonlySet<string> {
  return new Set(entries.filter((e) => e.kind === "dir").map((e) => e.path));
}

function Files({
  tree,
  name,
  view,
  dir,
}: {
  readonly tree: Schemas["GitTree"];
  readonly name: string;
  readonly view: RepositoryView;
  readonly dir: string;
}) {
  const rows = tree.entries.map((e) => rowOf(e, name, view.ref));
  return (
    <>
      <Path name={name} view={view} path={dir} isFile={false} />
      {hasHidden(dir, ...tree.entries.map((e) => e.name)) ? <HiddenNote what="name" /> : null}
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

type At = {
  readonly source: CodeSource;
  readonly name: string;
  /** Whether the person may change files here. */
  readonly mayWrite?: boolean;
  readonly view: RepositoryView;
  /** The heading of the card. */
  readonly title: string;
};

/** UploadHere is the upload form, when what is shown is a branch: nothing can be committed to a tag or a commit. */
function UploadHere({
  source,
  view,
  ...form
}: {
  readonly source: CodeSource;
  readonly view: RepositoryView;
  readonly upload: NonNullable<CodeSource["upload"]>;
  readonly branch: string;
  readonly folder: string;
  readonly most: number;
  readonly done: () => void;
}) {
  const isOne = useRead(
    useCallback(async (signal: AbortSignal) => isBranch(source, view.ref, signal), [source, view.ref]),
  );
  return isOne.state === "done" && isOne.value ? (
    <Suspense fallback={<Loading what="the upload form" />}>
      <UploadFile {...form} />
    </Suspense>
  ) : null;
}

function Directory({
  source,
  name,
  view,
  title,
  mayWrite = false,
  most,
  branch,
}: At & { readonly most?: number | undefined; readonly branch: string }) {
  const dir = view.path ?? "";
  const [uploads, setUploads] = useState(0);
  const read = useRead(
    useCallback(
      (signal: AbortSignal) => {
        void uploads;
        return source.tree(view.ref, dir, signal);
      },
      [source, view.ref, dir, uploads],
    ),
  );
  const readme = read.state === "done" ? readmeOf(read.value.entries) : undefined;
  return (
    <Stack>
      <Card title={title} focal={true}>
        {read.state === "loading" ? <Loading what="the files" /> : null}
        {read.state === "failed" ? (
          <Failed
            error={read.error}
            what={dir === "" ? "The repository's file list" : "This folder"}
            {...(dir === "" ? {} : { action: <RootLink name={name} view={view} /> })}
          />
        ) : null}
        {read.state === "done" ? <Files tree={read.value} name={name} view={view} dir={dir} /> : null}
        {mayWrite && source.upload !== undefined && most !== undefined && read.state === "done" ? (
          <UploadHere
            source={source}
            upload={source.upload}
            view={view}
            branch={branch}
            folder={dir}
            most={most}
            done={() => setUploads((n) => n + 1)}
          />
        ) : null}
      </Card>
      {readme === undefined || read.state !== "done" ? null : (
        <Suspense fallback={<Loading what="the read-me" />}>
          <Readme
            source={source}
            path={readme.path}
            place={{
              repository: name,
              ...(view.ref === undefined ? {} : { ref: view.ref }),
              folder: dir,
              folders: foldersOf(read.value.entries),
            }}
          />
        </Suspense>
      )}
    </Stack>
  );
}

function File({ source, name, view, title, file, mayWrite = false }: At & { readonly file: string }) {
  const read = useRead(
    useCallback((signal: AbortSignal) => source.blob(view.ref, file, signal), [source, view.ref, file]),
  );
  const history = viewAddress(name, {
    tab: "commits",
    ...(view.ref === undefined ? {} : { ref: view.ref }),
    path: file,
  });
  return (
    <Card title={title} focal={true}>
      <Path name={name} view={view} path={file} isFile={true} />
      {read.state === "loading" ? <Loading what="the file" /> : null}
      {read.state === "failed" ? (
        <Failed error={read.error} what="This file" action={<RootLink name={name} view={view} />} />
      ) : null}
      {hasHidden(file) ? <HiddenNote what="name" /> : null}
      {read.state === "done" ? (
        <Suspense fallback={<Loading what="the file" />}>
          <RepoFile blob={read.value} where={{ source, repository: name, view }} />
          {mayWrite && editable(read.value) ? (
            <ChangeLinks source={source} name={name} view={view} file={file} />
          ) : null}
          <p>
            <Link to={history}>History of this file</Link>
          </p>
        </Suspense>
      ) : null}
    </Card>
  );
}

/** Whether the file is one the page can rewrite: a whole text file, neither binary, cut short, a link nor a submodule. */
const editable = (b: Schemas["GitBlob"]): boolean =>
  b.kind === "file" && !b.binary && !b.truncated && b.encoding !== "base64";

/** ChangeLinks are the ways to change the file shown, when what is shown is a branch: nothing can be committed to a tag or a commit. */
function ChangeLinks({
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
  const branch = useRead(
    useCallback(async (signal: AbortSignal) => isBranch(source, view.ref, signal), [source, view.ref]),
  );
  if (branch.state !== "done" || !branch.value) {
    return null;
  }
  const at = (act: "edit" | "delete") =>
    viewAddress(name, { ...(view.ref === undefined ? {} : { ref: view.ref }), file, act });
  return (
    <p className="actions">
      <Link to={at("edit")}>Edit this file</Link>
      <Link to={at("delete")}>Delete this file</Link>
    </p>
  );
}

function About({ repo }: { readonly repo: Repo }) {
  return (
    <Card title="About">
      <Facts
        items={[
          { name: "Default branch", value: <code>{orEmpty(repo.default_branch)}</code> },
          { name: "Made", value: <Time at={repo.created_at} relative={true} /> },
          { name: "Last changed", value: <Time at={repo.updated_at} relative={true} /> },
        ]}
      />
    </Card>
  );
}

/** Push is the commands of a first push to one of the two addresses, with a button that copies them. */
function Push({
  way,
  url,
  branch,
  children,
}: {
  readonly way: "HTTPS" | "SSH";
  readonly url: string;
  readonly branch: string;
  readonly children: ReactNode;
}) {
  const text = [
    "git init",
    "git add .",
    'git commit -m "First commit"',
    `git branch -M ${branch}`,
    `git remote add origin ${shellWord(url)}`,
    `git push -u origin ${branch}`,
  ].join("\n");
  return (
    <section className="push" aria-label={`Push over ${way}`}>
      <h3>Over {way}</h3>
      <p className="muted">{children}</p>
      <pre className="command">
        <code>{text}</code>
      </pre>
      <CopyText label={`Copy the ${way} commands`} text={text} />
    </section>
  );
}

function Empty({ repo, clone }: { readonly repo: Repo; readonly clone: CloneAddresses }) {
  // The default branch and the address go into a shell, so each is written as one word whatever characters it holds.
  const branch = shellWord(orEmpty(repo.default_branch) || "main");
  return (
    <Card title="This repository is empty" focal={true}>
      {clone.https === undefined && clone.ssh === undefined ? (
        <p>Nothing has been pushed to it yet.</p>
      ) : (
        <>
          <p>Nothing has been pushed to it yet. In the folder of your code, run:</p>
          {clone.ssh === undefined ? null : (
            <Push way="SSH" url={clone.ssh} branch={branch}>
              Needs your public key under <Link to="/account/ssh-keys">SSH keys</Link>.
            </Push>
          )}
          {clone.https === undefined ? null : (
            <Push way="HTTPS" url={clone.https} branch={branch}>
              When Git asks, give any user name, and an <Link to="/account/tokens">access token</Link> as the password.
            </Push>
          )}
          <p className="muted">
            In a folder that is a Git repository already, run only the last two commands, with your own branch name.
          </p>
        </>
      )}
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
  mayWrite,
}: {
  readonly source: CodeSource;
  readonly repo: Repo;
  readonly view: RepositoryView;
  readonly clone: CloneAddresses;
  readonly mayWrite: boolean;
}) {
  const explicit = view.ref !== undefined;
  // Whether the repository has a branch, and when it has none, whether it has a tag: read once, however often the ref changes.
  const probe = useRead(
    useCallback(
      async (signal: AbortSignal) => {
        const branches = (await source.refs({ kind: "branch", limit: 1 }, undefined, signal)).items.length > 0;
        if (branches) {
          return { branches, tags: true };
        }
        return { branches, tags: (await source.refs({ kind: "tag", limit: 1 }, undefined, signal)).items.length > 0 };
      },
      [source],
    ),
  );
  if (probe.state === "loading") {
    return <Loading what="the repository" />;
  }
  if (probe.state === "failed") {
    return <Failed error={probe.error} what="The repository's list of branches" />;
  }
  const side = (
    <Stack>
      <CloneCard {...clone} />
      <About repo={repo} />
    </Stack>
  );
  if (!probe.value.branches && !probe.value.tags) {
    return (
      <Split ratio="2:1">
        <Empty repo={repo} clone={clone} />
        {side}
      </Split>
    );
  }
  const shown = view.ref ?? orEmpty(repo.default_branch);
  if (!probe.value.branches && !explicit) {
    return (
      <Stack>
        <Toolbar>
          <RefPicker source={source} current="no branch" to={(ref) => viewAddress(repo.name, { ref })} />
        </Toolbar>
        <Split ratio="2:1">
          <Card title="This repository has no branches" focal={true}>
            <p>
              It has tags but no branch, so there is no default branch to show. Choose a tag above to see its files.
            </p>
          </Card>
          {side}
        </Split>
      </Stack>
    );
  }
  const file = view.file;
  return (
    <Stack>
      <Toolbar>
        <RefPicker
          source={source}
          current={shown}
          to={(ref) =>
            // The folder or the file now shown is kept when the ref has it; when it does not, the page says so and offers the top.
            viewAddress(repo.name, {
              ref,
              ...(file === undefined ? (view.path === undefined ? {} : { path: view.path }) : { file }),
            })
          }
        />
      </Toolbar>
      <Split ratio="2:1">
        {file === undefined ? (
          <Directory
            key={`${shown}:${view.path ?? ""}`}
            source={source}
            name={repo.name}
            view={view}
            title={`Files on ${shown}`}
            branch={shown}
            mayWrite={mayWrite}
            most={repo.max_upload_bytes}
          />
        ) : (
          <File
            key={`${shown}:${file}`}
            source={source}
            name={repo.name}
            view={view}
            title={`File on ${shown}`}
            file={file}
            mayWrite={mayWrite}
          />
        )}
        {side}
      </Split>
    </Stack>
  );
}

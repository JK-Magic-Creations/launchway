import { useCallback, useId, useState } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import { useRead } from "../app/useRead.ts";
import { Button } from "../kit/Button.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Toolbar } from "../kit/layout.tsx";
import { viewAddress } from "./addresses.ts";
import { hasHidden } from "./code.ts";
import { type DiffMode, DiffTable } from "./DiffTable.tsx";
import { Failed } from "./Failed.tsx";
import { HiddenNote, Name } from "./Name.tsx";
import type { CodeSource } from "./source.ts";
import "./diff.css";

type Change = Schemas["GitFileChange"];

const statusWords: Readonly<Record<string, string>> = {
  A: "Added",
  M: "Changed",
  D: "Deleted",
  R: "Renamed",
  C: "Copied",
  T: "Type changed",
};

/** The two commits a change lies between. */
export type Between = { readonly base: string; readonly head: string };

type Shared = {
  readonly source: CodeSource;
  readonly repository: string;
  readonly between: Between;
  readonly mode: DiffMode;
};

function Patch({ source, between, mode, path }: Shared & { readonly path: string }) {
  const { base, head } = between;
  const read = useRead(
    useCallback(
      (signal: AbortSignal) => source.compare({ base, head, path }, signal).then((c) => ({ patch: c.patch })),
      [source, base, head, path],
    ),
  );
  if (read.state === "loading") {
    return <Loading what="the change" />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what="The change to this file" />;
  }
  const patch = read.value.patch;
  if (patch?.binary === true) {
    return <p className="muted">A binary file: there is no text to compare.</p>;
  }
  return (
    <>
      {hasHidden(patch?.text) ? <HiddenNote what="file" /> : null}
      <DiffTable path={path} patch={patch?.text ?? ""} mode={mode} />
      {patch?.truncated === true ? (
        <p role="note" className="muted">
          This change is larger than the server sends: only its beginning is shown. Clone the repository to see the
          rest.
        </p>
      ) : null}
    </>
  );
}

function File({ file, startOpen, ...shared }: Shared & { readonly file: Change; readonly startOpen: boolean }) {
  const [open, setOpen] = useState(startOpen);
  const id = useId();
  const { repository, between } = shared;
  return (
    <li className="diff-file">
      <div className="diff-head">
        <Toolbar>
          <h3>
            <code>
              {file.old_path === undefined ? null : (
                <>
                  <Name>{file.old_path}</Name> →{" "}
                </>
              )}
              <Name>{file.path}</Name>
            </code>
          </h3>
          <span className="muted">
            {statusWords[file.status] ?? file.status} ·{" "}
            {file.binary ? "Binary file" : `+${file.additions} −${file.deletions}`}
          </span>
          {file.status === "D" ? null : (
            <Link to={viewAddress(repository, { ref: between.head, file: file.path })}>
              View file<span className="visually-hidden"> {file.path}</span>
            </Link>
          )}
          {file.binary ? null : (
            <Button
              expanded={open}
              controls={id}
              label={`${open ? "Hide" : "Show"} the changes to ${file.path}`}
              onClick={() => setOpen(!open)}
            >
              {open ? "Hide" : "Show"}
            </Button>
          )}
        </Toolbar>
      </div>
      <div id={id}>{open ? <Patch {...shared} path={file.path} /> : null}</div>
    </li>
  );
}

/** How many files are open at first, and the size of a change above which a file waits to be asked for. */
const openAtFirst = 3;
const smallChange = 400;

/** Changes lists the files changed between two commits, each opening to its change: the one view of a commit and of a comparison. A
 * first commit has nothing before it, and the server gives no patch for it: between is then left out. */
export function Changes({
  source,
  repository,
  between,
  head,
  files,
  truncated,
}: {
  readonly source: CodeSource;
  readonly repository: string;
  readonly between: Between | null;
  readonly head: string;
  readonly files: readonly Change[];
  readonly truncated: boolean;
}) {
  const [mode, setMode] = useState<DiffMode>("unified");
  if (files.length === 0) {
    return <p>No file changed.</p>;
  }
  return (
    <>
      {hasHidden(...files.map((f) => f.path)) ? <HiddenNote what="name" /> : null}
      {between === null ? (
        <>
          <p className="muted">
            This is the first commit: its files are listed, and the server gives no line-by-line view of them.
          </p>
          <ul className="diff-files" aria-label="Files changed">
            {files.map((f) => (
              <li key={f.path} className="diff-file">
                <Link to={viewAddress(repository, { ref: head, file: f.path })}>
                  <code>
                    <Name>{f.path}</Name>
                  </code>
                </Link>
              </li>
            ))}
          </ul>
        </>
      ) : (
        <>
          <FilterTabs<DiffMode>
            label="How changes are shown"
            value={mode}
            onChange={setMode}
            options={[
              { id: "unified", label: "Unified" },
              { id: "split", label: "Side by side" },
            ]}
          />
          <ul className="diff-files" aria-label="Files changed">
            {files.map((f, i) => (
              <File
                key={f.path}
                file={f}
                startOpen={i < openAtFirst && !f.binary && f.additions + f.deletions <= smallChange}
                source={source}
                repository={repository}
                between={between}
                mode={mode}
              />
            ))}
          </ul>
        </>
      )}
      {truncated ? (
        <p role="note" className="muted">
          More files changed than are listed: the server lists the first {files.length}.
        </p>
      ) : null}
    </>
  );
}

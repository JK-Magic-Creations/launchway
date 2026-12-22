import { useCallback, useId, useState } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import { useRead } from "../app/useRead.ts";
import { Button } from "../kit/Button.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Toolbar } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { viewAddress } from "./addresses.ts";
import { hasHidden } from "./code.ts";
import { type DiffMode, DiffTable, type LineNotes } from "./DiffTable.tsx";
import { Failed } from "./Failed.tsx";
import { HiddenNote, LineCounts, Name } from "./Name.tsx";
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

type Shared = {
  readonly source: CodeSource;
  readonly repository: string;
  /** The commit whose files are shown, or the head of a comparison. */
  readonly head: string;
  /** The base of a comparison; left out, the change is the commit's own. */
  readonly base?: string;
  readonly mode: DiffMode;
  /** Where the patch of a file is read, when not from the commit or the comparison: a pull request has its own. */
  readonly patchOf?: (path: string, signal: AbortSignal) => Promise<Schemas["GitPatch"]>;
  /** What can be said on the lines of each file, and the marks of the files read; a commit's view has neither. */
  readonly review?: Reviewing | undefined;
};

export type Reviewing = {
  readonly notesOf: (path: string) => LineNotes;
  readonly viewedOf: (path: string) => "viewed" | "changed" | "no";
  /** Marks the file read, or not; left out for a reader who may not. */
  readonly onViewed: ((path: string, viewed: boolean) => void) | undefined;
};

function Patch({ source, head, base, mode, path, patchOf, review }: Shared & { readonly path: string }) {
  const read = useRead(
    useCallback(
      async (signal: AbortSignal) => {
        if (patchOf !== undefined) {
          return { patch: await patchOf(path, signal) };
        }
        const of =
          base === undefined
            ? await source.commit(head, signal, path)
            : await source.compare({ base, head, path }, signal);
        return { patch: of.patch };
      },
      [source, base, head, path, patchOf],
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
      <DiffTable path={path} patch={patch?.text ?? ""} mode={mode} notes={review?.notesOf(path)} />
      {patch?.truncated === true ? (
        <p role="note" className="muted">
          This change is larger than the server sends: only its beginning is shown. Clone the repository to see the
          rest.
        </p>
      ) : null}
    </>
  );
}

/** ViewedMark is the reader's mark that a file has been read; a push that changes the file takes it away. */
function ViewedMark({
  path,
  review,
  onMarked,
}: {
  readonly path: string;
  readonly review: Reviewing;
  readonly onMarked: (viewed: boolean) => void;
}) {
  const state = review.viewedOf(path);
  const mark = review.onViewed;
  return (
    <>
      {state === "changed" ? <Pill tone="warn">Changed since you viewed it</Pill> : null}
      {mark === undefined ? null : (
        <label className="viewed-mark">
          <input
            type="checkbox"
            checked={state === "viewed"}
            onChange={(e) => {
              mark(path, e.target.checked);
              onMarked(e.target.checked);
            }}
          />{" "}
          Viewed<span className="visually-hidden"> {path}</span>
        </label>
      )}
    </>
  );
}

function File({ file, startOpen, ...shared }: Shared & { readonly file: Change; readonly startOpen: boolean }) {
  const { repository, head, review } = shared;
  const [open, setOpen] = useState(startOpen && review?.viewedOf(file.path) !== "viewed");
  const id = useId();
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
            {statusWords[file.status] ?? file.status} · <LineCounts file={file} />
          </span>
          {file.status === "D" ? null : (
            <Link to={viewAddress(repository, { ref: head, file: file.path })}>
              View file<span className="visually-hidden"> {file.path}</span>
            </Link>
          )}
          {review === undefined ? null : (
            <ViewedMark path={file.path} review={review} onMarked={(viewed) => setOpen(!viewed)} />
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

/** Changes lists the files changed by a commit or between two, each opening to its change: the one view of both. */
export function Changes({
  files,
  truncated,
  ...where
}: Omit<Shared, "mode"> & { readonly files: readonly Change[]; readonly truncated: boolean }) {
  const [mode, setMode] = useState<DiffMode>("unified");
  if (files.length === 0) {
    return <p>No file changed.</p>;
  }
  return (
    <>
      {hasHidden(...files.map((f) => f.path)) ? <HiddenNote what="name" /> : null}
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
            {...where}
            file={f}
            startOpen={i < openAtFirst && !f.binary && f.additions + f.deletions <= smallChange}
            mode={mode}
          />
        ))}
      </ul>
      {truncated ? (
        <p role="note" className="muted">
          More files changed than are listed: the server lists the first {files.length}.
        </p>
      ) : null}
    </>
  );
}

import { useCallback, useEffect, useMemo, useState } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import { useRead } from "../app/useRead.ts";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Link, navigate, warnBeforeLeaving } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Focal, Stack } from "../kit/layout.tsx";
import { TextAreaField } from "../kit/TextAreaField.tsx";
import { TextField } from "../kit/TextField.tsx";
import { CommitPanel, type Committed } from "../pipelines/CommitForm.tsx";
import { Saved } from "../pipelines/Saved.tsx";
import { mark, type Saving, serverSaving } from "../pipelines/saving.ts";
import { type RepositoryView, viewAddress } from "./addresses.ts";
import { isBranch } from "./branches.ts";
import { Failed } from "./Failed.tsx";
import { Name } from "./Name.tsx";
import type { CodeSource } from "./source.ts";

type Act = "new" | "edit" | "delete";

const leave = "This file is not saved. Leave and lose your changes?";

/** How a file ends its lines. A text box gives back line feeds only, so another ending is put back when saving, and a file that
 * mixes them is not edited here, as saving would rewrite lines nobody touched. */
function endingsOf(content: string): "lf" | "crlf" | "mixed" {
  const rest = content.replaceAll("\r\n", "");
  if (rest.includes("\r")) {
    return "mixed";
  }
  if (rest === content) {
    return "lf";
  }
  return rest.includes("\n") ? "mixed" : "crlf";
}

type Where = {
  readonly saving: Saving;
  /** The branch written to, and the one a pull request goes into. */
  readonly branch: string;
  readonly target: string;
  /** The file or folder looked at before. */
  readonly back: string;
};

function Done({
  made,
  act,
  path,
  where,
}: {
  readonly made: Committed;
  readonly act: Act;
  readonly path: string;
  readonly where: Where;
}) {
  const { saving, target } = where;
  const folder = path.slice(0, Math.max(path.lastIndexOf("/"), 0));
  const to =
    act === "delete"
      ? viewAddress(saving.repository, { ref: made.made.branch, path: folder })
      : viewAddress(saving.repository, { ref: made.made.branch, file: path });
  return (
    <Saved committed={made} repository={saving.repository} target={target}>
      <p>
        <Link to={to}>{act === "delete" ? "Back to the folder" : "View the file"}</Link>
      </p>
    </Saved>
  );
}

/** What the file was when the page opened it: nothing for a new one. */
type Held = { readonly content: string; readonly blob: string; readonly commit: string };

const verbs: Readonly<Record<Act, string>> = { new: "Add", edit: "Change", delete: "Delete" };

type Draft = {
  readonly path: string;
  /** The text as it is written, with the file's own line endings. */
  readonly written: string;
  readonly name: string;
  readonly setName: (n: string) => void;
  readonly text: string;
  readonly setText: (t: string) => void;
  /** Something was typed that leaving would lose. */
  readonly changed: boolean;
  /** There is enough to commit. */
  readonly ready: boolean;
};

/** useDraft keeps what is being written: the name of a new file, and the text. */
function useDraft(act: Act, held: Held | null, folder: string, file: string): Draft {
  const start = folder === "" ? "" : `${folder}/`;
  const crlf = held !== null && endingsOf(held.content) === "crlf";
  const [name, setName] = useState(start);
  const [text, setText] = useState(held === null ? "" : held.content.replaceAll("\r\n", "\n"));
  const written = crlf ? text.replaceAll("\n", "\r\n") : text;
  const path = act === "new" ? name.trim().replace(/^\/+/, "") : file;
  const usable = path !== "" && !path.endsWith("/");
  const shared = { path, written, name, setName, text, setText };
  if (act === "delete") {
    return { ...shared, changed: false, ready: true };
  }
  if (act === "new") {
    return { ...shared, changed: text !== "" || name !== start, ready: usable };
  }
  const changed = written !== held?.content;
  return { ...shared, changed, ready: changed };
}

function Fields({ act, draft }: { readonly act: Act; readonly draft: Draft }) {
  if (act === "delete") {
    return (
      <Focal>
        <p>
          <code>
            <Name>{draft.path}</Name>
          </code>{" "}
          is removed from the branch in a new commit. It stays in the history.
        </p>
      </Focal>
    );
  }
  return (
    <>
      <Focal>
        {act === "new" ? (
          <TextField label="File name, with its folders" value={draft.name} onChange={draft.setName} maxLength={1024} />
        ) : (
          <p>
            <code>
              <Name>{draft.path}</Name>
            </code>
          </p>
        )}
      </Focal>
      <TextAreaField label="Text of the file" value={draft.text} onChange={draft.setText} rows={14} />
    </>
  );
}

/** A name for a new branch that is different for another file or another text. */
const proposedBranch = ({ path, written }: Draft): string =>
  `change/${path.slice(path.lastIndexOf("/") + 1).replace(/[^A-Za-z0-9._-]/g, "-")}-${mark(`${path}\n${written}`)}`;

function Writing({
  where,
  act,
  held,
  folder,
  file,
}: {
  readonly where: Where;
  readonly act: Act;
  readonly held: Held | null;
  readonly folder: string;
  readonly file: string;
}) {
  const { saving, branch, target, back } = where;
  const draft = useDraft(act, held, folder, file);
  const [made, setMade] = useState<Committed | null>(null);
  useEffect(() => {
    warnBeforeLeaving(draft.changed && made === null ? leave : null);
    return () => warnBeforeLeaving(null);
  }, [draft.changed, made]);
  if (made !== null) {
    return <Done made={made} act={act} path={draft.path} where={where} />;
  }
  return (
    <Stack>
      <Fields act={act} draft={draft} />
      {draft.ready ? (
        <CommitPanel
          saving={saving}
          branch={branch}
          target={target}
          path={draft.path}
          text={draft.written}
          {...(held === null ? {} : { version: { blob: held.blob, base: held.commit } })}
          remove={act === "delete"}
          message={`${verbs[act]} ${draft.path}`}
          proposed={proposedBranch(draft)}
          first={branch === target ? "new" : "same"}
          label={act === "delete" ? "Delete the file" : "Commit the file"}
          read={held?.content ?? ""}
          takeWords={act === "delete" ? "Keep the file" : "Take theirs and drop mine"}
          onMade={(c) => {
            warnBeforeLeaving(null);
            setMade(c);
          }}
          onTake={() => {
            warnBeforeLeaving(null);
            navigate(back);
          }}
          onCancel={() => navigate(back)}
        />
      ) : (
        <>
          <p className="muted">{act === "new" ? "Name the file to commit it." : "Change the text to commit it."}</p>
          <div className="actions">
            <Link to={back}>Cancel</Link>
          </div>
        </>
      )}
    </Stack>
  );
}

type Found = { readonly refused: string } | { readonly held: Held | null };

/** find reads what a change starts from, and says why when there is nothing that can be changed. */
async function find(source: CodeSource, view: RepositoryView, signal: AbortSignal): Promise<Found> {
  if (!(await isBranch(source, view.ref, signal))) {
    return { refused: `${view.ref} is not a branch, and only a branch takes a commit.` };
  }
  if (view.act === "new") {
    return { held: null };
  }
  const blob = await source.blob(view.ref, view.file ?? "", signal);
  if (blob.kind !== "file" || blob.binary || blob.truncated || blob.encoding === "base64") {
    return { refused: "Only a whole text file is edited or deleted here. Use Git for this one." };
  }
  const content = blob.content ?? "";
  if (view.act === "edit" && endingsOf(content) === "mixed") {
    return { refused: "This file mixes line endings, which editing here would change. Use Git for this one." };
  }
  return { held: { content, blob: blob.id, commit: blob.commit } };
}

function Reading({
  source,
  view,
  where,
  act,
}: {
  readonly source: CodeSource;
  readonly view: RepositoryView;
  readonly where: Where;
  readonly act: Act;
}) {
  const read = useRead(useCallback((signal: AbortSignal) => find(source, view, signal), [source, view]));
  if (read.state === "loading") {
    return <Loading what="the file" />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what="This file" action={<Link to={where.back}>Back to the files</Link>} />;
  }
  if ("refused" in read.value) {
    return (
      <EmptyState title="This cannot be changed here">
        {read.value.refused} <Link to={where.back}>Back to the files</Link>.
      </EmptyState>
    );
  }
  return <Writing where={where} act={act} held={read.value.held} folder={view.path ?? ""} file={view.file ?? ""} />;
}

const titles: Readonly<Record<Act, string>> = { new: "New file", edit: "Edit a file", delete: "Delete a file" };

/** FileChange adds, edits or deletes one text file, as a commit on the branch or on a new one with a pull request. */
export function FileChange({
  slug,
  source,
  repo,
  view,
  mayWrite,
}: {
  readonly slug: string;
  readonly source: CodeSource;
  readonly repo: Schemas["GitRepository"];
  readonly view: RepositoryView;
  readonly mayWrite: boolean;
}) {
  const saving = useMemo(() => serverSaving(slug, repo.name), [slug, repo.name]);
  const target = repo.default_branch ?? "main";
  const act = view.act ?? "new";
  const branch = view.ref ?? target;
  const back = viewAddress(repo.name, {
    ...(view.ref === undefined ? {} : { ref: view.ref }),
    ...(view.file === undefined ? (view.path === undefined ? {} : { path: view.path }) : { file: view.file }),
  });
  if (!mayWrite) {
    return (
      <EmptyState title="You cannot change files here">
        {repo.archived ? "The repository is archived." : "Your role reads this repository and does not change it."}
      </EmptyState>
    );
  }
  return (
    <Card title={`${titles[act]} on ${branch}`}>
      <Reading source={source} view={view} act={act} where={{ saving, branch, target, back }} />
    </Card>
  );
}

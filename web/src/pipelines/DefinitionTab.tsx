import { Card } from "../kit/Card.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { viewAddress } from "../repositories/addresses.ts";
import { hasHidden } from "../repositories/code.ts";
import { FileView } from "../repositories/FileView.tsx";
import { HiddenNote, Name } from "../repositories/Name.tsx";
import { type FileRead, textOf } from "./definitionFile.tsx";
import { LazyEditor } from "./LazyEditor.tsx";
import { Refused } from "./Refused.tsx";
import type { Pipeline } from "./reads.ts";
import { fallbackName, readRunway, tooLong } from "./runway.ts";
import type { SaveTarget } from "./SaveBar.tsx";
import type { useChecked } from "./useChecked.ts";

/** DefinitionTab is the pipeline's file at the chosen ref, in the editor: a runway, the file, or both. */
export function DefinitionTab({
  pipeline,
  repository,
  branch,
  read,
  validate,
  number,
  save,
  noSave,
  onUnsaved,
}: {
  readonly pipeline: Pipeline;
  readonly repository: string;
  readonly branch: string;
  readonly read: FileRead;
  readonly validate: Parameters<typeof useChecked>[0];
  readonly number: number | undefined;
  /** Where a save goes, without the commit of the file, which is the one read here. */
  readonly save?: Omit<SaveTarget, "commit"> | undefined;
  readonly noSave?: string | undefined;
  /** Hears whether the editor holds changes that are not saved. */
  readonly onUnsaved?: ((unsaved: boolean) => void) | undefined;
}) {
  const open = (
    <Link to={viewAddress(repository, { ref: branch, file: pipeline.definition_path })}>
      open {pipeline.definition_path} in <Name>{repository}</Name>
    </Link>
  );
  if (read.state === "loading" || read.state === "failed" || read.value === null) {
    return (
      <Card title="The runway" focal={true}>
        {read.state === "failed" ? (
          <>
            <p>The runway is drawn from the pipeline file, and the file could not be read.</p>
            <Refused error={read.error} what="The pipeline file" permission="git.read" action={open} />
          </>
        ) : (
          <Loading what="the pipeline file" />
        )}
      </Card>
    );
  }
  const blob = read.value;
  const text = textOf(read);
  const long = tooLong(blob.size);
  if (text === null || long !== null) {
    return (
      <Card title="The file" focal={true}>
        <p role="note">
          The runway is not drawn and the file is not edited here:{" "}
          {long ?? "the file is not text the page can read, or it is larger than the server shows"}.
        </p>
        <FileView blob={blob} />
        <p>{open}</p>
      </Card>
    );
  }
  const drawn = readRunway(text, fallbackName(pipeline.definition_path));
  const hidden =
    drawn.ok && hasHidden(...drawn.definition.blocks.flatMap((b) => b.steps.flatMap((s) => [s.name, s.description])));
  return (
    <>
      {hidden || hasHidden(text) ? <HiddenNote what="name" /> : null}
      <LazyEditor
        key={`${branch}\n${blob.id}`}
        name={pipeline.name}
        at={{ path: pipeline.definition_path, branch, blob: blob.id }}
        initial={text}
        fallback={fallbackName(pipeline.definition_path)}
        validate={validate}
        number={number}
        {...(save === undefined ? {} : { save: { ...save, commit: blob.commit } })}
        noSave={noSave}
        onUnsaved={onUnsaved}
      />
      <p className="muted">
        <code>{pipeline.definition_path}</code> on <Name>{branch}</Name> of <Name>{repository}</Name>: {open}.
      </p>
    </>
  );
}

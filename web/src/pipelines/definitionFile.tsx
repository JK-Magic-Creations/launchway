import type { useRead } from "../app/useRead.ts";
import { Card } from "../kit/Card.tsx";
import { Name } from "../repositories/Name.tsx";
import type { Pipeline } from "./reads.ts";

export type FileRead = ReturnType<typeof useRead<import("../api/contract.gen.ts").Schemas["GitBlob"] | null>>;

/** textOf is the file's text when it is text the server showed whole, else nothing. */
export function textOf(read: FileRead): string | null {
  const blob = read.state === "done" ? read.value : null;
  const shown = blob?.kind === "file" && !blob.binary && blob.encoding !== "base64" && !blob.truncated;
  return shown ? (blob.content ?? "") : null;
}

/** Elsewhere says why there is no file to show: the pipeline's repository is not one this server can read. */
export function Elsewhere({
  pipeline,
  hosted,
}: {
  readonly pipeline: Pipeline;
  /** The repository is hosted here, but its address gives no name to look it up by. */
  readonly hosted: boolean;
}) {
  return (
    <Card title="The runway" focal={true}>
      <p>
        {hosted
          ? "The runway is drawn from the pipeline file, and the file cannot be read: the address of the pipeline's repository does not end in a repository name this server can look up."
          : "This pipeline's repository is not one this server hosts, so its file is not read here and no runway is drawn."}
      </p>
      <p className="muted">
        Its file is <code>{pipeline.definition_path}</code> in <Name>{pipeline.repository_url}</Name>.
      </p>
    </Card>
  );
}

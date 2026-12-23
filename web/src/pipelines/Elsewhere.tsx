import type { ReactNode } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import type { useRead } from "../app/useRead.ts";
import { Card } from "../kit/Card.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Stack } from "../kit/layout.tsx";
import { Time } from "../kit/Time.tsx";
import { hasHidden } from "../repositories/code.ts";
import { HiddenNote, Name } from "../repositories/Name.tsx";
import { runAddress } from "./addresses.ts";
import { Picture } from "./Picture.tsx";
import { Refused } from "./Refused.tsx";
import type { Pipeline } from "./reads.ts";
import { definitionOf, fallbackName } from "./runway.ts";

type StationFile = Schemas["PipelineFile"];
type Read = ReturnType<typeof useRead<StationFile | null>>;

/** drawnOf makes the runway from the graph the server's check made of the text. */
function drawnOf(file: StationFile, path: string) {
  const { graph, name } = file.check;
  if (graph === undefined) {
    return null;
  }
  const steps = new Map(graph.steps.map((s) => [s.name, s]));
  return definitionOf(
    name ?? fallbackName(path),
    graph.starts_on,
    graph.stages.map((stage) =>
      stage.map((step) => {
        const s = steps.get(step);
        return {
          name: step,
          conditional: s?.condition !== undefined,
          after: s?.after ?? "",
          ...(s?.description === undefined ? {} : { description: s.description }),
        };
      }),
    ),
  );
}

/** Where says where the file is edited: in its own repository, which this server only reads through a run. */
function Where({ pipeline }: { readonly pipeline: Pipeline }) {
  const address = pipeline.repository_url;
  return (
    <p className="muted">
      The file is edited in its own repository, not here: change <code>{pipeline.definition_path}</code> in{" "}
      {address.startsWith("https://") ? (
        <a href={address} rel="noreferrer">
          <Name>{address}</Name>
        </a>
      ) : (
        <Name>{address}</Name>
      )}{" "}
      and push.
    </p>
  );
}

function AsRead({ pipeline, file }: { readonly pipeline: Pipeline; readonly file: StationFile }) {
  const { commit, read_at, flight } = file;
  return (
    <p>
      As read by a Station
      {commit === undefined ? null : (
        <>
          {" "}
          from commit <code title={commit}>{commit.slice(0, 8)}</code>
        </>
      )}
      {read_at === undefined ? null : (
        <>
          {" "}
          on <Time at={read_at} />
        </>
      )}
      {flight === undefined ? (
        ", because somebody asked for it."
      ) : (
        <>
          , for <Link to={runAddress(pipeline.name, flight.number, flight.id)}>run {flight.number}</Link>.
        </>
      )}
    </p>
  );
}

function Problems({ problems }: { readonly problems: StationFile["check"]["problems"] }) {
  return problems.length === 0 ? null : (
    <ul className="file-errors" aria-label="Problems in the file">
      {problems.map((p) => {
        const words = [p.message, p.suggestion].filter((w) => w !== undefined && w !== "").join(" ");
        return <li key={`${p.line}:${p.path}:${words}`}>{p.line ? `Line ${p.line}: ${words}` : words}</li>;
      })}
    </ul>
  );
}

/** NotRead is what stands where the file would: it is being read, no run has read it, or it could not be asked for. */
function NotRead({
  pipeline,
  read,
  runs,
  run,
}: {
  readonly pipeline: Pipeline;
  readonly read: Read;
  readonly runs: number | null;
  readonly run: ReactNode;
}) {
  const failed = read.state === "failed" ? read.error : null;
  return (
    <Card title="The runway" focal={true}>
      {failed === null ? <Loading what="the file" /> : null}
      {failed?.kind === "not_found" ? (
        <Stack>
          <p>{runs === 0 ? "No run has read this pipeline's file yet." : failed.detail}</p>
          {run === null ? null : <div className="page-actions">{run}</div>}
        </Stack>
      ) : null}
      {failed === null || failed.kind === "not_found" ? null : (
        <Refused error={failed} what="The pipeline file" permission="pipelines.read" />
      )}
      <Where pipeline={pipeline} />
    </Card>
  );
}

/** Elsewhere is the runway and the file of a pipeline whose repository is hosted elsewhere, as a Station read them. */
export function Elsewhere(props: {
  readonly pipeline: Pipeline;
  readonly read: Read;
  /** How many runs the pipeline has shown, or null while they are read. */
  readonly runs: number | null;
  /** The button that runs the pipeline, for a person who may. */
  readonly run: ReactNode;
}) {
  const { pipeline, read } = props;
  if (read.state !== "done" || read.value === null) {
    return <NotRead {...props} />;
  }
  const file = read.value;
  const drawn = drawnOf(file, pipeline.definition_path);
  return (
    <Stack>
      <AsRead pipeline={pipeline} file={file} />
      {hasHidden(file.text) ? <HiddenNote what="name" /> : null}
      <Problems problems={file.check.problems} />
      {drawn === null ? (
        <p>No runway is drawn until the problems are put right.</p>
      ) : (
        <Picture definition={drawn} {...(file.flight === undefined ? {} : { number: file.flight.number })} />
      )}
      <Card title={file.form === "file" ? file.path : "The definition the run kept"}>
        <pre className="command">
          <code>{file.text}</code>
        </pre>
      </Card>
      <Where pipeline={pipeline} />
    </Stack>
  );
}

import { useCallback, useMemo, useState } from "react";
import { Failure } from "../access/Failure.tsx";
import { useOrganizationSlug } from "../access/memberSession.ts";
import { navigate } from "../kit/Link.tsx";
import { useParam, useQuery } from "../app/router.ts";
import { useAction } from "../app/useAction.ts";
import { useKeyset } from "../app/useKeyset.ts";
import { useRead } from "../app/useRead.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Page, Split, Stack } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { Time } from "../kit/Time.tsx";
import { viewAddress } from "../repositories/addresses.ts";
import { serverCode } from "../repositories/code.ts";
import { FileView } from "../repositories/FileView.tsx";
import { HiddenNote, Name } from "../repositories/Name.tsx";
import { RefPicker } from "../repositories/RefPicker.tsx";
import { hasHidden } from "../repositories/code.ts";
import { pipelineAddress, pipelinesAddress, runAddress } from "./addresses.ts";
import { Picture } from "./Picture.tsx";
import {
  type Flight,
  namePattern,
  type Pipeline,
  type PipelineSource,
  refPattern,
  repositoryNameOf,
  serverPipeline,
} from "./reads.ts";
import { Refused } from "./Refused.tsx";
import { fallbackName, readRunway, tooLong } from "./runway.ts";
import { flightTook, flightWords, shortCommit, startedBy } from "./words.ts";

/** How many runs are read at a time. */
const runsPage = 25;

function detailOf(f: Flight): string {
  return [
    flightWords[f.status],
    startedBy(f),
    f.ref,
    f.commit === undefined ? null : shortCommit(f.commit),
    flightTook(f),
  ]
    .filter((p): p is string => p !== null)
    .join(" · ");
}

/** RunRow is one run as a plain line: its number, then in words what state it is in, who started it, the ref and commit, and how
 * long it took; the time it began is at the end. Opening it opens the run. */
export function runRow(pipeline: string, f: Flight): ListRow {
  return {
    id: f.id,
    title: `Run ${f.number}`,
    detail: <Name>{detailOf(f)}</Name>,
    end: <Time at={f.created_at} relative={true} />,
    to: runAddress(pipeline, f.number, f.id),
  };
}

function Runs({ source, name }: { readonly source: PipelineSource; readonly name: string }) {
  const list = useKeyset(
    useCallback(
      (cursor: string | undefined, signal: AbortSignal) => source.flights(cursor, runsPage, signal),
      [source],
    ),
  );
  return (
    <Card title="Recent runs">
      {list.state === "loading" ? <Loading what="the runs" /> : null}
      {list.state === "failed" ? (
        <Refused error={list.error} what="The list of runs" permission="pipelines.read" />
      ) : null}
      {list.state === "done" ? (
        <>
          {list.items.length === 0 ? (
            <EmptyState title="No run yet">Start one, or push to the repository.</EmptyState>
          ) : (
            <RowList label={`Runs of ${name}, newest first`} rows={list.items.map((f) => runRow(name, f))} />
          )}
          {hasHidden(...list.items.map((f) => f.ref)) ? <HiddenNote what="name" /> : null}
          <ShowMore
            shown={list.items.length}
            more={list.more}
            reading={list.reading}
            failed={list.failed}
            onMore={list.readMore}
            label="Show older runs"
            after="older ones"
          />
        </>
      ) : null}
    </Card>
  );
}

function Hosted({
  source,
  pipeline,
  repository,
}: {
  readonly source: PipelineSource;
  readonly pipeline: Pipeline;
  readonly repository: string;
}) {
  const load = useCallback(
    (signal: AbortSignal) => source.file(repository, pipeline.default_branch, pipeline.definition_path, signal),
    [source, repository, pipeline.default_branch, pipeline.definition_path],
  );
  const read = useRead(load);
  const file = (
    <code>
      <Name>{pipeline.definition_path}</Name>
    </code>
  );
  const edit = (
    <p>
      To change the pipeline, edit the file in the repository:{" "}
      <Link to={viewAddress(repository, { ref: pipeline.default_branch, file: pipeline.definition_path })}>
        open {pipeline.definition_path} in <Name>{repository}</Name>
      </Link>
      . This page shows the file as it is on <Name>{pipeline.default_branch}</Name> and changes nothing.
    </p>
  );
  if (read.state === "loading") {
    return (
      <Card title="The runway" focal={true}>
        <Loading what="the pipeline file" />
      </Card>
    );
  }
  if (read.state === "failed") {
    return (
      <Card title="The runway" focal={true}>
        <p>The runway is drawn from the pipeline file, and the file could not be read.</p>
        <Refused error={read.error} what="The pipeline file" permission="git.read" action={edit} />
      </Card>
    );
  }
  const blob = read.value;
  const text =
    blob.kind === "file" && !blob.binary && blob.encoding !== "base64" && !blob.truncated ? blob.content : undefined;
  // The size is checked before the text is read: a file longer than the server reads is not read here either.
  const long = tooLong(blob.size);
  const runway =
    long !== null
      ? ({ ok: false, message: long } as const)
      : text === undefined
        ? null
        : readRunway(text, fallbackName(pipeline.definition_path, pipeline.name));
  return (
    <>
      {runway?.ok === true ? (
        <Picture definition={runway.definition} focal={true} />
      ) : (
        <Card title="The runway" focal={true}>
          <p role="note">
            {runway === null
              ? "The runway is not drawn: the file is not text the page can read, or it is larger than the server shows."
              : `The file could not be read as a pipeline: ${runway.message}.`}{" "}
            The file is shown as it is.
          </p>
        </Card>
      )}
      <Card title="The file">
        <p className="muted">
          {file} on <Name>{pipeline.default_branch}</Name>, read-only.
        </p>
        <FileView blob={blob} />
        {edit}
      </Card>
    </>
  );
}

/** Definition is the pipeline's runway and its file. The file is read from the repository the pipeline names when that repository is
 * hosted here (the pipeline says so by naming its id); a pipeline kept elsewhere has no file this server can read. */
function Definition({ source, pipeline }: { readonly source: PipelineSource; readonly pipeline: Pipeline }) {
  if (pipeline.repository_id === undefined) {
    return (
      <Card title="The runway" focal={true}>
        <p>
          This pipeline's repository is not one this server hosts, so its file is not read here and no runway is drawn.
        </p>
        <p className="muted">
          Its file is <code>{pipeline.definition_path}</code> in <Name>{pipeline.repository_url}</Name>.
        </p>
      </Card>
    );
  }
  return <Hosted source={source} pipeline={pipeline} repository={repositoryNameOf(pipeline.repository_url)} />;
}

/** Start is the one primary action of the page: a run at a branch or tag the repository has (a pipeline whose repository is hosted
 * here offers them to choose from), else at the default branch. */
function Start({
  source,
  slug,
  pipeline,
  repository,
  action,
}: {
  readonly source: PipelineSource;
  readonly slug: string;
  readonly pipeline: Pipeline;
  readonly repository: string | null;
  readonly action: ReturnType<typeof useAction>;
}) {
  const asked = useQuery().get("ref");
  const ref = asked !== null && refPattern.test(asked) ? asked : pipeline.default_branch;
  const code = useMemo(() => (repository === null ? null : serverCode(slug, repository)), [slug, repository]);
  const start = () =>
    action.run(async (signal) => {
      const flight = await source.start(ref === pipeline.default_branch ? undefined : ref, signal);
      navigate(runAddress(pipeline.name, flight.number, flight.id));
    });
  return (
    <>
      {code === null ? null : (
        <RefPicker source={code} current={ref} to={(chosen) => pipelineAddress(pipeline.name, chosen)} />
      )}
      <Button kind="primary" onClick={start} busy={action.busy}>
        Start a run
      </Button>
    </>
  );
}

/** The header of the page once the pipeline is read: where its file is, that it is archived, and the one primary action. */
function headerOf(
  props: {
    readonly source: PipelineSource;
    readonly slug: string;
    readonly action: ReturnType<typeof useAction>;
  },
  pipeline: Pipeline,
  repository: string | null,
) {
  return {
    lead: `${pipeline.definition_path} on ${pipeline.default_branch}${repository === null ? "" : ` in ${repository}`}.`,
    ...(pipeline.archived
      ? { badge: <Pill>Archived</Pill> }
      : { actions: <Start {...props} pipeline={pipeline} repository={repository} /> }),
  };
}

function Loaded({
  slug,
  name,
  source,
  onRetry,
}: {
  readonly slug: string;
  readonly name: string;
  readonly source: PipelineSource;
  readonly onRetry: () => void;
}) {
  const read = useRead(source.pipeline);
  const action = useAction();
  const pipeline = read.state === "done" ? read.value : null;
  const title =
    read.state === "failed" && read.error.kind === "not_found" ? "Pipeline not found" : (pipeline?.name ?? name);
  const repository =
    pipeline === null || pipeline.repository_id === undefined ? null : repositoryNameOf(pipeline.repository_url);
  return (
    <Page
      crumbs={[{ label: "Pipelines", to: pipelinesAddress }]}
      here={title}
      title={title}
      {...(pipeline === null ? {} : headerOf({ source, slug, action }, pipeline, repository))}
    >
      {read.state === "loading" ? <Loading what="the pipeline" /> : null}
      {read.state === "failed" ? (
        <Refused
          error={read.error}
          what="This pipeline"
          permission="pipelines.read"
          action={
            <>
              <Button onClick={onRetry}>Try again</Button> <Link to={pipelinesAddress}>Back to all pipelines</Link>
            </>
          }
        />
      ) : null}
      {action.error === null ? null : (
        <Failure
          error={action.error}
          action={<p>Starting a run needs the pipelines.run permission, and a pipeline that is not archived.</p>}
        />
      )}
      {pipeline === null ? null : (
        <Split ratio="2:1">
          <Stack>
            <Definition source={source} pipeline={pipeline} />
          </Stack>
          <Runs source={source} name={pipeline.name} />
        </Split>
      )}
    </Page>
  );
}

function Reading({ slug, name }: { readonly slug: string; readonly name: string }) {
  const [round, setRound] = useState(0);
  const source = useMemo(() => serverPipeline(slug, name), [slug, name]);
  return <Loaded key={round} slug={slug} name={name} source={source} onRetry={() => setRound(round + 1)} />;
}

/** ServerPipeline is one pipeline on real data: its runway drawn from its file as the repository has it, the file as text, and its
 * recent runs, newest first, each a link to the run. */
export function ServerPipeline() {
  const name = useParam("pipeline");
  const slug = useOrganizationSlug();
  if (slug === null) {
    return (
      <Page title={name}>
        <EmptyState title="Name your Organization first">
          <Link to="/organization">Open your Organization</Link> to read its pipelines.
        </EmptyState>
      </Page>
    );
  }
  if (!namePattern.test(name)) {
    return (
      <Page
        crumbs={[{ label: "Pipelines", to: pipelinesAddress }]}
        here="Pipeline not found"
        title="Pipeline not found"
      >
        <EmptyState title="No pipeline has this name">
          A pipeline's name starts with a letter or digit and holds letters, digits, dots, hyphens and underscores.{" "}
          <Link to={pipelinesAddress}>Back to all pipelines</Link>.
        </EmptyState>
      </Page>
    );
  }
  return <Reading key={`${slug}/${name}`} slug={slug} name={name} />;
}

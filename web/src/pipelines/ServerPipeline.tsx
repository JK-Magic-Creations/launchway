import { useCallback, useMemo, useRef, useState } from "react";
import { Failure } from "../access/Failure.tsx";
import { ApiError, settled } from "../api/http.ts";
import { useOrganizationSlug } from "../access/memberSession.ts";
import { navigate } from "../kit/Link.tsx";
import { useParam, useQuery } from "../app/router.ts";
import { useAction } from "../app/useAction.ts";
import { useKeyset } from "../app/useKeyset.ts";
import { useRead } from "../app/useRead.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Page, Split, Stack } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { Time } from "../kit/Time.tsx";
import { viewAddress } from "../repositories/addresses.ts";
import { serverCode } from "../repositories/code.ts";
import type { CodeSource } from "../repositories/source.ts";
import { FileView } from "../repositories/FileView.tsx";
import { Dotted, HiddenNote, Name } from "../repositories/Name.tsx";
import { RefPicker } from "../repositories/RefPicker.tsx";
import { hasHidden } from "../repositories/code.ts";
import { pipelineAddress, pipelinesAddress, runAddress } from "./addresses.ts";
import { Picture } from "./Picture.tsx";
import { keepShown, listEvery, type Next, usePoller } from "./poll.ts";
import {
  type Flight,
  namePattern,
  type Pipeline,
  type PipelineSource,
  refPattern,
  repositoryToRead,
  serverPipeline,
} from "./reads.ts";
import { Refused } from "./Refused.tsx";
import { fallbackName, readRunway, tooLong } from "./runway.ts";
import { flightTook, flightWords, shortCommit, startedBy } from "./words.ts";

/** How many runs are read at a time. */
const runsPage = 25;

/** RunRow is one run as a plain line: its number, then in words what state it is in, who started it, the ref and commit, and how
 * long it took; the time it began is at the end. Opening it opens the run. The ref and the commit come from the server, and each is
 * in a Name of its own. */
export function runRow(pipeline: string, f: Flight): ListRow {
  return {
    id: f.id,
    title: `Run ${f.number}`,
    detail: (
      <Dotted>
        {flightWords[f.status]}
        <Name>{startedBy(f)}</Name>
        <Name>{f.ref}</Name>
        {f.commit === undefined ? null : <Name>{shortCommit(f.commit)}</Name>}
        {flightTook(f)}
      </Dotted>
    ),
    end: <Time at={f.created_at} relative={true} />,
    to: runAddress(pipeline, f.number, f.id),
  };
}

/** useNewest reads the newest runs again now and then while the page is open, so that a run a push started shows, and one that ran
 * shows how it ended. The older runs read by "Show older runs" stay under them. */
function useNewest(source: PipelineSource, read: readonly Flight[] | null, onGap: () => void) {
  const [newest, setNewest] = useState<readonly Flight[] | null>(null);
  const round = useCallback(
    async (signal: AbortSignal): Promise<Next> => {
      const { items } = await source.flights(undefined, runsPage, signal);
      // So many runs since the last read that some are in neither: the list is read from the start again.
      const top = read?.[0]?.number;
      const oldest = items[items.length - 1];
      if (top !== undefined && oldest !== undefined && oldest.number > top + 1) {
        onGap();
        return "stop";
      }
      setNewest(items);
      return listEvery;
    },
    [source, read, onGap],
  );
  usePoller(round, read !== null, listEvery, keepShown);
  if (read === null || newest === null) {
    return read ?? [];
  }
  const oldest = newest[newest.length - 1];
  return oldest === undefined ? newest : [...newest, ...read.filter((f) => f.number < oldest.number)];
}

function Runs({ source, name }: { readonly source: PipelineSource; readonly name: string }) {
  const [round, setRound] = useState(0);
  return <RunList key={round} source={source} name={name} onAgain={() => setRound(round + 1)} />;
}

function RunList({
  source,
  name,
  onAgain,
}: {
  readonly source: PipelineSource;
  readonly name: string;
  readonly onAgain: () => void;
}) {
  const list = useKeyset(
    useCallback(
      (cursor: string | undefined, signal: AbortSignal) => source.flights(cursor, runsPage, signal),
      [source],
    ),
  );
  const runs = useNewest(source, list.state === "done" ? list.items : null, onAgain);
  return (
    <Card title="Recent runs">
      {list.state === "loading" ? <Loading what="the runs" /> : null}
      {list.state === "failed" ? (
        <Refused
          error={list.error}
          what="The list of runs"
          permission="pipelines.read"
          action={<Button onClick={onAgain}>Try again</Button>}
        />
      ) : null}
      {list.state === "done" ? (
        <>
          {runs.length === 0 ? (
            <EmptyState title="No run yet">Start one, or push to the repository.</EmptyState>
          ) : (
            <RowList label={`Runs of ${name}, newest first`} rows={runs.map((f) => runRow(name, f))} />
          )}
          {hasHidden(...runs.map((f) => f.ref)) ? <HiddenNote what="name" /> : null}
          <ShowMore
            shown={runs.length}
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
        : readRunway(text, fallbackName(pipeline.definition_path));
  return (
    <>
      {runway?.ok === true ? (
        <>
          <Picture definition={runway.definition} focal={true} />
          {hasHidden(...runway.definition.blocks.flatMap((b) => b.steps.flatMap((s) => [s.name, s.description]))) ? (
            <HiddenNote what="name" />
          ) : null}
        </>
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
function Definition({
  source,
  pipeline,
  repository,
}: {
  readonly source: PipelineSource;
  readonly pipeline: Pipeline;
  readonly repository: string | null;
}) {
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
  if (repository === null) {
    return (
      <Card title="The runway" focal={true}>
        <p>
          The runway is drawn from the pipeline file, and the file cannot be read: the address of the pipeline's
          repository does not end in a repository name this server can look up.
        </p>
        <p className="muted">
          Its file is <code>{pipeline.definition_path}</code> in <Name>{pipeline.repository_url}</Name>.
        </p>
      </Card>
    );
  }
  return <Hosted source={source} pipeline={pipeline} repository={repository} />;
}

/** hasRef says whether the repository has a branch or a tag of exactly this name: the lists of refs are searched by the name, a few
 * pages of each at most. */
async function hasRef(code: CodeSource, name: string, signal: AbortSignal): Promise<boolean> {
  for (const kind of ["branch", "tag"] as const) {
    let cursor: string | undefined;
    for (let page = 0; page < 3; page += 1) {
      const { items, next } = await code.refs({ kind, q: name, limit: 100 }, cursor, signal);
      if (items.some((r) => r.name === name)) {
        return true;
      }
      if (next === undefined) {
        break;
      }
      cursor = next;
    }
  }
  return false;
}

/** What a run starts at: ref is null while the page checks that the repository has the ref the address asks for, and ignored is the
 * ref the address asked for that the page did not use (it is no ref of the repository, or it cannot be checked here). */
type StartAt = { readonly ref: string | null; readonly ignored: string | null };

/** useStartAt decides the ref a run starts at: the default branch, or the ref of the address (?ref=) when the repository has that branch
 * or tag. An address cannot make the page start a run at a ref no one chose from the repository's own list. */
function useStartAt(code: CodeSource | null, pipeline: Pipeline): StartAt {
  const asked = useQuery().get("ref") ?? "";
  const home = pipeline.default_branch;
  const wanted = asked !== "" && asked !== home && refPattern.test(asked) ? asked : null;
  const check = useRead(
    useCallback(
      (signal: AbortSignal) =>
        wanted === null || code === null ? Promise.resolve(false) : hasRef(code, wanted, signal),
      [code, wanted],
    ),
  );
  if (asked === "" || asked === home) {
    return { ref: home, ignored: null };
  }
  if (wanted !== null && check.state === "loading") {
    return { ref: null, ignored: null };
  }
  return check.state === "done" && check.value ? { ref: asked, ignored: null } : { ref: home, ignored: asked };
}

/** StartFailed says why a run did not start: for a role that may not, the permission it lacks; for a refusal of the pipeline's state, the
 * server's own words; for anything else, what the kind of failure says. */
function StartFailed({ error }: { readonly error: unknown }) {
  return error instanceof ApiError && error.kind === "forbidden" ? (
    <ErrorState
      error={error}
      wording={{
        title: "Your role does not let you start a run",
        advice: "Starting a run needs the pipelines.run permission. Ask an Owner to give you a role that has it.",
      }}
    />
  ) : (
    <Failure error={error} />
  );
}

/** Start is the one primary action of the page: a run at the default branch, or at a branch or tag the repository has (a pipeline whose
 * repository is hosted here offers them to choose from). The button names the ref it runs at.
 *
 * It is drawn only when the pipeline's answer says the caller may run it (can.run). A right can be taken away while the page is open,
 * and the start then says which permission is lacking (StartFailed). */
function Start({
  source,
  pipeline,
  code,
  at,
  action,
}: {
  readonly source: PipelineSource;
  readonly pipeline: Pipeline;
  readonly code: CodeSource | null;
  readonly at: StartAt;
  readonly action: ReturnType<typeof useAction>;
}) {
  const { ref } = at;
  // One key for each start intended, kept until the server says yes or no to it: a press again after no answer makes no second run.
  const intent = useRef<{ readonly at: string | null; readonly key: string } | null>(null);
  const start = () =>
    action.run(async (signal) => {
      const asked = intent.current?.at === ref ? intent.current : { at: ref, key: crypto.randomUUID() };
      intent.current = asked;
      try {
        const chosen = ref === pipeline.default_branch ? undefined : (ref ?? undefined);
        const flight = await source.start(chosen, asked.key, signal);
        intent.current = null;
        navigate(runAddress(pipeline.name, flight.number, flight.id));
      } catch (err) {
        if (settled(err)) {
          intent.current = null;
        }
        throw err;
      }
    });
  return (
    <>
      {code === null ? null : (
        <RefPicker
          source={code}
          current={ref ?? pipeline.default_branch}
          to={(chosen) => pipelineAddress(pipeline.name, chosen)}
        />
      )}
      {ref === null ? (
        <Loading what="the ref" />
      ) : (
        <Button kind="primary" onClick={start} busy={action.busy}>
          Start a run at <Name>{ref}</Name>
        </Button>
      )}
    </>
  );
}

/** The header of the page once the pipeline is read: where its file is, that it is archived, and the one primary action. */
function headerOf(
  props: {
    readonly source: PipelineSource;
    readonly code: CodeSource | null;
    readonly at: StartAt;
    readonly action: ReturnType<typeof useAction>;
  },
  pipeline: Pipeline,
  repository: string | null,
) {
  return {
    lead: `${pipeline.definition_path} on ${pipeline.default_branch}${repository === null ? "" : ` in ${repository}`}.`,
    ...(pipeline.archived ? { badge: <Pill>Archived</Pill> } : {}),
    ...(pipeline.can?.run === true ? { actions: <Start {...props} pipeline={pipeline} /> } : {}),
  };
}

/** Opened is the page of a pipeline that is read: its header with the one action, the runway and its file, and the recent runs. */
function Opened({
  slug,
  source,
  pipeline,
}: {
  readonly slug: string;
  readonly source: PipelineSource;
  readonly pipeline: Pipeline;
}) {
  const action = useAction();
  const repository = pipeline.repository_id === undefined ? null : repositoryToRead(pipeline.repository_url);
  const code = useMemo(() => (repository === null ? null : serverCode(slug, repository)), [slug, repository]);
  const at = useStartAt(code, pipeline);
  return (
    <Page
      crumbs={[{ label: "Pipelines", to: pipelinesAddress }]}
      here={pipeline.name}
      title={pipeline.name}
      {...headerOf({ source, code, at, action }, pipeline, repository)}
    >
      {action.error === null ? null : <StartFailed error={action.error} />}
      {at.ignored === null || pipeline.can?.run !== true ? null : (
        <p role="note" className="muted">
          The address asks for the ref <Name>{at.ignored}</Name>, which is not a branch or a tag this page can find in
          the repository, so a run starts at <Name>{pipeline.default_branch}</Name>.
        </p>
      )}
      <Split ratio="2:1">
        <Stack>
          <Definition source={source} pipeline={pipeline} repository={repository} />
        </Stack>
        <Runs source={source} name={pipeline.name} />
      </Split>
    </Page>
  );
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
  if (read.state === "done") {
    return <Opened slug={slug} source={source} pipeline={read.value} />;
  }
  const title = read.state === "failed" && read.error.kind === "not_found" ? "Pipeline not found" : name;
  return (
    <Page crumbs={[{ label: "Pipelines", to: pipelinesAddress }]} here={title} title={title}>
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
  // The frame draws this page only for a signed-in person, whose session names the Organization.
  if (slug === null) {
    return null;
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

import { type ReactNode, useCallback, useMemo, useState } from "react";
import { useOrganizationSlug } from "../access/memberSession.ts";
import { useParam, useQuery } from "../app/router.ts";
import { useAction } from "../app/useAction.ts";
import { useKeyset } from "../app/useKeyset.ts";
import { useRead } from "../app/useRead.ts";
import { useMayChange } from "../app/viewer.ts";
import { Button } from "../kit/Button.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Link, navigate, warnBeforeLeaving } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Page, Stack } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { Tabs } from "../kit/Tabs.tsx";
import { Name } from "../repositories/Name.tsx";
import { RefPicker } from "../repositories/shared.tsx";
import type { CodeSource } from "../repositories/source.ts";
import { pipelineAddress, pipelinesAddress, runAddress } from "./addresses.ts";
import type { Committed } from "./CommitForm.tsx";
import { sentenceOf } from "./definition.ts";
import { type FileRead, textOf } from "./definitionFile.tsx";
import { LaterDefinitionTab, LaterElsewhere, LaterRunStarted } from "./later.tsx";
import { type PageReads, pageReads } from "./pageReads.ts";
import { keepShown, listEvery, type Next, usePoller } from "./poll.ts";
import { Refused } from "./Refused.tsx";
import { Running, RunsTab, runsPage } from "./RunsTab.tsx";
import { type Flight, namePattern, type Pipeline, type PipelineSource, refPattern, repositoryToRead } from "./reads.ts";
import { fallbackName, readRunway } from "./runway.ts";
import { Saved } from "./Saved.tsx";
import { StartFailed } from "./StartFailed.tsx";
import { useStartRun } from "./useStartRun.ts";
import { stateWords } from "./words.ts";
import "./pipelines.css";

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

/** hasRef says whether the repository has a branch or a tag of exactly this name: the lists of refs are searched by the name, a few
 * pages of each at most. */
async function kindOfRef(code: CodeSource, name: string, signal: AbortSignal): Promise<"branch" | "tag" | null> {
  for (const kind of ["branch", "tag"] as const) {
    let cursor: string | undefined;
    for (let page = 0; page < 3; page += 1) {
      const { items, next } = await code.refs({ kind, q: name, limit: 100 }, cursor, signal);
      if (items.some((r) => r.name === name)) {
        return kind;
      }
      if (next === undefined) {
        break;
      }
      cursor = next;
    }
  }
  return null;
}

/** What a run starts at: ref is null while the page checks that the repository has the ref the address asks for, and ignored is the
 * ref the address asked for that the page did not use (it is no ref of the repository, or it cannot be checked here). */
type StartAt = { readonly ref: string | null; readonly ignored: string | null; readonly tag?: boolean };

/** useStartAt decides the ref a run starts at: the default branch, or the ref of the address (?ref=) when the repository has that branch
 * or tag. An address cannot make the page start a run at a ref no one chose from the repository's own list. */
function useStartAt(code: CodeSource | null, pipeline: Pipeline): StartAt {
  const asked = useQuery().get("ref") ?? "";
  const home = pipeline.default_branch;
  const wanted = asked !== "" && asked !== home && refPattern.test(asked) ? asked : null;
  const check = useRead(
    useCallback(
      (signal: AbortSignal) =>
        wanted === null || code === null ? Promise.resolve(null) : kindOfRef(code, wanted, signal),
      [code, wanted],
    ),
  );
  if (asked === "" || asked === home) {
    return { ref: home, ignored: null };
  }
  if (wanted !== null && check.state === "loading") {
    return { ref: null, ignored: null };
  }
  return check.state === "done" && check.value !== null
    ? { ref: asked, ignored: null, tag: check.value === "tag" }
    : { ref: home, ignored: asked };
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
  unsaved,
}: {
  readonly source: PipelineSource;
  readonly pipeline: Pipeline;
  readonly code: CodeSource | null;
  readonly at: StartAt;
  readonly action: ReturnType<typeof useAction>;
  /** The editor holds changes a run would not take: saving them is what the page is for then. */
  readonly unsaved: boolean;
}) {
  const { ref } = at;
  const startRun = useStartRun(source);
  const start = () =>
    action.run(async (signal) => {
      const chosen = ref === pipeline.default_branch ? undefined : (ref ?? undefined);
      const flight = await startRun(ref, chosen, signal);
      navigate(runAddress(pipeline.name, flight.number, flight.id));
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
        <Button kind={unsaved ? "secondary" : "primary"} onClick={start} busy={action.busy}>
          <span>
            Start a run at <Name>{ref}</Name>
          </span>
        </Button>
      )}
    </>
  );
}

/** summaryOf is the line under the title: what the pipeline does, from its file, else where its file is. */
function summaryOf(pipeline: Pipeline, repository: string | null, branch: string, file: FileRead): string {
  const text = textOf(file);
  const read = text === null ? null : readRunway(text, fallbackName(pipeline.definition_path));
  return read?.ok === true
    ? sentenceOf(read.definition)
    : `The file ${pipeline.definition_path} on ${branch}${repository === null ? "" : ` of ${repository}`}.`;
}

/** The last result in words, beside the title, and whether the pipeline is archived. */
function badgeOf(pipeline: Pipeline, latest: Flight | undefined) {
  return (
    <>
      {latest === undefined ? null : <Pill>Last run: {stateWords(latest).toLowerCase()}</Pill>}
      {pipeline.archived ? <Pill>Archived</Pill> : null}
    </>
  );
}

type Tab = "definition" | "runs";

function tabAddress(pipeline: string, tab: Tab, ref: string): string {
  const base = pipelineAddress(pipeline, ref);
  return `${base}${base.includes("?") ? "&" : "?"}tab=${tab}`;
}

/** The tab the address asks for. */
function tabOf(asked: string | null): Tab {
  return asked === "runs" ? "runs" : "definition";
}

/** The file as a Station read it, for a pipeline whose repository this page cannot read, and whether no run has read one. */
function useStationFile(source: PipelineSource, wanted: boolean) {
  const read = useRead(
    useCallback(
      (signal: AbortSignal) => (wanted ? source.readByStation(signal) : Promise.resolve(null)),
      [source, wanted],
    ),
  );
  return { read, unread: read.state === "failed" && read.error.kind === "not_found" };
}

/** Outside is the definition of a pipeline whose repository is hosted elsewhere. */
function Outside({
  source,
  pipeline,
  read,
  runs,
  action,
}: {
  readonly source: PipelineSource;
  readonly pipeline: Pipeline;
  readonly read: ReturnType<typeof useStationFile>["read"];
  readonly runs: number | null;
  readonly action: ReturnType<typeof useAction>;
}) {
  const mayRun = pipeline.can?.run === true && !pipeline.archived;
  return (
    <LaterElsewhere
      pipeline={pipeline}
      read={read}
      runs={runs}
      run={mayRun ? <RunNow source={source} pipeline={pipeline} action={action} /> : null}
    />
  );
}

/** RunNow is the button shown where no Station has read the file: a run at the default branch, which reads it. */
function RunNow({
  source,
  pipeline,
  action,
}: {
  readonly source: PipelineSource;
  readonly pipeline: Pipeline;
  readonly action: ReturnType<typeof useAction>;
}) {
  const startRun = useStartRun(source);
  const start = () =>
    action.run(async (signal) => {
      const flight = await startRun(pipeline.default_branch, undefined, signal);
      navigate(runAddress(pipeline.name, flight.number, flight.id));
    });
  return (
    <Button kind="primary" onClick={start} busy={action.busy}>
      Run now
    </Button>
  );
}

/** The runs of the pipeline, newest first, read again now and then. */
function useRuns(source: PipelineSource, onAgain: () => void) {
  const list = useKeyset(
    useCallback(
      (cursor: string | undefined, signal: AbortSignal) => source.flights(cursor, runsPage, signal),
      [source],
    ),
  );
  return { list, runs: useNewest(source, list.state === "done" ? list.items : null, onAgain) };
}

/** The pipeline's file at the ref, when its repository is one that can be read. */
function useFile(source: PipelineSource, repository: string | null, ref: string | null, path: string, round: number) {
  return useRead(
    useCallback(
      (signal: AbortSignal) => {
        void round; // A new round reads the file again.
        return repository === null || ref === null ? Promise.resolve(null) : source.file(repository, ref, path, signal);
      },
      [source, repository, ref, path, round],
    ),
  );
}

/** shownAs keeps, in another address of the page, how the definition is shown now: as a runway, as the file or both. */
function shownAs(address: string): string {
  const view = new URLSearchParams(window.location.search).get("view");
  return view === null ? address : `${address}${address.includes("?") ? "&" : "?"}view=${encodeURIComponent(view)}`;
}

/** useSave is what the page does with its editor's commit: it keeps what was committed, to say it above the tabs, and reads the
 * file again, at the new branch when the commit made one. */
function useSave(
  reads: PageReads,
  pipeline: Pipeline,
  repository: string | null,
  at: StartAt,
  newest: Flight | undefined,
) {
  const [round, setRound] = useState(0);
  const [done, setDone] = useState<{ readonly committed: Committed; readonly before: number } | null>(null);
  const saving = useMemo(() => (repository === null ? null : reads.saving(repository)), [reads, repository]);
  const branch = at.ref ?? pipeline.default_branch;
  const onSaved = (committed: Committed) => {
    // The editor is drawn anew from the repository: what it held is in the commit.
    warnBeforeLeaving(null);
    setDone({ committed, before: newest?.number ?? 0 });
    if (committed.made.branch === branch) {
      setRound((r) => r + 1);
    } else {
      navigate(shownAs(pipelineAddress(pipeline.name, committed.made.branch)));
    }
  };
  const onTheirs = () => {
    warnBeforeLeaving(null);
    setRound((r) => r + 1);
  };
  // A Viewer is offered no way to save (WD-62): the server would refuse it.
  const may = useMayChange();
  const can = may && saving !== null && at.ref !== null && at.tag !== true;
  return {
    round,
    done,
    save: can ? { saving, target: pipeline.default_branch, onSaved, onTheirs } : undefined,
    noSave:
      may && at.tag === true
        ? `${branch} is a tag, and nothing can be committed to a tag. Choose a branch to save a change.`
        : undefined,
  };
}

/** After says what became of the page's last commit. */
function After({
  reads,
  pipeline,
  repository,
  saved,
}: {
  readonly reads: PageReads;
  readonly pipeline: Pipeline;
  readonly repository: string | null;
  readonly saved: ReturnType<typeof useSave>;
}) {
  if (saved.done === null || repository === null) {
    return null;
  }
  const { committed, before } = saved.done;
  return (
    <Saved key={committed.made.commit} committed={committed} repository={repository} target={pipeline.default_branch}>
      {pipeline.archived ? (
        <p>No run starts: this pipeline is archived.</p>
      ) : (
        <LaterRunStarted
          organization={reads.organization}
          pipeline={pipeline.name}
          pipelineId={pipeline.id}
          source={reads.source}
          committed={committed}
          before={before}
        />
      )}
    </Saved>
  );
}

/** Sections are the two parts of the page, and which one the address asks for. */
function Sections({
  pipeline,
  tab,
  branch,
  latest,
}: {
  readonly pipeline: Pipeline;
  readonly tab: Tab;
  readonly branch: string;
  readonly latest: number | undefined;
}) {
  const ref = branch === pipeline.default_branch ? "" : branch;
  return (
    <Tabs
      label={`${pipeline.name} sections`}
      current={tab}
      tabs={[
        {
          id: "runs",
          label: "Runs",
          to: tabAddress(pipeline.name, "runs", ref),
          ...(latest === undefined ? {} : { count: latest }),
        },
        { id: "definition", label: "Definition", to: tabAddress(pipeline.name, "definition", ref) },
      ]}
    />
  );
}

/** The header's right side for a person who may run the pipeline: the start button, and under it what a run takes. */
function StartBox({ branch, children }: { readonly branch: string; readonly children: ReactNode }) {
  return (
    <Stack gap="tight">
      <div className="page-actions">{children}</div>
      <p className="row-meta">
        A run takes the newest commit on <Name>{branch}</Name>.
      </p>
    </Stack>
  );
}

/** What is said above the tabs: an address that asks for a ref that is not there, and how the run going stands. */
function Notes({
  pipeline,
  at,
  children,
}: {
  readonly pipeline: Pipeline;
  readonly at: StartAt;
  readonly children: ReactNode;
}) {
  return (
    <>
      {pipeline.can?.run === true && at.ignored !== null ? (
        <p role="note" className="muted">
          The address asks for the ref <Name>{at.ignored}</Name>, which is not a branch or a tag this page can find in
          the repository, so a run starts at <Name>{pipeline.default_branch}</Name>.
        </p>
      ) : null}
      {children}
    </>
  );
}

/** Opened is the page of a pipeline that is read: what it does, how its last run went, its runs and its definition. */
function Opened({
  reads,
  pipeline,
  onAgain,
}: {
  readonly reads: PageReads;
  readonly pipeline: Pipeline;
  readonly onAgain: () => void;
}) {
  const { source } = reads;
  const action = useAction();
  const [unsaved, setUnsaved] = useState(false);
  const repository = pipeline.repository_id === undefined ? null : repositoryToRead(pipeline.repository_url);
  const code = useMemo(() => (repository === null ? null : reads.code(repository)), [reads, repository]);
  const at = useStartAt(code, pipeline);
  const branch = at.ref ?? pipeline.default_branch;

  const { list, runs } = useRuns(source, onAgain);
  const [latest] = runs;
  const saved = useSave(reads, pipeline, repository, at, latest);
  const file = useFile(source, repository, at.ref, pipeline.definition_path, saved.round);
  const validate = useMemo(() => reads.validate(pipeline.definition_path), [reads, pipeline.definition_path]);

  const asked = useQuery().get("tab");
  const tab = tabOf(asked);
  // Where no run has read the file, the button to run one is beside the sentence that says so, and nowhere else.
  const outside = useStationFile(source, repository === null && tab === "definition");
  const open = runs.find((f) => f.status === "running" || f.status === "queued");
  return (
    <Page
      crumbs={[{ label: "Pipelines", to: pipelinesAddress }]}
      here={pipeline.name}
      title={pipeline.name}
      lead={summaryOf(pipeline, repository, branch, file)}
      badge={badgeOf(pipeline, latest)}
      {...(pipeline.can?.run === true && !outside.unread
        ? {
            actions: (
              <StartBox branch={branch}>
                <Start source={source} pipeline={pipeline} code={code} at={at} action={action} unsaved={unsaved} />
              </StartBox>
            ),
          }
        : {})}
    >
      {action.error === null ? null : <StartFailed error={action.error} />}
      <Notes pipeline={pipeline} at={at}>
        {open === undefined ? null : <Running key={open.id} source={source} pipeline={pipeline.name} flight={open} />}
      </Notes>
      {repository === null ? null : <After reads={reads} pipeline={pipeline} repository={repository} saved={saved} />}
      {/* The tabs hold their own space above what they show. */}
      <Stack gap="tight">
        <Sections pipeline={pipeline} tab={tab} branch={branch} latest={latest?.number} />
        {tab === "runs" ? <RunsTab name={pipeline.name} list={list} runs={runs} onAgain={onAgain} /> : null}
        {tab === "definition" && repository !== null ? (
          <LaterDefinitionTab
            pipeline={pipeline}
            repository={repository}
            branch={branch}
            read={file}
            validate={validate}
            number={latest?.number}
            save={saved.save}
            noSave={saved.noSave}
            onUnsaved={setUnsaved}
          />
        ) : null}
        {tab === "definition" && repository === null ? (
          <Outside
            source={source}
            pipeline={pipeline}
            read={outside.read}
            runs={list.state === "done" ? runs.length : null}
            action={action}
          />
        ) : null}
      </Stack>
    </Page>
  );
}

function Loaded({
  name,
  reads,
  onRetry,
}: {
  readonly name: string;
  readonly reads: PageReads;
  readonly onRetry: () => void;
}) {
  const read = useRead(reads.source.pipeline);
  if (read.state === "done") {
    return <Opened reads={reads} pipeline={read.value} onAgain={onRetry} />;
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
  const reads = useMemo(() => pageReads(slug, name), [slug, name]);
  return <Loaded key={round} name={name} reads={reads} onRetry={() => setRound(round + 1)} />;
}

/** ServerPipeline is the page of one pipeline, in every build: its definition from the file as the repository has it, as a runway, as
 * text or both, and its recent runs, newest first, each a link to the run. */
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

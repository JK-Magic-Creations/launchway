import { useCallback, useState } from "react";
import { useParam } from "../app/router.ts";
import { useRead } from "../app/useRead.ts";
import { Bar } from "../kit/Bar.tsx";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { Facts } from "../kit/Facts.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Cell, Page, Split, Stack } from "../kit/layout.tsx";
import { Notice } from "../kit/Notice.tsx";
import { Pill } from "../kit/Pill.tsx";
import { RowList } from "../kit/RowList.tsx";
import type { LightState } from "../kit/Runway.tsx";
import { Time } from "../kit/Time.tsx";
import { SampleBadge } from "../projects/parts.tsx";
import { pipelineAddress, pipelinesAddress } from "./addresses.ts";
import type { RunDetail } from "./model.ts";
import { Picture } from "./Picture.tsx";
import { ResultPill } from "./parts.tsx";
import { readRunway } from "./runway.ts";
import { pipelinesSource } from "./source.ts";
import { Verdict } from "./Verdict.tsx";
import "./pipelines.css";
import "./editor.surface.css";

function Log({ run }: { readonly run: RunDetail }) {
  const keyed = (run.log?.lines ?? []).map((l, n) => ({ ...l, id: `log-${n}` }));
  return (
    <Card title={run.log === null ? "Log" : `Log of ${run.log.step}`} span={8}>
      {run.log === null ? (
        <p className="empty-line">Nothing failed, so there is no log to look at first. Open a step to read its log.</p>
      ) : (
        <section aria-label={`Output of ${run.log.step}`}>
          <pre className="log-text">
            {keyed.map((l) => (
              <span key={l.id} className={`log-${l.tone}`}>
                {l.at} {l.text}
                {"\n"}
              </span>
            ))}
          </pre>
        </section>
      )}
    </Card>
  );
}

function Side({ run }: { readonly run: RunDetail }) {
  return (
    <Cell span={4}>
      <Stack>
        {run.tests === null ? null : (
          <Card title="Tests">
            <p className="tests-line">
              <strong>{run.tests.passed.toLocaleString("en-US")} passed</strong>{" "}
              {run.tests.failed.length === 0 ? null : <Pill tone="bad">{`${run.tests.failed.length} failed`}</Pill>}
            </p>
            <RowList
              label="Failed tests"
              rows={run.tests.failed.map((t) => ({ id: t.name, title: t.name, detail: t.detail }))}
            />
          </Card>
        )}
        {run.coverage === null ? null : (
          <Card title="Coverage">
            <p className="tests-line">
              <strong>{run.coverage.percent}%</strong>{" "}
              <Pill tone={run.coverage.percent >= run.coverage.gate ? "ok" : "bad"}>
                {run.coverage.percent >= run.coverage.gate ? "Met the gate" : "Below the gate"}
              </Pill>
            </p>
            <p className="branch-line">
              {run.coverage.against}, and the gate asks {run.coverage.gate}%
            </p>
            <Bar label={`Coverage ${run.coverage.percent}% of 100`} value={run.coverage.percent} max={100} />
          </Card>
        )}
        <Card title="About this run">
          <Facts items={run.about.map((a) => ({ name: a.name, value: a.value }))} />
        </Card>
      </Stack>
    </Cell>
  );
}

/** verdictOf says how the run stands and what comes next. */
function verdictOf(run: RunDetail): { readonly state: LightState; readonly says: string; readonly next: string } {
  const at = (state: string) => run.steps.find((s) => s.state === state)?.name ?? "a step";
  switch (run.status) {
    case "failed":
      return {
        state: "failed",
        says: `${at("failed")} failed`,
        next: `${run.why ?? "A step failed."} Read its log, fix the cause and push, or run it again.`,
      };
    case "waiting":
      return {
        state: "hold",
        says: `Waiting at ${at("waiting")}`,
        next: "Nothing after this step starts until an owner says yes.",
      };
    case "running":
      return { state: "running", says: `${at("running")} is running`, next: `Started from ${run.ref}.` };
    case "passed":
      return { state: "ok", says: "Every step passed", next: `It took ${run.took}.` };
    default:
      return { state: "skipped", says: "This run did not finish", next: "It was stopped before its last step." };
  }
}

function Content({ run }: { readonly run: RunDetail }) {
  const [notice, setNotice] = useState<string | null>(null);
  const [text, setText] = useState<string | null>(null);
  const source = pipelinesSource();
  const detail = useRead(
    useCallback(
      (signal: AbortSignal) => (source === null ? Promise.resolve(null) : source.get(run.pipeline, signal)),
      [source, run.pipeline],
    ),
  );
  if (detail.state === "done" && detail.value !== null && text === null) {
    setText(detail.value.text);
  }
  const parsed = text === null ? null : readRunway(text, run.pipeline);
  const failed = run.steps.find((s) => s.state === "failed");
  const again = (words: string) =>
    setNotice(`Sample data: ${words} was not started. The server cannot start a run from this page yet.`);
  return (
    <Page
      crumbs={[
        { label: "Pipelines", to: pipelinesAddress },
        { label: run.pipeline, to: pipelineAddress(run.pipeline) },
      ]}
      here={`Run ${run.number}`}
      title={`Run ${run.number}`}
      lead={`${run.startedBy} pushed "${run.subject}" to ${run.ref} at ${run.commit}. It took ${run.took}.`}
      badge={
        <>
          <ResultPill status={run.status} />
          <SampleBadge />
        </>
      }
      actions={
        <>
          <Button onClick={() => again("the run")}>Re-run all</Button>
          {failed === undefined ? null : (
            <Button kind="primary" onClick={() => again(`the run from ${failed.name}`)}>
              {`Re-run from "${failed.name}"`}
            </Button>
          )}
        </>
      }
    >
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)}>
          {notice}
        </Notice>
      )}
      <Stack>
        <Verdict {...verdictOf(run)}>
          {parsed?.ok === true ? (
            <Picture definition={parsed.definition} results={run.steps} focal={false} across={true} />
          ) : (
            <p className="empty-line">The file of this run cannot be read as a pipeline.</p>
          )}
        </Verdict>
        <Split ratio="2:1">
          <Log run={run} />
          <Side run={run} />
        </Split>
      </Stack>
      <p className="branch-line">
        <Time at={run.at} relative={true} />
      </p>
    </Page>
  );
}

/** RunPage is one run: why it failed, in a sentence, the same picture as the definition with each step's result, the log of the step
 * that failed, its tests and coverage, and what the run was given. */
export function RunPage() {
  const name = useParam("pipeline");
  const number = Number(useParam("number"));
  const source = pipelinesSource();
  const load = useCallback(
    (signal: AbortSignal) =>
      source === null || Number.isNaN(number) ? Promise.resolve(null) : source.run(name, number, signal),
    [source, name, number],
  );
  const read = useRead(load);
  if (read.state === "loading") {
    return <Loading what="the run" />;
  }
  if (read.state === "failed") {
    return <ErrorState error={read.error} />;
  }
  return read.value === null ? (
    <Page title="Run not found">
      <EmptyState title="No run has this number">
        <Link to={pipelinesAddress}>Back to all pipelines</Link>.
      </EmptyState>
    </Page>
  ) : (
    <Content run={read.value} />
  );
}

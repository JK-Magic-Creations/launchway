import { memberSession, useOrganizationSlug } from "../../access/memberSession.ts";
import { Bar } from "../../kit/Bar.tsx";
import { Card } from "../../kit/Card.tsx";
import { EmptyState } from "../../kit/EmptyState.tsx";
import { Icon } from "../../kit/Icon.tsx";
import { Link } from "../../kit/Link.tsx";
import { Cell, Grid, Page } from "../../kit/layout.tsx";
import { Pill } from "../../kit/Pill.tsx";
import { useLearnReads } from "../home/reads.ts";
import { type Lesson, lessons } from "./lessons.ts";
import { type Progress, progressOf } from "./progress.ts";

const words: Readonly<Record<Progress, string>> = { done: "Done", todo: "To do", unknown: "Not known" };

function LessonCard({
  lesson,
  state,
  focal,
  span,
}: {
  readonly lesson: Lesson;
  readonly state: Progress;
  readonly focal: boolean;
  readonly span: 4 | 8;
}) {
  return (
    <Card title={focal ? "Next lesson" : words[state]} span={span} focal={focal}>
      <h3 className="lesson-title">
        {state === "done" ? <Icon name="check" /> : null} {lesson.title}
      </h3>
      <p>{lesson.text}</p>
      <p>
        <strong>To do:</strong> {lesson.task}
      </p>
      {lesson.to === null ? <Pill>{words[state]}</Pill> : <Link to={lesson.to}>Open it</Link>}
    </Card>
  );
}

function Lessons({ slug }: { readonly slug: string }) {
  const reads = useLearnReads(slug);
  const states = lessons.map((l) => ({ lesson: l, state: progressOf(l.id, reads) }));
  const done = states.filter((s) => s.state === "done").length;
  const next = states.find((s) => s.state !== "done");
  const rest = states.filter((s) => s !== next);
  return (
    <Grid>
      {next === undefined ? (
        <Card title="Your progress" span={12} focal={true}>
          <p className="start-count">
            <strong>{`All ${lessons.length} lessons are done`}</strong>
          </p>
          <Bar label={`${done} of ${lessons.length} lessons done`} value={done} max={lessons.length} />
        </Card>
      ) : (
        <>
          <LessonCard lesson={next.lesson} state={next.state} focal={true} span={8} />
          <Card title="Your progress" span={4} weight="quiet">
            <p className="start-count">
              <strong>{`${done} of ${lessons.length} done`}</strong>
            </p>
            <Bar label={`${done} of ${lessons.length} lessons done`} value={done} max={lessons.length} />
          </Card>
        </>
      )}
      <Cell span={12}>
        <details className="help">
          <summary>{`The other ${rest.length} lessons`}</summary>
          <Grid>
            {rest.map(({ lesson, state }) => (
              <LessonCard key={lesson.id} lesson={lesson} state={state} focal={false} span={4} />
            ))}
          </Grid>
        </details>
      </Cell>
    </Grid>
  );
}

/** Learn is the short lessons, one task each, with how far the person is judged from what their Organization holds. The lessons are
 * the same for everyone; the progress is read from the server. */
export function Learn() {
  const session = memberSession.useSession();
  const slug = useOrganizationSlug();
  return (
    <Page title="Learn" lead="Eight short lessons, in the order most people do them. Each is one task.">
      {session.state !== "signed-in" || slug === null ? (
        <EmptyState title="Name your Organization first">
          <Link to="/organization">Open your Organization</Link> to see how far you are.
        </EmptyState>
      ) : (
        <Lessons slug={slug} />
      )}
    </Page>
  );
}

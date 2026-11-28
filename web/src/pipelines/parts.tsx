import { onLink } from "../router";
import { pipelineHref, stateOfRow, stateWord, type PRow, type PState } from "./data";

const CLS: Record<PState, string> = { running: "pill-run", waiting: "pill-wait", passed: "pill-ok", failed: "pill-bad", canceled: "pill-idle", never: "pill-idle" };

/** The status of a pipeline's latest Flight, as a word in a pill. */
export function PillFor({ row, label }: { row: PRow; label?: string }) {
  const s = stateOfRow(row.latest);
  return <span className={"pill " + CLS[s]}>{label ?? stateWord[s]}</span>;
}

/** One dot for each step of the latest Flight; the words are for screen readers. */
export function StageDots({ steps }: { steps: { id: string; cls: string }[] }) {
  if (!steps.length) return null;
  const n = (c: string) => steps.filter((s) => s.cls === c).length;
  const words = [["ok", "passed"], ["run", "running"], ["warn", "waiting"], ["bad", "failed"], ["idle", "not started"]].filter(([c]) => n(c) > 0).map(([c, w]) => `${n(c)} ${w}`).join(", ");
  return (
    <span className="sd" role="img" aria-label={`${steps.length} steps: ${words}`}>
      {steps.slice(0, 14).map((s) => <i key={s.id} className={s.cls} title={s.id} />)}
      {steps.length > 14 && <span className="faint small">+{steps.length - 14}</span>}
    </span>
  );
}

/** The row's other actions. */
export function RowMenu({ row }: { row: PRow }) {
  const href = pipelineHref(row.repo, row.key);
  const repo = encodeURIComponent(row.repo);
  const file = row.key ? `?file=${encodeURIComponent(row.key)}` : "";
  return (
    <details className="pp-menu">
      <summary className="btn btn-sm" aria-label={`More for ${row.repo} / ${row.name}`}>⋯</summary>
      <div className="pop">
        <a href={href} onClick={onLink}>Open the pipeline</a>
        <a href={`${href}?tab=flights`} onClick={onLink}>All its Flights</a>
        <a href={`${href}?tab=ways`} onClick={onLink}>Ways to run it, schedules</a>
        <a href={`/projects/${repo}/pipeline/edit${file}`} onClick={onLink}>Edit the pipeline</a>
        <a href={`/projects/${repo}`} onClick={onLink}>Open the repository</a>
      </div>
    </details>
  );
}

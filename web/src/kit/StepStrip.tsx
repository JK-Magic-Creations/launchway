import { Light, type LightState } from "./Runway.tsx";

/** StepStrip is the runway of one run at its smallest: a light for each step, in the order they run, on pavement that is dark as far
 * as the run came. */
export function StepStrip({
  steps,
}: {
  readonly steps: readonly { readonly id: string; readonly state: LightState; readonly words: string }[];
}) {
  const came = steps.findLastIndex((s) => s.state === "ok" || s.state === "failed" || s.state === "running");
  return (
    <ol className="step-strip" aria-label="Steps, in the order they run">
      {steps.map((s, i) => (
        <li key={s.id} className={i <= came ? "way-step flown" : "way-step ahead"}>
          <Light state={s.state} />
          <span className="visually-hidden">{s.words}</span>
        </li>
      ))}
    </ol>
  );
}

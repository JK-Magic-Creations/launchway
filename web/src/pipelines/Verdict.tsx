import type { ReactNode } from "react";
import { Focal } from "../kit/layout.tsx";
import { Light, type LightState } from "../kit/Runway.tsx";
import "./pipelines.css";

/** Verdict is the first thing on a run's page: how it stands, in one sentence as large as the page allows, then what to do about it, then
 * its runway. */
export function Verdict({
  state,
  says,
  next,
  children,
}: {
  readonly state: LightState;
  readonly says: ReactNode;
  /** What happens next, or what the person does next. */
  readonly next: ReactNode;
  /** The runway of the run. */
  readonly children: ReactNode;
}) {
  return (
    <Focal>
      <section className={`verdict ${state}`} aria-label="How this run stands">
        <Light state={state} large={true} />
        <div>
          <h2>{says}</h2>
          <p>{next}</p>
        </div>
      </section>
      {children}
    </Focal>
  );
}

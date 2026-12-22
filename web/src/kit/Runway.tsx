import type { ReactNode } from "react";

/** How a thing on the runway stands. Each has a drawing of its own, so color is never the only difference; the words beside it carry the
 * meaning. "idle" is a step of a file, which stands in no run. */
export type LightState = "ok" | "failed" | "running" | "waiting" | "hold" | "skipped" | "idle";

/** Light is the round mark of one state, the same on the runway, in a row and beside a word. It is decorative: the words beside it say
 * what it means, so screen readers do not read it. */
export function Light({ state, large = false }: { readonly state: LightState; readonly large?: boolean }) {
  return <span className={large ? `light ${state} large` : `light ${state}`} aria-hidden="true" />;
}

/** RunwayStrip is the runway at its small size: the last runs of one thing, oldest first, so the newest is on the right. */
export function RunwayStrip({
  runs,
}: {
  readonly runs: readonly { readonly id: string; readonly state: LightState; readonly words: string }[];
}) {
  return (
    <ol className="strip" aria-label="Last runs, newest last">
      {runs.map((r) => (
        <li key={r.id} className="strip-run">
          <Light state={r.state} />
          <span className="visually-hidden">{r.words}</span>
        </li>
      ))}
    </ol>
  );
}

/** Runway is the pavement that steps stand on, at its two full sizes: "large" runs down the page, for a file and for a run of many
 * steps; "medium" runs across it, for a run, and turns down the page on a narrow screen. `all` says that every step passed, so that
 * the whole of it is lit. */
export function Runway({
  size,
  label,
  focal,
  all,
  children,
}: {
  readonly size: "medium" | "large";
  readonly label: string;
  readonly focal: boolean;
  readonly all: boolean;
  readonly children: ReactNode;
}) {
  return (
    <section
      className={all ? `runway ${size} all` : `runway ${size}`}
      aria-label={label}
      {...(focal ? { "data-kit": "focal", "data-weight": "focal", "data-focal": "" } : {})}
    >
      {children}
    </section>
  );
}

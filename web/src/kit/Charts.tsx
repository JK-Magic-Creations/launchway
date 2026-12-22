import type { LightState } from "./Runway.tsx";

// Two small charts of runs, drawn as SVG: their sizes are the drawing's own, and their colors are the tokens (kit.css). The words
// for who cannot see them are the chart's name.

/** The mark inside a bar that did not pass, so that color is never the only difference. A passed bar is plain. */
const marks: Partial<Readonly<Record<LightState, string>>> = {
  failed: "M-3 -3 3 3M3 -3-3 3",
  running: "M0 -3a3 3 0 1 1-3 3",
  waiting: "M-2 -3v6M2 -3v6",
  hold: "M-2 -3v6M2 -3v6",
  skipped: "M-3 0h6",
};

const runStep = 16;
const runWidth = 12;
const tallest = 34;
const shortest = 12;

/** One run of a thing: how it stands, and how long it took when it has ended. */
type Bar = { readonly id: string; readonly state: LightState; readonly words: string; readonly seconds: number | null };

/** RunBars is the last runs of one thing, oldest first, so the newest is on the right. A taller bar took longer. */
export function RunBars({ runs }: { readonly runs: readonly Bar[] }) {
  const longest = Math.max(1, ...runs.map((r) => r.seconds ?? 0));
  const width = Math.max(runs.length * runStep - (runStep - runWidth), 0);
  return (
    <svg
      className="run-bars"
      role="img"
      aria-label={`Last runs, newest last: ${runs.map((r) => r.words).join(", ")}`}
      width={width}
      height={tallest}
      viewBox={`0 0 ${width} ${tallest}`}
    >
      {runs.map((r, i) => {
        const height =
          r.seconds === null ? shortest + 4 : Math.round(shortest + (tallest - shortest) * (r.seconds / longest));
        const mark = marks[r.state];
        return (
          <g key={r.id}>
            <rect
              className={`bar-${r.state}`}
              x={i * runStep}
              y={tallest - height}
              width={runWidth}
              height={height}
              rx="2.5"
            />
            {mark === undefined ? null : (
              <path
                className={`mark-${r.state}`}
                d={mark}
                transform={`translate(${i * runStep + runWidth / 2} ${tallest - height / 2})`}
              />
            )}
          </g>
        );
      })}
    </svg>
  );
}

const dayStep = 20;
const dayWidth = 15;
const dayHeight = 66;

/** DayBars is what passed and what failed on each of some days, the failed above the passed; a day with neither is a line. */
export function DayBars({
  label,
  days,
}: {
  readonly label: string;
  readonly days: readonly { readonly at: number; readonly passed: number; readonly failed: number }[];
}) {
  const most = Math.max(1, ...days.map((d) => d.passed + d.failed));
  const unit = (dayHeight - 2) / most;
  const width = days.length * dayStep - (dayStep - dayWidth);
  return (
    <svg
      className="day-bars"
      role="img"
      aria-label={label}
      width={width}
      height={dayHeight}
      viewBox={`0 0 ${width} ${dayHeight}`}
    >
      {days.map((d, i) => {
        const x = i * dayStep;
        const passed = Math.round(d.passed * unit);
        const failed = Math.round(d.failed * unit);
        const gap = passed > 0 && failed > 0 ? 2 : 0;
        return (
          <g key={d.at}>
            {passed + failed === 0 ? (
              <rect className="day-none" x={x} y={dayHeight - 3} width={dayWidth} height="3" rx="1.5" />
            ) : null}
            {passed === 0 ? null : (
              <rect className="day-passed" x={x} y={dayHeight - passed} width={dayWidth} height={passed} rx="2" />
            )}
            {failed === 0 ? null : (
              <rect
                className="day-failed"
                x={x}
                y={dayHeight - passed - gap - failed}
                width={dayWidth}
                height={failed}
                rx="2"
              />
            )}
          </g>
        );
      })}
    </svg>
  );
}

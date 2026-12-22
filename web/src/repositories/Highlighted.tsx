import type { Run } from "./highlight.ts";
import "./highlight.css";

/** Runs draws one line's runs: each a text node, colored by its kind. Nothing of a file is ever read as HTML. */
export function Runs({ runs }: { readonly runs: readonly Run[] }) {
  // A run is named by where it starts in its line.
  let start = 0;
  return runs.map((run) => {
    const key = start;
    start += run.text.length;
    return run.kind === "" ? (
      run.text
    ) : (
      <span key={key} className={`syn-${run.kind}`}>
        {run.text}
      </span>
    );
  });
}

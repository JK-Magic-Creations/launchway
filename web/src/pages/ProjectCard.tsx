import { ago } from "../format";
import { Status, type State } from "../kit/Status";
import { onLink } from "../router";
import type { HomeProject } from "../organizeApi";
import { SpanFaint } from "../kit/bits";

/** One project as a card: its health on the default branch, what runs now, and its recent results. */
export function ProjectCard({ p, now }: { p: HomeProject; now: number }) {
  const state: State = p.needs > 0 ? "bad" : p.last === "failed" ? "bad" : p.last === "succeeded" ? "ok" : p.running > 0 ? "run" : "idle";
  const word = p.needs > 0 ? `${p.needs} need${p.needs === 1 ? "s" : ""} a look` : p.last === "failed" ? "Latest on the default branch failed" : p.last === "succeeded" ? "Latest on the default branch passed" : p.last ? p.last : "No result yet";
  return (
    <li className={"hm-card " + state}>
      <div className="hm-card-h"><Status state={state} label={word} /><a href={`/projects/${encodeURIComponent(p.name)}/pipeline`} onClick={onLink} className="hm-name">{p.name}</a>{p.favorite && <span aria-label="Favorite" title="Favorite">★</span>}</div>
      <div className="small">{word}{p.last_at ? <SpanFaint> · {ago(p.last_at, now)}</SpanFaint> : null}</div>
      <div className="small faint">{p.running > 0 ? <b>{p.running} running</b> : "Nothing running"}
        {p.history.length > 0 && <span className="trend hm-trend" role="img" aria-label={`Recent results: ${p.history.filter((h) => h === "succeeded").length} passed, ${p.history.filter((h) => h === "failed").length} failed`}>{[...p.history].reverse().map((h, i) => <i key={i} className={h === "succeeded" ? "ok" : h === "failed" ? "bad" : "skip"} />)}</span>}</div>
    </li>
  );
}

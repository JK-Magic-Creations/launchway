import { type MouseEvent, useEffect, useMemo, useRef, useState } from "react";
import { Button } from "../kit/Button.tsx";
import { Runs } from "./Highlighted.tsx";
import { highlight, languageOf } from "./highlight.ts";
import { type Marked, markedIn, useHash } from "./lineMarks.ts";

/** How many lines are drawn at first, and how many more each press adds: a file of a million short lines is never drawn whole at once. */
const page = 5000;

/** linesOf splits a file's text into its lines, without the end of line each keeps. */
function linesOf(text: string): readonly string[] {
  const all = text.split("\n").map((l) => l.replace(/\r$/, ""));
  if (all.length > 1 && all[all.length - 1] === "") {
    all.pop();
  }
  return all;
}

/** extend marks from the line already marked to the one pressed with Shift held. */
function extend(event: MouseEvent, marked: Marked, n: number): void {
  if (!event.shiftKey || marked === null) {
    return;
  }
  event.preventDefault();
  window.history.replaceState(null, "", `#L${Math.min(marked.from, n)}-L${Math.max(marked.from, n)}`);
  window.dispatchEvent(new Event("hashchange"));
}

/** CodeLines is a file's text with line numbers and colors. Each number is a link to its line; Shift and a press marks a stretch. */
export function CodeLines({ path, text }: { readonly path: string; readonly text: string }) {
  const lines = useMemo(() => linesOf(text), [text]);
  const marked = markedIn(useHash());
  const [asked, setAsked] = useState(page);
  // A line the address points at is drawn, however far down it is.
  const shown = Math.max(asked, marked === null ? 0 : marked.to);
  const drawn = Math.min(shown, lines.length);
  const colored = useMemo(() => highlight(lines.slice(0, drawn), languageOf(path)), [lines, drawn, path]);
  const list = useRef<HTMLOListElement>(null);
  const first = useRef(marked?.from);
  useEffect(() => {
    // The browser looked for the line before the file had arrived.
    if (first.current !== undefined) {
      list.current?.querySelector(`#L${first.current}`)?.scrollIntoView?.({ block: "center" });
    }
  }, []);
  const numbered = colored.map((runs, i) => ({ n: i + 1, runs }));
  // The gutter fits the largest number drawn: a width for five digits, and a wider one for six.
  const width = drawn >= 100000 ? "code-lines wide huge" : drawn >= 10000 ? "code-lines wide" : "code-lines";
  return (
    <section className="code-view" aria-label={`Contents of ${path}`}>
      <ol className={width} ref={list}>
        {numbered.map(({ n, runs }) => (
          <li
            key={n}
            id={`L${n}`}
            className={marked !== null && n >= marked.from && n <= marked.to ? "code-line marked" : "code-line"}
          >
            <a className="line-no" href={`#L${n}`} aria-label={`Line ${n}`} onClick={(e) => extend(e, marked, n)}>
              {n}
            </a>
            <Runs runs={runs} />
          </li>
        ))}
      </ol>
      {drawn < lines.length ? (
        <div className="actions">
          <p className="muted">
            The first {drawn.toLocaleString("en-US")} of {lines.length.toLocaleString("en-US")} lines are shown.
          </p>
          <Button onClick={() => setAsked(drawn + page)}>Show more lines</Button>
        </div>
      ) : null}
    </section>
  );
}

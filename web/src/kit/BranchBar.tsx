import type { ReactNode } from "react";
import type { BranchView, Check } from "./branch.ts";
import { Pill } from "./Pill.tsx";

function Result({ check }: { readonly check: Check }) {
  return <Pill tone={check.tone}>{check.words}</Pill>;
}

type Cell = { readonly id: string; readonly caption: string; readonly body: ReactNode };

/** cellsOf is the one place that says what is shown of a branch, so the bar and the table row can never differ. */
function cellsOf(view: BranchView): readonly Cell[] {
  return [
    {
      id: "pipelines",
      caption: `Pipelines on ${view.name}`,
      body:
        view.pipelines.length === 0 ? (
          <span className="branch-line">No pipeline</span>
        ) : (
          <ul className="branch-checks">
            {view.pipelines.map((p) => (
              <li key={p.pipeline}>
                <Result check={p} /> {p.pipeline}
              </li>
            ))}
          </ul>
        ),
    },
    {
      id: "tests",
      caption: `Tests on ${view.name}`,
      body:
        view.tests === null ? (
          <span className="branch-line">No run</span>
        ) : (
          <>
            <strong>{view.tests.coverage}</strong> <Result check={view.tests.coverageCheck} />
            <span className="branch-line">{view.tests.line}</span>
          </>
        ),
    },
    {
      id: "security",
      caption: `Security on ${view.name}`,
      body:
        view.security === null ? (
          <Pill>Not scanned</Pill>
        ) : (
          <>
            {view.security.pills.map((c) => (
              <Result key={c.words} check={c} />
            ))}
            <span className="branch-line">{view.security.line}</span>
          </>
        ),
    },
    {
      id: "live",
      caption: `Live from ${view.name}`,
      body:
        view.live === null ? (
          <span className="branch-line">Not live</span>
        ) : (
          <>
            <strong>{view.live.environment}</strong> <Result check={view.live.check} />
            <span className="branch-line">{view.live.line}</span>
          </>
        ),
    },
    {
      id: "pulls",
      caption: `Pull requests for ${view.name}`,
      body:
        view.pulls === null ? (
          <span className="branch-line">None</span>
        ) : (
          <>
            <strong>{view.pulls.title}</strong>
            <span className="branch-line">{view.pulls.line}</span>
          </>
        ),
    },
  ];
}

/** BranchBar shows what is true of one branch: its pipelines, tests and coverage, security scan, where it is live and its pull
 * requests. As a "bar" it stands under the tabs of the Code page with a caption over each part; as "cells" it is the cells of one row
 * of the Branches table, whose column headings are the captions. */
export function BranchBar({ view, as }: { readonly view: BranchView; readonly as: "bar" | "cells" }) {
  const cells = cellsOf(view);
  if (as === "cells") {
    return (
      <>
        {cells.map((c) => (
          <td key={c.id} data-heading={c.caption}>
            {c.body}
          </td>
        ))}
      </>
    );
  }
  return (
    <section
      className="branch-bar"
      aria-label={`Status of ${view.name}`}
      data-kit="focal"
      data-weight="focal"
      data-focal=""
    >
      {cells.map((c) => (
        <div key={c.id}>
          <p className="branch-caption">{c.caption}</p>
          {c.body}
        </div>
      ))}
    </section>
  );
}

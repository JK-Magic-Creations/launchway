import { useCallback, useState } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import { useKeyset } from "../app/useKeyset.ts";
import { Button } from "../kit/Button.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { Time } from "../kit/Time.tsx";
import { viewAddress } from "./addresses.ts";
import { Failed } from "./Failed.tsx";
import { Runs } from "./Highlighted.tsx";
import { highlight, languageOf, type Run } from "./highlight.ts";
import { Name } from "./Name.tsx";
import type { CodeSource } from "./source.ts";

type Answer = Schemas["GitBlame"];
type Line = { readonly n: number; readonly runs: readonly Run[] };
type Group = { readonly from: number; readonly commit: Schemas["GitBlameCommit"] | undefined; readonly lines: Line[] };

/** groups puts the lines that follow one another from one commit together. */
function groups(pages: readonly Answer[], path: string): readonly Group[] {
  const commits = new Map(pages.flatMap((p) => p.commits).map((c) => [c.id, c]));
  const lines = pages.flatMap((p) => p.lines);
  const colored = highlight(
    lines.map((l) => l.text),
    languageOf(path),
  );
  const out: Group[] = [];
  let last = "";
  for (const [i, l] of lines.entries()) {
    if (l.commit !== last) {
      out.push({ from: l.n, commit: commits.get(l.commit), lines: [] });
      last = l.commit;
    }
    out[out.length - 1]?.lines.push({ n: l.n, runs: colored[i] ?? [] });
  }
  return out;
}

function By({ group, repository }: { readonly group: Group; readonly repository: string }) {
  const c = group.commit;
  if (c === undefined) {
    return null;
  }
  return (
    <p className="blame-by">
      <Link to={viewAddress(repository, { tab: "commits", commit: c.id })}>
        <Name>{c.subject}</Name>
      </Link>
      <span>
        <Name>{c.author}</Name>, <Time at={c.at} relative={true} />
      </span>
      {c.previous === undefined ? null : (
        <Link to={viewAddress(repository, { ref: c.previous, file: c.path, as: "blame" })}>
          Before this change<span className="visually-hidden"> to line {group.from}</span>
        </Link>
      )}
    </p>
  );
}

function Lines({ source, repository, at, path, onRetry }: Props & { readonly onRetry: () => void }) {
  const load = useCallback(
    async (cursor: string | undefined, signal: AbortSignal) => {
      const answer = await source.blame(at, path, cursor === undefined ? 1 : Number(cursor), signal);
      return { items: [answer], next: answer.to < answer.total ? String(answer.to + 1) : undefined };
    },
    [source, at, path],
  );
  const read = useKeyset(load);
  if (read.state === "loading") {
    return <Loading what="who changed each line" />;
  }
  if (read.state === "failed") {
    return (
      <Failed error={read.error} what="The blame of this file" action={<Button onClick={onRetry}>Try again</Button>} />
    );
  }
  return (
    <>
      <ol className="blame" aria-label={`Who changed each line of ${path}`}>
        {groups(read.items, path).map((g) => (
          <li key={g.from} className="blame-group">
            <By group={g} repository={repository} />
            <ol className="code-lines">
              {g.lines.map((l) => (
                <li key={l.n} id={`L${l.n}`} className="code-line">
                  <a className="line-no" href={`#L${l.n}`} aria-label={`Line ${l.n}`}>
                    {l.n}
                  </a>
                  <Runs runs={l.runs} />
                </li>
              ))}
            </ol>
          </li>
        ))}
      </ol>
      <ShowMore
        shown={read.items.reduce((n, p) => n + p.lines.length, 0)}
        more={read.more}
        reading={read.reading}
        failed={read.failed}
        onMore={read.readMore}
      />
    </>
  );
}

type Props = {
  readonly source: CodeSource;
  readonly repository: string;
  readonly at: string;
  readonly path: string;
};

/** Blame shows a file with the commit that last changed each stretch of it, read from the server a part at a time. */
export function Blame(props: Props) {
  const [round, setRound] = useState(0);
  return <Lines key={round} {...props} onRetry={() => setRound(round + 1)} />;
}

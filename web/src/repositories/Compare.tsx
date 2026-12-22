import { useCallback } from "react";
import { useRead } from "../app/useRead.ts";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Focal, Stack, Toolbar } from "../kit/layout.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { Time } from "../kit/Time.tsx";
import { type RepositoryView, viewAddress } from "./addresses.ts";
import { Changes } from "./Changes.tsx";
import { hasHidden } from "./code.ts";
import { Failed } from "./Failed.tsx";
import { HiddenNote, Name } from "./Name.tsx";
import { RefPicker } from "./RefPicker.tsx";
import type { CodeSource } from "./source.ts";

type Props = { readonly source: CodeSource; readonly repository: string };

const count = (n: number, one: string) => `${n.toLocaleString("en-US")} ${one}${n === 1 ? "" : "s"}`;

function Result({
  source,
  repository,
  base,
  head,
  mayOpen,
}: Props & { readonly base: string; readonly head: string; readonly mayOpen: boolean }) {
  const read = useRead(
    useCallback((signal: AbortSignal) => source.compare({ base, head }, signal), [source, base, head]),
  );
  if (read.state === "loading") {
    return <Loading what="the comparison" />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what="This comparison" />;
  }
  const c = read.value;
  const least = c.counts_bounded ? "at least " : "";
  const rows: ListRow[] = c.commits.map((x) => ({
    id: x.id,
    title: x.subject,
    detail: (
      <>
        <Name>{x.author}</Name> · {x.id.slice(0, 10)}
      </>
    ),
    code: false,
    end: <Time at={x.authored_at} relative={true} />,
    to: viewAddress(repository, { tab: "commits", commit: x.id }),
  }));
  return (
    <>
      <Card title="Summary" focal={true}>
        <p>
          <code>
            <Name>{head}</Name>
          </code>{" "}
          is {least}
          {count(c.ahead, "commit")} ahead of and {least}
          {count(c.behind, "commit")} behind{" "}
          <code>
            <Name>{base}</Name>
          </code>
          . {count(c.files.length, "file")} changed, {c.additions} lines added and {c.deletions} removed.
        </p>
        {c.merge_base === undefined ? <p>The two share no history.</p> : null}
        {mayOpen && c.ahead > 0 ? (
          <p>
            <Link to={viewAddress(repository, { tab: "pulls", act: "new", base, head })}>Open a pull request</Link>
          </p>
        ) : null}
      </Card>
      {rows.length === 0 ? null : (
        <Card title={`Commits in ${head} that ${base} lacks`}>
          {hasHidden(...c.commits.map((x) => x.author)) ? <HiddenNote what="name" /> : null}
          <RowList label="Commits compared" rows={rows} />
          {c.commits_truncated ? (
            <p role="note" className="muted">
              There are more commits than are listed.
            </p>
          ) : null}
        </Card>
      )}
      <Card title="Changes">
        <Changes
          source={source}
          repository={repository}
          base={c.base}
          head={c.head}
          files={c.files}
          truncated={c.files_truncated}
        />
      </Card>
    </>
  );
}

/** Compare sets two branches, tags or commits side by side: how far apart they are, the commits and the files. */
export function Compare({
  source,
  repository,
  defaultBranch,
  view,
  mayOpen,
}: Props & { readonly defaultBranch: string; readonly view: RepositoryView; readonly mayOpen: boolean }) {
  const base = view.base ?? defaultBranch;
  const head = view.head ?? "";
  const to = (b: string, h: string) => viewAddress(repository, { tab: "compare", base: b, head: h });
  return (
    <Stack>
      <Toolbar>
        <span>Base</span>
        <RefPicker source={source} what="Base" current={base} to={(ref) => to(ref, head)} />
        <span>Compare</span>
        <RefPicker
          source={source}
          what="Compare"
          current={head === "" ? "Choose one" : head}
          to={(ref) => to(base, ref)}
        />
        {head === "" ? null : <Link to={to(head, base)}>Swap the two</Link>}
      </Toolbar>
      {head === "" ? (
        <Focal>
          <EmptyState title="Choose what to compare">
            Pick the branch or tag with the changes. The base is what it is set against.
          </EmptyState>
        </Focal>
      ) : (
        <Result
          key={`${base}\n${head}`}
          source={source}
          repository={repository}
          base={base}
          head={head}
          mayOpen={mayOpen}
        />
      )}
    </Stack>
  );
}

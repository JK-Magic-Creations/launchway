import { useState } from "react";
import type { Schemas } from "../api/contract.gen.ts";
import { useMayChange } from "../app/viewer.ts";
import { EmptyState } from "../kit/EmptyState.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { Link } from "../kit/Link.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Focal, Toolbar } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { SearchField } from "../kit/SearchField.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { type Column, Table } from "../kit/Table.tsx";
import { Time } from "../kit/Time.tsx";
import { viewAddress } from "./addresses.ts";
import { branchOf, hasHidden } from "./code.ts";
import type { BranchCore } from "./model.ts";
import { HiddenNote, Name } from "./Name.tsx";
import { Failed } from "./shared.tsx";
import type { CodeSource } from "./source.ts";
import { useDebounced, useRefs } from "./useRefs.ts";

type Kind = "branch" | "tag";

function apart(b: BranchCore): string {
  if (b.isDefault) {
    return "The default branch";
  }
  if (b.behind < 0 || b.ahead < 0) {
    return "Not counted";
  }
  const at = b.bounded === true ? "at least " : "";
  return `${at}${b.behind} behind · ${at}${b.ahead} ahead`;
}

function columns(kind: Kind, name: string, mayOpen: boolean): readonly Column<Schemas["GitRef"]>[] {
  const named: Column<Schemas["GitRef"]> = {
    heading: kind === "branch" ? "Branch" : "Tag",
    cell: (r) => (
      <>
        <Link to={viewAddress(name, { ref: r.name })}>
          <code>
            <Name>{r.name}</Name>
          </code>
        </Link>{" "}
        {r.is_default ? <Pill>default</Pill> : null}
        {r.tag_message === undefined ? null : (
          <span className="muted">
            {" "}
            <Name>{r.tag_message}</Name>
          </span>
        )}
      </>
    ),
  };
  const last: Column<Schemas["GitRef"]> = {
    heading: "Last commit",
    cell: (r) => {
      const b = branchOf(r);
      return (
        <>
          {b.commit.subject}
          <span className="muted">
            {" "}
            · <Name>{b.commit.author}</Name> · <Time at={b.commit.at} relative={true} />
          </span>
        </>
      );
    },
  };
  const compared: Column<Schemas["GitRef"]> = {
    heading: "Compared with the default branch",
    cell: (r) => (
      <>
        {apart(branchOf(r))}
        {r.is_default ? null : (
          <>
            {" "}
            <Link to={viewAddress(name, { tab: "compare", head: r.name })}>
              Compare<span className="visually-hidden"> {r.name}</span>
            </Link>
            {!mayOpen || branchOf(r).ahead === 0 ? null : (
              <>
                {" "}
                <Link to={viewAddress(name, { tab: "pulls", act: "new", head: r.name })}>
                  Open pull request<span className="visually-hidden"> from {r.name}</span>
                </Link>
              </>
            )}
          </>
        )}
      </>
    ),
  };
  const history: Column<Schemas["GitRef"]> = {
    heading: "History",
    cell: (r) => <Link to={viewAddress(name, { tab: "commits", ref: r.name })}>Commits</Link>,
  };
  return kind === "branch" ? [named, last, compared, history] : [named, last, history];
}

const noneWords = { branch: "No branches yet", tag: "No tags yet" } as const;
const readingWords = { branch: "the branches", tag: "the tags" } as const;

function Body({
  read,
  kind,
  q,
  name,
}: {
  readonly read: ReturnType<typeof useRefs>;
  readonly kind: Kind;
  readonly q: string;
  readonly name: string;
}) {
  const mayOpen = useMayChange();
  if (read.state === "loading") {
    return <Loading what={readingWords[kind]} />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what={kind === "branch" ? "The list of branches" : "The list of tags"} />;
  }
  return (
    <>
      {hasHidden(...read.items.flatMap((r) => [r.name, r.tag_message, r.tip.author])) ? (
        <HiddenNote what="name" />
      ) : null}
      {read.items.length === 0 ? (
        <EmptyState title={q === "" ? noneWords[kind] : "Nothing matches"}>
          {q === "" ? "Push one and it is listed." : "Clear the search to see them all."}
        </EmptyState>
      ) : (
        <Focal>
          <Table
            caption={kind === "branch" ? `Branches of ${name}` : `Tags of ${name}`}
            rowKey={(r) => r.name}
            rows={read.items}
            columns={columns(kind, name, mayOpen)}
          />
        </Focal>
      )}
      <ShowMore
        shown={read.items.length}
        more={read.more}
        reading={read.reading}
        failed={read.failed}
        onMore={read.readMore}
      />
    </>
  );
}

/** ServerBranches lists the branches, or the tags, of the repository a page at a time: what each ends at, and how far each branch is
 * from the default branch as the server counts it. What no operation answers yet (pipelines, tests, security, where it is live, pull
 * requests) is not shown. */
export function ServerBranches({ source, name }: { readonly source: CodeSource; readonly name: string }) {
  const [kind, setKind] = useState<Kind>("branch");
  const [q, setQ] = useState("");
  const read = useRefs(source, kind, useDebounced(q));
  return (
    <>
      <Toolbar>
        <FilterTabs<Kind>
          label="Branches or tags"
          value={kind}
          onChange={setKind}
          options={[
            { id: "branch", label: "Branches" },
            { id: "tag", label: "Tags" },
          ]}
        />
        <div className="field grow">
          <SearchField label={kind === "branch" ? "Find a branch" : "Find a tag"} value={q} onChange={setQ} />
        </div>
      </Toolbar>
      <Body read={read} kind={kind} q={q} name={name} />
    </>
  );
}

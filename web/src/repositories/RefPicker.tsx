import { useEffect, useId, useRef, useState } from "react";
import { Button } from "../kit/Button.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { Loading } from "../kit/Loading.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { SearchField } from "../kit/SearchField.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { Pill } from "../kit/Pill.tsx";
import { Failed } from "./Failed.tsx";
import type { CodeSource } from "./source.ts";
import { useDebounced, useRefs } from "./useRefs.ts";

type Kind = "branch" | "tag";

function Choices({
  source,
  kind,
  q,
  to,
}: {
  readonly source: CodeSource;
  readonly kind: Kind;
  readonly q: string;
  readonly to: (ref: string) => string;
}) {
  const read = useRefs(source, kind, useDebounced(q));
  if (read.state === "loading") {
    return <Loading what={kind === "branch" ? "the branches" : "the tags"} />;
  }
  if (read.state === "failed") {
    return <Failed error={read.error} what="The list" />;
  }
  const rows: ListRow[] = read.items.map((r) => ({
    id: r.name,
    title: <code>{r.name}</code>,
    to: to(r.name),
    ...(r.is_default ? { end: <Pill>default</Pill> } : {}),
  }));
  return (
    <>
      {rows.length === 0 ? (
        <EmptyState title={q === "" ? (kind === "branch" ? "No branches yet" : "No tags yet") : `No ${kind} matches`} />
      ) : (
        <RowList label={kind === "branch" ? "Branches to open" : "Tags to open"} rows={rows} />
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

/** RefPicker chooses the branch or the tag to look at: the one now shown on a button, and, opened, the branches and the tags of the
 * repository to find by name and open. Each choice is a link, so it can be opened in another tab. Nothing is read until it is opened. */
export function RefPicker({
  source,
  current,
  to,
}: {
  readonly source: CodeSource;
  /** The ref shown now, as words. */
  readonly current: string;
  readonly to: (ref: string) => string;
}) {
  const [open, setOpen] = useState(false);
  const [kind, setKind] = useState<Kind>("branch");
  const [q, setQ] = useState("");
  const panel = useId();
  const wrap = useRef<HTMLDivElement>(null);
  // Escape closes the panel and returns to the button that opened it.
  useEffect(() => {
    if (!open) {
      return;
    }
    const close = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setOpen(false);
        wrap.current?.querySelector<HTMLElement>("button")?.focus();
      }
    };
    document.addEventListener("keydown", close);
    return () => document.removeEventListener("keydown", close);
  }, [open]);
  return (
    <div className="ref-picker" ref={wrap}>
      <Button expanded={open} controls={panel} onClick={() => setOpen(!open)} label={`Branch or tag: ${current}`}>
        {current}
      </Button>
      {open ? (
        <div id={panel} className="ref-panel">
          <FilterTabs<Kind>
            label="Branches or tags"
            value={kind}
            onChange={setKind}
            options={[
              { id: "branch", label: "Branches" },
              { id: "tag", label: "Tags" },
            ]}
          />
          <SearchField label={kind === "branch" ? "Find a branch" : "Find a tag"} value={q} onChange={setQ} />
          <Choices key={kind} source={source} kind={kind} q={q} to={to} />
        </div>
      ) : null}
    </div>
  );
}

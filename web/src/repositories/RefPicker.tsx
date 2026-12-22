import { useEffect, useId, useRef, useState } from "react";
import { Button } from "../kit/Button.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Pill } from "../kit/Pill.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { SearchField } from "../kit/SearchField.tsx";
import { ShowMore } from "../kit/ShowMore.tsx";
import { hasHidden } from "./code.ts";
import { Failed } from "./Failed.tsx";
import { HiddenNote, Name } from "./Name.tsx";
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
    return <Failed error={read.error} what={kind === "branch" ? "The list of branches" : "The list of tags"} />;
  }
  const rows: ListRow[] = read.items.map((r) => ({
    id: r.name,
    title: (
      <code>
        <Name>{r.name}</Name>
      </code>
    ),
    to: to(r.name),
    ...(r.is_default ? { end: <Pill>default</Pill> } : {}),
  }));
  return (
    <>
      {hasHidden(...read.items.map((r) => r.name)) ? <HiddenNote what="name" /> : null}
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
  what = "Branch or tag",
}: {
  readonly source: CodeSource;
  /** What the choice is for, as the button is named. */
  readonly what?: string;
  /** The ref shown now, as words. */
  readonly current: string;
  readonly to: (ref: string) => string;
}) {
  const [open, setOpen] = useState(false);
  const [kind, setKind] = useState<Kind>("branch");
  const [q, setQ] = useState("");
  const panel = useId();
  const wrap = useRef<HTMLDivElement>(null);
  // Escape closes the panel and returns to the button that opened it, when the focus is in the picker; a click outside closes it too.
  useEffect(() => {
    if (!open) {
      return;
    }
    const close = (e: KeyboardEvent) => {
      if (e.key === "Escape" && wrap.current?.contains(document.activeElement) === true) {
        setOpen(false);
        wrap.current?.querySelector<HTMLElement>("button")?.focus();
      }
    };
    const outside = (e: Event) => {
      if (e.target instanceof Node && wrap.current?.contains(e.target) === false) {
        setOpen(false);
      }
    };
    // Choosing a ref is following a link: the panel closes (a link opened in another tab by a modified click leaves it open).
    const chosen = (e: MouseEvent) => {
      const plain = !(e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) && e.button === 0;
      if (plain && e.target instanceof Element && e.target.closest(".ref-panel a") !== null) {
        setOpen(false);
      }
    };
    document.addEventListener("keydown", close);
    document.addEventListener("pointerdown", outside);
    document.addEventListener("click", chosen);
    return () => {
      document.removeEventListener("keydown", close);
      document.removeEventListener("pointerdown", outside);
      document.removeEventListener("click", chosen);
    };
  }, [open]);
  return (
    <div className="ref-picker" ref={wrap}>
      <Button expanded={open} controls={panel} onClick={() => setOpen(!open)} label={`${what}: ${current}`}>
        <Name>{current}</Name>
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

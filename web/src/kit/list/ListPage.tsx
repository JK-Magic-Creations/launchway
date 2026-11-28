import { useEffect, useRef, type ReactNode } from "react";
import { Tabs } from "../Tabs";
import { PageHead, EmptyState } from "../layout";
import { Icon } from "../Icon";
import { ActionMenu, type MenuEntry } from "../ActionMenu";
import { pageNumbers } from "./view";
import "./list.css";

// The pieces every list page is made of, in the order a person reads them: a header with one primary action, a toolbar
// (tabs, search, filters, sort), the rows or their stand-ins (loading, error, empty), and a pager.

// ---- header ----

/** The title row: an optional trail above, the title, one line of description, ONE primary action at the right and the
 * secondary actions in a menu behind "More actions". */
export function ListHeader({ eyebrow, title, description, primary, more }: { eyebrow?: ReactNode; title: ReactNode; description?: ReactNode; primary?: ReactNode; more?: MenuEntry[] }) {
  const actions = (primary || (more && more.length > 0))
    ? <>{more && more.length > 0 && <ActionMenu label="More" ariaLabel="More actions" entries={more} />}{primary}</>
    : undefined;
  return <PageHead eyebrow={eyebrow} title={title} sentence={description} actions={actions} />;
}

// ---- toolbar ----

export interface ListTab { id: string; label: string; count?: number }
export interface ListFilter { id: string; label: string; allLabel: string; value: string; options: { value: string; label: string }[] }

/** Tabs with a count only when it is above zero; a search box that "/" focuses; filter selects that hide when there is
 * nothing to choose between (unless one is set, so it can be taken off); and a sort select. The tabs scroll on a phone. */
export function ListToolbar({ noun, tabs, tab, onTab, q, onQ, filters, onFilter, sorts, sort, onSort }: {
  noun: string;
  tabs: ListTab[]; tab: string; onTab: (id: string) => void;
  q: string; onQ: (text: string) => void;
  filters?: ListFilter[]; onFilter?: (id: string, value: string) => void;
  sorts: { id: string; label: string }[]; sort: string; onSort: (id: string) => void;
}) {
  const find = useRef<HTMLInputElement>(null);
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key !== "/" || e.ctrlKey || e.metaKey || e.altKey || e.defaultPrevented) return;
      const t = e.target as HTMLElement | null;
      if (t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))) return;
      e.preventDefault(); find.current?.focus();
    };
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, []);
  const shownFilters = (filters ?? []).filter((f) => f.options.length >= 2 || f.value !== "");
  return (
    <div className="lk-toolbar">
      {tabs.length > 1 && (
        <div className="lk-tabs">
          <Tabs label={`Which ${noun}`} on={tab} onChange={onTab} tabs={tabs.map((t) => ({ id: t.id, label: <>{t.label}{t.count && t.count > 0 ? <span className="lk-count">{t.count}</span> : null}</> }))} />
        </div>
      )}
      <div className="lk-controls">
        <label className="lk-find">
          <Icon name="search" size="s" />
          <input ref={find} type="search" aria-label={`Filter ${noun}`} placeholder={`Filter ${noun}`} aria-keyshortcuts="/" value={q} onChange={(e) => onQ(e.target.value)} />
          <kbd aria-hidden="true">/</kbd>
        </label>
        <div className="lk-selects">
          {shownFilters.map((f) => (
            <select key={f.id} aria-label={f.label} value={f.value} onChange={(e) => onFilter?.(f.id, e.target.value)}>
              <option value="">{f.allLabel}</option>
              {f.options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
            </select>
          ))}
          {sorts.length > 1 && (
            <select aria-label="Sort" value={sort} onChange={(e) => onSort(e.target.value)}>
              {sorts.map((s) => <option key={s.id} value={s.id}>Sort: {s.label.toLowerCase()}</option>)}
            </select>
          )}
        </div>
      </div>
    </div>
  );
}

// ---- rows ----

export interface ListColumn { id: string; header: string; /** a CSS track, such as "1.4fr" (default) */ width?: string }
export interface ListRow {
  key: string;
  /** The leading tile: an icon or a letter. */
  tile?: ReactNode;
  /** The name, as the link that opens the thing. */
  name: ReactNode;
  /** The lines under the name (description, then facts). */
  lines?: ReactNode[];
  /** One cell for each column after the first (the name's own). */
  cells: ReactNode[];
  /** The follow star, and the row's "more" menu. */
  star?: ReactNode;
  menu?: ReactNode;
}

/** The rows as an ARIA table: the first column is the name (with its tile and lines), then the columns, then a star and a menu.
 * On a phone the header goes away and each cell is a line that names itself. */
export function ListRows({ label, nameHeader, columns, rows }: { label: string; nameHeader: string; columns: ListColumn[]; rows: ListRow[] }) {
  const tracks = ["44px", "minmax(0, 2.4fr)", ...columns.map((c) => `minmax(0, ${c.width ?? "1.2fr"})`), "36px", "36px"].join(" ");
  return (
    <div className="lk-rows" role="table" aria-label={label} style={{ "--lk-cols": tracks } as React.CSSProperties}>
      <div className="lk-head" role="row">
        <div role="columnheader"><span className="visually-hidden">Type</span></div>
        <div role="columnheader">{nameHeader}</div>
        {columns.map((c) => <div key={c.id} role="columnheader">{c.header}</div>)}
        <div role="columnheader"><span className="visually-hidden">Follow</span></div>
        <div role="columnheader"><span className="visually-hidden">More</span></div>
      </div>
      {rows.map((r) => (
        <div key={r.key} className="lk-row" role="row">
          <div className="lk-tile" role="cell" aria-hidden="true">{r.tile}</div>
          <div className="lk-name" role="cell">
            {r.name}
            {r.lines?.map((l, i) => l ? <div key={i} className={i === 0 ? "lk-line" : "lk-line lk-faint"}>{l}</div> : null)}
          </div>
          {columns.map((c, i) => <div key={c.id} className="lk-cell" role="cell" data-label={c.header}>{r.cells[i]}</div>)}
          <div className="lk-end" role="cell">{r.star}</div>
          <div className="lk-end" role="cell">{r.menu}</div>
        </div>
      ))}
    </div>
  );
}

// ---- loading, error, empty ----

/** Stand-in rows while the first read is out. */
export function ListSkeleton({ noun }: { noun: string }) {
  return (
    <div className="lk-skeleton" role="status" aria-busy="true">
      <span className="visually-hidden">Loading {noun}…</span>
      {[0, 1, 2, 3, 4].map((i) => <div key={i} className="lk-sk-row" aria-hidden="true"><i /><span /><span /></div>)}
    </div>
  );
}

/** What went wrong, in words, and the way to try again. */
export function ListError({ error, onRetry }: { error: unknown; onRetry: () => void }) {
  const text = error instanceof Error ? error.message : typeof error === "string" ? error : "The list could not be read.";
  return (
    <div className="lk-error" role="alert">
      <Icon name="alert" /><span>{text}</span>
      <button type="button" className="btn btn-sm" onClick={onRetry}>Try again</button>
    </div>
  );
}

export interface EmptyCopy { title: string; body?: ReactNode; action?: ReactNode }

/** The one place a list decides what to show: rows, a skeleton, an error with retry, or an empty state.
 * Empty and narrowed ("nothing matches", with a way to clear) is told apart from empty and plain ("nothing here yet",
 * with the next step). `empty` may say something different for each tab. */
export function ListBody({ noun, loading, error, onRetry, count, narrowed, onClear, empty, children }: {
  noun: string; loading: boolean; error: unknown; onRetry: () => void;
  /** How many rows there are to show (before paging). */
  count: number; narrowed: boolean; onClear: () => void;
  empty: EmptyCopy; children: ReactNode;
}) {
  if (loading && count === 0 && !error) return <ListSkeleton noun={noun} />;
  if (error && count === 0) return <ListError error={error} onRetry={onRetry} />;
  if (count === 0) {
    return (
      <div className="lk-empty">
        {narrowed
          ? <EmptyState title={`No ${noun} match`} action={<button type="button" className="btn" onClick={onClear}>Clear the filters</button>}>Change or clear the tab, the search or the filters to see more.</EmptyState>
          : <EmptyState title={empty.title} action={empty.action}>{empty.body}</EmptyState>}
      </div>
    );
  }
  return <>{error ? <ListError error={error} onRetry={onRetry} /> : null}{children}</>;
}

// ---- pager ----

/** "Showing 1 to 25 of 46 repositories" and the page numbers (drawn only when there is more than one page). */
export function Pager({ noun, at, pages, from, to, total, onPage }: { noun: string; at: number; pages: number; from: number; to: number; total: number; onPage: (p: number) => void }) {
  return (
    <nav className="lk-pager" aria-label="Pages">
      <span className="lk-showing" role="status">{total === 0 ? `No ${noun}` : `Showing ${from} to ${to} of ${total} ${noun}`}</span>
      {pages > 1 && (
        <span className="lk-pages">
          <button type="button" className="btn btn-sm" disabled={at <= 1} onClick={() => onPage(at - 1)} aria-label="Previous page">‹</button>
          {pageNumbers(at, pages).map((n, i) => n === null
            ? <span key={`gap${i}`} className="lk-gap" aria-hidden="true">…</span>
            : <button key={n} type="button" className="btn btn-sm" aria-label={`Page ${n}`} aria-current={n === at ? "page" : undefined} onClick={() => onPage(n)}>{n}</button>)}
          <button type="button" className="btn btn-sm" disabled={at >= pages} onClick={() => onPage(at + 1)} aria-label="Next page">›</button>
        </span>
      )}
    </nav>
  );
}

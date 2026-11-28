import { useEffect, useRef, useState, type ReactNode } from "react";
import { PageHead, EmptyState } from "../layout";
import { ActionMenu, type MenuEntry } from "../ActionMenu";
import { pageNumbers } from "./view";
import "./list.css";

// The pieces every list page is made of, in the order a person reads them: a header with one primary action, a toolbar
// (the views as links, search, filters, sort), the rows or their stand-ins (loading, error, empty), and a pager. They share
// the list's noun ("repositories"), which names the controls and lets a page move focus to its list.

const slug = (noun: string) => noun.replace(/\s+/g, "-").toLowerCase();

/** Moves focus to the list (or to its search when there is no list) and scrolls it into view: after choosing a page, clearing
 * the filters, or removing the row that had focus. */
export function focusList(noun: string): void {
  const el = document.getElementById(`lk-rows-${slug(noun)}`) ?? document.getElementById(`lk-find-${slug(noun)}`);
  el?.focus();
  el?.scrollIntoView?.({ block: "nearest" });
}

/** A value that follows `value` after it has been still for `ms`. The first value is immediate. */
function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value);
  useEffect(() => { const t = setTimeout(() => setV(value), ms); return () => clearTimeout(t); }, [value, ms]);
  return v;
}

/** Names kept for what a list will grow into. Nothing reads them yet: they are types only, so a page that wants grouping or
 * selection finds the names taken. NOT IMPLEMENTED. */
export interface ListReserved<T> {
  /** Not yet implemented: rows grouped under headings. */
  groupBy?: (row: T) => string;
  /** Not yet implemented: rows chosen with checkboxes. */
  selection?: { selected: ReadonlySet<string>; onChange: (keys: ReadonlySet<string>) => void };
}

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

/** The search box: what is typed is held here and committed to the address after a pause (or on Enter), so a page that reads
 * from a server does not ask at every keystroke. A change from outside (Clear the filters) replaces the text. */
function Search({ noun, value, onCommit, delay }: { noun: string; value: string; onCommit: (text: string) => void; delay: number }) {
  const [text, setText] = useState(value);
  const committed = useRef(value);
  useEffect(() => { if (value !== committed.current) { committed.current = value; setText(value); } }, [value]);
  useEffect(() => {
    if (text === committed.current) return;
    const t = setTimeout(() => { committed.current = text; onCommit(text); }, delay);
    return () => clearTimeout(t);
  }, [text, delay, onCommit]);
  return (
    <input id={`lk-find-${slug(noun)}`} type="search" aria-label={`Filter ${noun}`} placeholder={`Filter ${noun}`} value={text} onChange={(e) => setText(e.target.value)}
      onKeyDown={(e) => { if (e.key === "Enter" && text !== committed.current) { committed.current = text; onCommit(text); } }} />
  );
}

/** The views as links (each is an address that can be sent), a count only when above zero; a search box; filter selects that
 * hide when there is nothing to choose between (unless one is set, so it can be taken off); a sort select; and room for
 * whatever else the page adds. The strip of views scrolls on a phone. */
export function ListToolbar({ noun, tabs, tab, tabHref, onTab, q, onQ, searchDelay = 250, filters, onFilter, sorts, sort, onSort, extra }: {
  noun: string;
  tabs: ListTab[]; tab: string; tabHref: (id: string) => string; onTab: (id: string) => void;
  q: string; onQ: (text: string) => void; searchDelay?: number;
  filters?: ListFilter[]; onFilter?: (id: string, value: string) => void;
  sorts: { id: string; label: string }[]; sort: string; onSort: (id: string) => void;
  extra?: ReactNode;
}) {
  const shownFilters = (filters ?? []).filter((f) => f.options.length >= 2 || f.value !== "");
  return (
    <div className="lk-toolbar">
      {tabs.length > 1 && (
        <nav className="lk-tabs" aria-label={`Which ${noun}`}>
          {tabs.map((t) => (
            <a key={t.id} href={tabHref(t.id)} aria-current={t.id === tab ? "true" : undefined}
              onClick={(e) => { if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return; e.preventDefault(); onTab(t.id); }}>
              {t.label}{t.count && t.count > 0 ? <><span className="visually-hidden">, </span><span className="lk-count">{t.count}</span></> : null}
            </a>
          ))}
        </nav>
      )}
      <div className="lk-controls">
        <div className="lk-find"><Search noun={noun} value={q} onCommit={onQ} delay={searchDelay} /></div>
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
          {extra}
        </div>
      </div>
    </div>
  );
}

// ---- rows ----

export interface ListColumn<T> { id: string; header: string; /** a CSS track, such as "1.4fr" (default) */ width?: string; render: (row: T) => ReactNode }

/* A table with display: grid rows loses its native semantics in some browsers, so the roles are written out. The lint rules
 * that call them redundant do not know that. */
/* eslint-disable jsx-a11y/no-redundant-roles, jsx-a11y/no-interactive-element-to-noninteractive-role */
/** The rows as a table (native table elements with explicit roles, so the stacked phone layout keeps its semantics): the name
 * (with an optional tile as decoration and the lines under it), the columns, and an optional star and row menu. Nothing
 * is reserved for a part a page does not give. On a phone each cell is a line that names itself; the header row stays for
 * screen readers. */
export function ListRows<T>({ noun, label, nameHeader, columns, items, rowKey, name, lines, tile, star, menu }: {
  noun: string; label: string; nameHeader: string;
  columns: ListColumn<T>[]; items: readonly T[]; rowKey: (row: T) => string;
  /** The name, as the link that opens the thing. */
  name: (row: T) => ReactNode;
  /** The lines under the name (description, then facts); empty ones are left out. */
  lines?: (row: T) => ReactNode[];
  /** A decorative leading tile (an icon or a letter). */
  tile?: (row: T) => ReactNode;
  star?: (row: T) => ReactNode;
  menu?: (row: T) => ReactNode;
}) {
  const tracks = ["minmax(0, 2.4fr)", ...columns.map((c) => `minmax(0, ${c.width ?? "1.2fr"})`), ...(star ? ["36px"] : []), ...(menu ? ["36px"] : [])].join(" ");
  return (
    <table className="lk-rows" role="table" id={`lk-rows-${slug(noun)}`} tabIndex={-1} aria-label={label} style={{ "--lk-cols": tracks } as React.CSSProperties}>
      <thead role="rowgroup">
        <tr className="lk-head" role="row">
          <th role="columnheader" scope="col">{nameHeader}</th>
          {columns.map((c) => <th key={c.id} role="columnheader" scope="col">{c.header}</th>)}
          {star && <th role="columnheader" scope="col" className="lk-star"><span className="visually-hidden">Star</span></th>}
          {menu && <th role="columnheader" scope="col" className="lk-menu"><span className="visually-hidden">More</span></th>}
        </tr>
      </thead>
      <tbody role="rowgroup">
        {items.map((r) => (
          <tr key={rowKey(r)} className="lk-row" role="row">
            <td role="cell" className="lk-name">
              {tile && <span className="lk-tile" aria-hidden="true">{tile(r)}</span>}
              <span className="lk-text">
                {name(r)}
                {lines?.(r).map((l, i) => l ? <span key={i} className={i === 0 ? "lk-line" : "lk-line lk-faint"}>{l}</span> : null)}
              </span>
            </td>
            {columns.map((c) => <td key={c.id} role="cell" className="lk-cell" data-label={c.header}>{c.render(r)}</td>)}
            {star && <td role="cell" className="lk-end lk-star">{star(r)}</td>}
            {menu && <td role="cell" className="lk-end lk-menu">{menu(r)}</td>}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

/* eslint-enable jsx-a11y/no-redundant-roles, jsx-a11y/no-interactive-element-to-noninteractive-role */

// ---- loading, error, empty ----

export interface EmptyCopy { title: string; body?: ReactNode; action?: ReactNode }

/** The one place a list decides what to show: a loading line while the first read is out, an error with a way to try again,
 * an empty state, or the rows. Empty and narrowed by a search or a filter ("nothing matches", with a way to clear) is told apart
 * from empty and plain ("nothing here yet", with the next step); `empty` may say something different for each tab. A failed
 * later read keeps what is shown and adds the error above it, and with nothing to show but data once read, shows both.
 * `refreshing` marks the rows busy while a new page or search is read, and keeps them. */
export function ListBody({ noun, loading, loaded, refreshing, error, onRetry, count, narrowed, onClear, empty, children }: {
  noun: string; loading: boolean;
  /** Data has been read at least once (so "nothing here" is true, not just "nothing yet"). */
  loaded: boolean;
  refreshing?: boolean; error: unknown; onRetry: () => void;
  /** How many rows there are to show (before paging). */
  count: number; narrowed: boolean; onClear: () => void;
  empty: EmptyCopy; children: ReactNode;
}) {
  if (loading && !loaded && !error) return <div className="loading" role="status" aria-busy="true">Loading {noun}…</div>;
  const oops = error ? (
    <div className="lk-error" role="alert">
      <span>{error instanceof Error ? error.message : "The list could not be read."}</span>
      <button type="button" className="btn btn-sm" onClick={onRetry}>Try again</button>
    </div>
  ) : null;
  if (count > 0) return <>{oops}<div className="lk-body" aria-busy={refreshing || undefined}>{children}</div></>;
  if (oops && !loaded) return oops;
  return (
    <>
      {oops}
      <div className="lk-empty">
        {narrowed
          ? <EmptyState title={`No ${noun} match`} action={<button type="button" className="btn" onClick={() => { onClear(); setTimeout(() => focusList(noun), 0); }}>Clear the filters</button>}>Change or clear the search or the filters to see more.</EmptyState>
          : <EmptyState title={empty.title} action={empty.action}>{empty.body}</EmptyState>}
      </div>
    </>
  );
}

// ---- pager ----

export type PagerProps = { noun: string; from: number; to: number; total?: number } & (
  | { at: number; pages: number; onPage: (p: number) => void; cursor?: undefined }
  | { cursor: { hasPrev: boolean; hasNext: boolean; onPrev: () => void; onNext: () => void }; at?: undefined; pages?: undefined; onPage?: undefined }
);

/** "Showing 1 to 25 of 46 repositories" and the way to other pages: numbered (the page is cut here) or by cursor (a server
 * says whether there is a page before or after, and may not know the total). Choosing a page moves focus to the list. The
 * count is spoken after a pause, so paging quickly or typing a search is not a stream of announcements. */
export function Pager(p: PagerProps) {
  const { noun, from, to, total } = p;
  const text = total === 0 || (total === undefined && to === 0) ? `No ${noun}` : `Showing ${from} to ${to}${total !== undefined ? ` of ${total}` : ""} ${noun}`;
  const said = useDebounced(text, 600);
  const go = (fn: () => void) => { fn(); setTimeout(() => focusList(noun), 0); };
  return (
    <nav className="lk-pager" aria-label="Pages">
      <span className="lk-showing">{text}</span>
      <span className="visually-hidden" role="status">{said}</span>
      {p.cursor ? (
        <span className="lk-pages">
          <button type="button" className="btn btn-sm" disabled={!p.cursor.hasPrev} onClick={() => go(p.cursor.onPrev)}>Previous</button>
          <button type="button" className="btn btn-sm" disabled={!p.cursor.hasNext} onClick={() => go(p.cursor.onNext)}>Next</button>
        </span>
      ) : p.pages > 1 && (
        <span className="lk-pages">
          <button type="button" className="btn btn-sm" disabled={p.at <= 1} onClick={() => go(() => p.onPage(p.at - 1))} aria-label="Previous page">‹</button>
          {pageNumbers(p.at, p.pages).map((n, i) => n === null
            ? <span key={`gap${i}`} className="lk-gap" aria-hidden="true">…</span>
            : <button key={n} type="button" className="btn btn-sm" aria-label={`Page ${n}`} aria-current={n === p.at ? "page" : undefined} onClick={() => go(() => p.onPage(n))}>{n}</button>)}
          <button type="button" className="btn btn-sm" disabled={p.at >= p.pages} onClick={() => go(() => p.onPage(p.at + 1))} aria-label="Next page">›</button>
        </span>
      )}
    </nav>
  );
}

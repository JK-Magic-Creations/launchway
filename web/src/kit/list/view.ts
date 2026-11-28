// The state of a list page, kept in the address: the tab, the search text, the filters, the sort and the page.
// A view is a link: it survives a reload and can be sent to someone. A value equal to its default is left out.

import { useMemo } from "react";
import { setUrl, useSearch } from "../../urlState";

export interface ListViewConfig {
  /** The tab ids this page offers now; the first is the default and an unknown one in the address falls back to it. */
  tabs: readonly string[];
  /** The sort ids; the first is the default. */
  sorts: readonly string[];
  /** The names of the filters, each a plain query parameter ("" means "all"). */
  filters?: readonly string[];
  pageSize: number;
}

export interface ListView {
  tab: string; q: string; sort: string; page: number;
  filters: Record<string, string>;
  setTab: (id: string) => void;
  setQ: (text: string) => void;
  setSort: (id: string) => void;
  setFilter: (name: string, value: string) => void;
  setPage: (page: number) => void;
  /** Back to the plain view: first tab, no search, no filter. The sort stays. */
  clear: () => void;
  /** Anything narrows what is shown: a tab other than the first, a search or a filter. */
  narrowed: boolean;
}

/** The list's view in the address. Choosing a tab pushes a history entry; typing and filtering replace it; any change of
 * what is shown goes back to page 1. */
export function useListView(cfg: ListViewConfig): ListView {
  const search = useSearch();
  const names = cfg.filters ?? [];
  const { tabs, sorts } = cfg;
  const namesKey = names.join(",");
  return useMemo(() => {
    const p = new URLSearchParams(search);
    const tab = tabs.includes(p.get("tab") ?? "") ? (p.get("tab") as string) : tabs[0];
    const sort = sorts.includes(p.get("sort") ?? "") ? (p.get("sort") as string) : sorts[0];
    const n = Number(p.get("page"));
    const page = Number.isInteger(n) && n >= 1 ? n : 1;
    const filters: Record<string, string> = {};
    for (const f of namesKey ? namesKey.split(",") : []) filters[f] = p.get(f) ?? "";
    const q = p.get("q") ?? "";
    const first = tabs[0];
    const change = (c: Record<string, string | null>, mode: "push" | "replace" = "replace") => setUrl({ page: null, ...c }, mode);
    return {
      tab, q, sort, page, filters,
      setTab: (id) => change({ tab: id === first ? null : id }, "push"),
      setQ: (text) => change({ q: text }),
      setSort: (id) => change({ sort: id === sorts[0] ? null : id }),
      setFilter: (name, value) => change({ [name]: value }),
      setPage: (to) => setUrl({ page: to <= 1 ? null : String(to) }, "push"),
      clear: () => change({ tab: null, q: null, ...Object.fromEntries((namesKey ? namesKey.split(",") : []).map((f) => [f, null])) }),
      narrowed: tab !== first || q !== "" || Object.values(filters).some((v) => v !== ""),
    };
  }, [search, tabs, sorts, namesKey]);
}

/** Cuts one page out of the list. A page past the end shows the last one, so a stale link never opens an empty page. */
export function paginate<T>(items: readonly T[], page: number, size: number) {
  const pages = Math.max(1, Math.ceil(items.length / size));
  const at = Math.min(Math.max(1, page), pages);
  const from = items.length === 0 ? 0 : (at - 1) * size + 1;
  const to = Math.min(at * size, items.length);
  return { slice: items.slice(from === 0 ? 0 : from - 1, to), at, pages, from, to, total: items.length };
}

/** The page numbers to draw: the first, the last and a window around the current one, with null where numbers are left out. */
export function pageNumbers(at: number, pages: number): (number | null)[] {
  if (pages <= 7) return Array.from({ length: pages }, (_, i) => i + 1);
  const keep = new Set([1, pages, at - 1, at, at + 1].filter((n) => n >= 1 && n <= pages));
  const out: (number | null)[] = [];
  let last = 0;
  for (const n of [...keep].sort((a, b) => a - b)) {
    if (n - last === 2) out.push(last + 1);
    else if (n - last > 2) out.push(null);
    out.push(n); last = n;
  }
  return out;
}


// The state of a list page, kept in the address: the tab, the search text, the filters, the sort and the page.
// A view is a link: it survives a reload and can be sent to someone. A value equal to its default is left out.
// A value in the address that does not belong (?language=Klingon) counts as "all", is listed in `rejected` so the page can
// say so, and is never silently applied.

import { useMemo } from "react";
import { setUrl, str, useSearch, type Codec } from "../../urlState";

export interface ListViewConfig {
  /** The tab ids this page offers now; the first is the default and an unknown one in the address falls back to it. */
  tabs: readonly string[];
  /** The sort ids; the first is the default. */
  sorts: readonly string[];
  /** The filters by parameter name. The codec says which values are valid (`str` takes any); an invalid one reads as "". */
  filters?: Readonly<Record<string, Codec<string>>>;
  pageSize: number;
  /** Put before every parameter name, so two lists on one page keep separate views ("a_tab", "a_q"). */
  prefix?: string;
}

export interface ListView {
  tab: string; q: string; sort: string; page: number;
  filters: Record<string, string>;
  /** Filters whose value in the address was not valid and was read as "all", with the value that was refused. */
  rejected: Record<string, string>;
  setTab: (id: string) => void;
  setQ: (text: string) => void;
  setSort: (id: string) => void;
  setFilter: (name: string, value: string) => void;
  setPage: (page: number) => void;
  /** The address of the same view on another tab: a real link for the tab strip. */
  tabHref: (id: string) => string;
  /** Back to the plain view: first tab, no search, no filter. The sort stays. */
  clear: () => void;
  /** Anything narrows what is shown: a tab other than the first, a search or a filter. */
  narrowed: boolean;
}

/** The list's view in the address. Choosing a tab pushes a history entry; typing and filtering replace it; any change of
 * what is shown goes back to page 1. */
export function useListView(cfg: ListViewConfig): ListView {
  const search = useSearch();
  const { tabs, sorts, filters: codecs, prefix = "" } = cfg;
  return useMemo(() => {
    const k = (n: string) => prefix + n;
    const p = new URLSearchParams(search);
    const tab = tabs.includes(p.get(k("tab")) ?? "") ? (p.get(k("tab")) as string) : tabs[0];
    const sort = sorts.includes(p.get(k("sort")) ?? "") ? (p.get(k("sort")) as string) : sorts[0];
    const n = Number(p.get(k("page")));
    const page = Number.isInteger(n) && n >= 1 ? n : 1;
    const filters: Record<string, string> = {};
    const rejected: Record<string, string> = {};
    for (const [name, codec] of Object.entries(codecs ?? {})) {
      const raw = p.get(k(name)) ?? "";
      const ok = raw === "" ? "" : codec.parse(raw);
      if (ok === undefined) rejected[name] = raw;
      filters[name] = ok ?? "";
    }
    const q = p.get(k("q")) ?? "";
    const first = tabs[0];
    const names = Object.keys(codecs ?? {});
    const change = (c: Record<string, string | null>, mode: "push" | "replace" = "replace") =>
      setUrl(Object.fromEntries(Object.entries({ page: null, ...c }).map(([key, v]) => [k(key), v])), mode);
    return {
      tab, q, sort, page, filters, rejected,
      setTab: (id) => change({ tab: id === first ? null : id }, "push"),
      setQ: (text) => change({ q: text }),
      setSort: (id) => change({ sort: id === sorts[0] ? null : id }),
      setFilter: (name, value) => change({ [name]: value }),
      setPage: (to) => setUrl({ [k("page")]: to <= 1 ? null : String(to) }, "push"),
      tabHref: (id) => {
        const next = new URLSearchParams(search);
        next.delete(k("page"));
        if (id === first) next.delete(k("tab")); else next.set(k("tab"), id);
        const qs = next.toString().replace(/%2F/gi, "/").replace(/%3A/gi, ":");
        return location.pathname + (qs ? "?" + qs : "");
      },
      clear: () => change({ tab: null, q: null, ...Object.fromEntries(names.map((f) => [f, null])) }),
      narrowed: tab !== first || q !== "" || Object.values(filters).some((v) => v !== ""),
    };
  }, [search, tabs, sorts, codecs, prefix]);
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

export { str };

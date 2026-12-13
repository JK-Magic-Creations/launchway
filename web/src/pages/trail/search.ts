// The search of a trail as the address keeps it: at most one filter, and a window of time. Kept in the address, a search comes
// back with Back and travels with a shared link; nothing of it is kept anywhere else.

/** A filter of a trail: the name of its query parameter, its words, and what it takes. */
export type FilterSpec<N extends string> = {
  readonly name: N;
  readonly label: string;
  readonly hint: string;
  /** A kind of entry from the catalog, or the id of something (a UUID, sent in lower case as the server writes it). */
  readonly takes: "kind" | "id";
};

/** The windows of time a search offers: a span back from now, the whole of what can be searched, or two moments. */
export type WindowName = "all" | "1h" | "24h" | "7d" | "30d" | "between";

const hour = 3_600_000;

/** How far back each span reaches. */
const spans: Readonly<Record<Exclude<WindowName, "all" | "between">, number>> = {
  "1h": hour,
  "24h": 24 * hour,
  "7d": 7 * 24 * hour,
  "30d": 30 * 24 * hour,
};

/** The words of each window. */
export const windowWords: Readonly<Record<WindowName, string>> = {
  all: "Everything that can be searched (13 months)",
  "1h": "The last hour",
  "24h": "The last day",
  "7d": "The last 7 days",
  "30d": "The last 30 days",
  between: "Between two moments",
};

/** A search: the one filter and its value, or none, and the window. from and until are moments (RFC 3339) of a window between
 * two moments; either may be left out. */
export type Search<N extends string> = {
  readonly filter: { readonly name: N; readonly value: string } | null;
  readonly window: WindowName;
  readonly from: string | null;
  readonly until: string | null;
};

const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const kindName = /^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*){1,4}$/;

/** isId says whether a value is an id as the server writes one: a UUID in lower case. */
function isId(value: string): boolean {
  return uuid.test(value);
}

/** valueError says why a filter's value cannot be searched, or null when it can. An id is read in any case and sent in lower
 * case, as the server writes it. */
export function valueError(takes: "kind" | "id", value: string): string | null {
  if (takes === "id") {
    return isId(value.toLowerCase()) ? null : "An id is 36 characters: 8-4-4-4-12 hexadecimal digits with dashes.";
  }
  return kindName.test(value) ? null : "Choose a kind from the list.";
}

function moment(value: string | null): string | null {
  if (value === null || value === "") {
    return null;
  }
  const t = new Date(value);
  return Number.isNaN(t.getTime()) ? null : t.toISOString();
}

/** parseSearch reads a search from the address. The first filter the address names, in the order of the filters, is the one;
 * the others are dropped, as a search takes one. A value that cannot be searched, a window that is not one of the windows and a
 * moment that is not a time are dropped too, so a link that was changed by hand still opens a search the server takes. */
export function parseSearch<N extends string>(query: URLSearchParams, filters: readonly FilterSpec<N>[]): Search<N> {
  let filter: Search<N>["filter"] = null;
  for (const f of filters) {
    const raw = query.get(f.name);
    if (raw !== null && raw !== "" && valueError(f.takes, raw) === null) {
      filter = { name: f.name, value: f.takes === "id" ? raw.toLowerCase() : raw };
      break;
    }
  }
  const asked = query.get("window");
  const window: WindowName =
    asked !== null && Object.hasOwn(windowWords, asked)
      ? (asked as WindowName)
      : query.has("from") || query.has("until")
        ? "between"
        : "all";
  return {
    filter,
    window,
    from: window === "between" ? moment(query.get("from")) : null,
    until: window === "between" ? moment(query.get("until")) : null,
  };
}

/** searchAddress is the address of a search on the page at base: the filter, then the window, so the same search is always the
 * same address. */
export function searchAddress<N extends string>(base: string, search: Search<N>): string {
  const query = new URLSearchParams();
  if (search.filter !== null) {
    query.set(search.filter.name, search.filter.value);
  }
  if (search.window === "between") {
    if (search.from !== null) {
      query.set("from", search.from);
    }
    if (search.until !== null) {
      query.set("until", search.until);
    }
    if (search.from === null && search.until === null) {
      query.set("window", "between");
    }
  } else if (search.window !== "all") {
    query.set("window", search.window);
  }
  const q = query.toString();
  return q === "" ? base : `${base}?${q}`;
}

/** windowError says why the moments of a window between two cannot be searched, or null when they can: an end that is not
 * after its start. */
export function windowError(from: string | null, until: string | null): string | null {
  return from !== null && until !== null && Date.parse(until) <= Date.parse(from)
    ? "The end must be after the start."
    : null;
}

/** bounds are the from and until a search sends, at the moment now (milliseconds since the epoch): a span reaches back from now
 * and has no end, so it takes what is recorded while it is read; the whole window sends neither. */
export function bounds<N extends string>(
  search: Search<N>,
  now: number,
): { readonly from?: string; readonly until?: string } {
  if (search.window === "all") {
    return {};
  }
  if (search.window === "between") {
    return {
      ...(search.from === null ? {} : { from: search.from }),
      ...(search.until === null ? {} : { until: search.until }),
    };
  }
  return { from: new Date(now - spans[search.window]).toISOString() };
}

/** localMoment writes a moment for a box of type datetime-local, in the reader's own time zone, to the second; empty for none. */
export function localMoment(at: string | null): string {
  if (at === null) {
    return "";
  }
  const t = new Date(at);
  if (Number.isNaN(t.getTime())) {
    return "";
  }
  const p = (n: number) => String(n).padStart(2, "0");
  return `${t.getFullYear()}-${p(t.getMonth() + 1)}-${p(t.getDate())}T${p(t.getHours())}:${p(t.getMinutes())}:${p(t.getSeconds())}`;
}

/** fromLocal reads what a box of type datetime-local holds as a moment (RFC 3339), or null when it holds none. */
export function fromLocal(value: string): string | null {
  return moment(value);
}

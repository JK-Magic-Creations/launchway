import { returnPath } from "../access/returnPath.ts";
import { pageAt } from "../app/registry.ts";

/** slugOfPath is the slug an address inside an Organization names, or an empty text. */
export function slugOfPath(path: string | null): string {
  const m = path === null ? null : /^\/o\/([^/?#]+)\//.exec(path);
  return m?.[1] ?? "";
}

/** nextFor is where the browser goes after signing in to the Organization of the slug: back to the page that sent it here when it
 * is a page a person may open and, if it names an Organization, names this one; otherwise Home. A path back to another
 * Organization, or to an operator's page, would only meet a refusal. */
export function nextFor(next: string | null, slug: string): string {
  // A slash after an address names the same page, and no page is defined with one.
  const back = returnPath(next)?.replace(/(?<=[^/])\/+(?=$|[?#])/, "") ?? null;
  const page = pageAt(back?.split(/[?#]/)[0] ?? "")?.page;
  const named = slugOfPath(back);
  return back !== null && page !== undefined && page.access !== "operator" && (named === "" || named === slug)
    ? back
    : "/";
}

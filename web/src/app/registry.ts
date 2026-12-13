import { pages } from "../pages/core.ts";
import { match, type Page } from "./define.ts";

type NavPage = Page & { readonly nav: NonNullable<Page["nav"]> };

/** The pages of the navigation, in their order. */
export const navigation: readonly NavPage[] = pages
  .filter((p): p is NavPage => p.nav !== undefined)
  .sort((a, b) => a.nav.order - b.nav.order);

/** A page found at an address, with the parts of the address its pattern names. */
type Found = { readonly page: Page; readonly params: Readonly<Record<string, string>> };

/** pageAt returns the page at the address, or undefined when there is none. An address written out in full wins over a
 * pattern that also matches it. */
export function pageAt(path: string): Found | undefined {
  const exact = pages.find((p) => p.path === path);
  if (exact !== undefined) {
    return { page: exact, params: {} };
  }
  for (const page of pages) {
    const params = match(page.path, path);
    if (params !== null) {
      return { page, params };
    }
  }
  return undefined;
}

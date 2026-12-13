import { pages } from "../pages/core.ts";
import type { Page } from "./define.ts";

type NavPage = Page & { readonly nav: NonNullable<Page["nav"]> };

/** The pages of the navigation, in their order. */
export const navigation: readonly NavPage[] = pages
  .filter((p): p is NavPage => p.nav !== undefined)
  .sort((a, b) => a.nav.order - b.nav.order);

/** pageAt returns the page at the address, or undefined when there is none. */
export function pageAt(path: string): Page | undefined {
  return pages.find((p) => p.path === path);
}

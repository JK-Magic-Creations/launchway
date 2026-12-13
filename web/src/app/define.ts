import type { ComponentType } from "react";
import type { IconName } from "../kit/Icon.tsx";

/** A page of the application. Every page is public: the platform has no sign-in yet. */
export type Page = {
  /** The address, beginning with a slash. */
  readonly path: string;
  /** The title, shown in the browser's tab. The page draws its own heading. */
  readonly title: string;
  readonly component: ComponentType;
  /** Where the page sits in the navigation, if it has a place there. */
  readonly nav?: { readonly label: string; readonly icon: IconName; readonly order: number };
};

/** definePages checks the pages when the application starts: each address begins with a slash and is used once. */
export function definePages(pages: readonly Page[]): readonly Page[] {
  const seen = new Set<string>();
  for (const page of pages) {
    if (!page.path.startsWith("/")) {
      throw new Error(`the page ${page.title} has the address ${page.path}, which does not begin with a slash`);
    }
    if (seen.has(page.path)) {
      throw new Error(`two pages have the address ${page.path}`);
    }
    seen.add(page.path);
  }
  return pages;
}

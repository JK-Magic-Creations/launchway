import type { ComponentType } from "react";
import type { IconName } from "../kit/Icon.tsx";

/** A page of the application. A page is public unless it names who may open it. */
export type Page = {
  /** The address, beginning with a slash. */
  readonly path: string;
  /** The title, shown in the browser's tab. The page draws its own heading. */
  readonly title: string;
  readonly component: ComponentType;
  /** Who may open the page: "operator", a signed-in operator of the installation. A browser that is not signed in is sent to
   * sign in, and comes back afterwards. */
  readonly access?: "operator";
  /** Where the page sits in the navigation, if it has a place there: the main list, or the operator's own part, which is
   * shown only to a signed-in operator. */
  readonly nav?: {
    readonly label: string;
    readonly icon: IconName;
    readonly order: number;
    readonly section?: "operator";
  };
};

/** definePages checks the pages when the application starts: each address begins with a slash and is used once, and a page
 * in the operator's navigation is open to operators only. */
export function definePages(pages: readonly Page[]): readonly Page[] {
  const seen = new Set<string>();
  for (const page of pages) {
    if (!page.path.startsWith("/")) {
      throw new Error(`the page ${page.title} has the address ${page.path}, which does not begin with a slash`);
    }
    if (page.nav?.section === "operator" && page.access !== "operator") {
      throw new Error(`the page ${page.title} is in the operator's navigation and open to anyone`);
    }
    if (seen.has(page.path)) {
      throw new Error(`two pages have the address ${page.path}`);
    }
    seen.add(page.path);
  }
  return pages;
}

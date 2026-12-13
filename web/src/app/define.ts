import type { ComponentType } from "react";
import type { IconName } from "../kit/Icon.tsx";

/** Who may open a page: a signed-in operator of the installation, or a person signed in to an Organization as its member. */
export type Who = "operator" | "member";

/** A page of the application. A page is public unless it names who may open it. */
export type Page = {
  /** The address, beginning with a slash. A part written :name, such as /operator/organizations/:id, stands for any one part
   * of an address; the page reads it with useParam. */
  readonly path: string;
  /** The title, shown in the browser's tab. The page draws its own heading. */
  readonly title: string;
  readonly component: ComponentType;
  /** Who may open the page. A browser that is not signed in that way is sent to the matching sign-in page, and comes back
   * afterwards. */
  readonly access?: Who;
  /** Where the page sits in the navigation, if it has a place there: the main list, the operator's own part, or the part of the
   * Organization the person is signed in to. Those two parts are shown only to who may open their pages. A page whose address
   * has a part :name is reached through another page, never from the navigation. */
  readonly nav?: {
    readonly label: string;
    readonly icon: IconName;
    readonly order: number;
    readonly section?: "operator" | "organization";
  };
};

const sectionOf: Readonly<Record<Who, "operator" | "organization">> = { operator: "operator", member: "organization" };

/** shape is an address with every :name part made the same, so two addresses that match the same paths are found equal. */
function shape(path: string): string {
  return path.replace(/\/:[a-z][a-zA-Z]*/g, "/:");
}

/** definePages checks the pages when the application starts: each address begins with a slash and is used once, each part :name
 * is a name, a page in the navigation has an address with no such part, and a page in a signed-in part of the navigation is
 * open only to who that part is for. */
export function definePages(pages: readonly Page[]): readonly Page[] {
  const seen = new Set<string>();
  for (const page of pages) {
    if (!page.path.startsWith("/")) {
      throw new Error(`the page ${page.title} has the address ${page.path}, which does not begin with a slash`);
    }
    if (/\/:(?![a-z][a-zA-Z]*(\/|$))/.test(page.path)) {
      throw new Error(`the page ${page.title} has the address ${page.path}, whose part after a colon is not a name`);
    }
    const section = page.nav?.section;
    if (section !== undefined && (page.access === undefined || sectionOf[page.access] !== section)) {
      throw new Error(`the page ${page.title} is in the ${section} part of the navigation and open to others`);
    }
    if (page.nav !== undefined && page.path.includes("/:")) {
      throw new Error(`the page ${page.title} is in the navigation and its address has a part that changes`);
    }
    const key = shape(page.path);
    if (seen.has(key)) {
      throw new Error(`two pages have the address ${page.path}`);
    }
    seen.add(key);
  }
  return pages;
}

/** match returns the parts :name of the pattern that the path fills, or null when the path is not one of the pattern's. */
export function match(pattern: string, path: string): Readonly<Record<string, string>> | null {
  const want = pattern.split("/");
  const got = path.split("/");
  if (want.length !== got.length) {
    return null;
  }
  const params: Record<string, string> = {};
  for (const [i, part] of want.entries()) {
    const value = got[i] ?? "";
    if (part.startsWith(":")) {
      if (value === "") {
        return null;
      }
      try {
        params[part.slice(1)] = decodeURIComponent(value);
      } catch {
        return null;
      }
    } else if (part !== value) {
      return null;
    }
  }
  return params;
}

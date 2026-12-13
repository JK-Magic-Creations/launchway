import type { ComponentType } from "react";
import type { IconName } from "../kit/Icon.tsx";

/** Who may open a page: anyone, or a caller who holds the permission (as the server reports it). */
export type Access = "public" | { readonly permission: string };

/** A page of the application. */
export type Page = {
  /** The address, beginning with a slash. */
  readonly path: string;
  /** The title, shown in the browser's tab. The page draws its own heading. */
  readonly title: string;
  readonly access: Access;
  readonly component: ComponentType;
  /** Where the page sits in the navigation, if it has a place there. */
  readonly nav?: { readonly label: string; readonly icon: IconName; readonly order: number };
};

/** A part of the application: the core, or a module's web package (modules/NAME/web/index.ts, whose default export this is). */
export type WebModule = { readonly name: string; readonly pages: readonly Page[] };

/** defineModule checks a part's pages when the application starts: each address begins with a slash and is used once. */
export function defineModule(module: WebModule): WebModule {
  const seen = new Set<string>();
  for (const page of module.pages) {
    if (!page.path.startsWith("/")) {
      throw new Error(
        `${module.name}: the page ${page.title} has the address ${page.path}, which does not begin with a slash`,
      );
    }
    if (seen.has(page.path)) {
      throw new Error(`${module.name}: two pages have the address ${page.path}`);
    }
    seen.add(page.path);
  }
  return module;
}

/** compose joins the parts in order; an address two parts both claim stops the application. */
export function compose(parts: readonly WebModule[]): readonly Page[] {
  const owner = new Map<string, string>();
  for (const part of parts) {
    for (const page of part.pages) {
      const first = owner.get(page.path);
      if (first !== undefined) {
        throw new Error(`the address ${page.path} is claimed by ${first} and by ${part.name}`);
      }
      owner.set(page.path, part.name);
    }
  }
  return parts.flatMap((p) => p.pages);
}

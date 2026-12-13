import type { Access, Page } from "./define.ts";
import { pages } from "./modules.ts";

/** visible says whether a page may be shown to a caller who holds these permissions. */
function visible(access: Access, held: ReadonlySet<string>): boolean {
  return access === "public" || held.has(access.permission);
}

// The permissions of the signed-in caller come from the server, and only from it. The contract has no operation that reports
// them yet (it arrives with sign-in), so the caller holds none, and only public pages are shown or opened. Nothing here guesses
// a permission or keeps one in the browser.
const held: ReadonlySet<string> = new Set();

/** usePermissions returns the permissions the server reports for the caller. */
function usePermissions(): ReadonlySet<string> {
  return held;
}

/** useNavigation returns the pages of the navigation that the caller may open, in their order. */
export function useNavigation(): readonly Page[] {
  const mine = usePermissions();
  return pages
    .filter((p) => p.nav !== undefined && visible(p.access, mine))
    .sort((a, b) => (a.nav?.order ?? 0) - (b.nav?.order ?? 0));
}

/** usePage returns the page at the address, or undefined when there is none or the caller may not open it: the two look the
 * same, as they do on the server. */
export function usePage(path: string): Page | undefined {
  const mine = usePermissions();
  return pages.find((p) => p.path === path && visible(p.access, mine));
}

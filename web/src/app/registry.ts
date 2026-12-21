import { pages } from "../pages/core.ts";
import { match, type Page } from "./define.ts";

type NavPage = Page & { readonly nav: NonNullable<Page["nav"]> };

type SettingsPage = Page & { readonly settings: NonNullable<Page["settings"]> };

// The lists are worked out when first asked for, not when this module loads: a page of the application may itself ask for them
// (Settings does), and the pages import that page.
let sidebar: readonly NavPage[] | undefined;
let settings: readonly SettingsPage[] | undefined;

/** navigation returns the pages of the sidebar, in their order. */
export function navigation(): readonly NavPage[] {
  sidebar ??= pages.filter((p): p is NavPage => p.nav !== undefined).sort((a, b) => a.nav.order - b.nav.order);
  return sidebar;
}

/** settingsPages returns the pages listed in Settings, in their order. */
export function settingsPages(): readonly SettingsPage[] {
  settings ??= pages
    .filter((p): p is SettingsPage => p.settings !== undefined)
    .sort((a, b) => a.settings.order - b.settings.order);
  return settings;
}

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

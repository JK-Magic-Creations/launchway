import { useCallback } from "react";
import { Palette, type PaletteItem } from "../kit/Palette.tsx";
import { productAddress, projectAddress } from "../projects/addresses.ts";
import type { Portfolio } from "../projects/model.ts";
import { usePortfolio } from "../projects/usePortfolio.ts";
import { repositoryAddress } from "../repositories/addresses.ts";
import type { Repository } from "../repositories/model.ts";
import { repositoriesSource } from "../repositories/source.ts";
import { navigation, settingsPages } from "./registry.ts";
import { useRead } from "./useRead.ts";
import { canOpen, type Viewer } from "./viewer.ts";

/** pageItems lists the pages of the sidebar, and the pages of Settings the viewer may open. */
function pageItems(viewer: Viewer): PaletteItem[] {
  const items: PaletteItem[] = navigation()
    .filter((p) => (p.path !== "/settings" || viewer.member || viewer.operator) && canOpen(p.access, viewer))
    .map((p) => ({ id: `page:${p.path}`, group: "Pages", label: p.nav.label, to: p.path }));
  for (const p of settingsPages()) {
    const shown = p.settings.section === "organization" ? viewer.member : viewer.operator;
    if (shown) {
      items.push({
        id: `page:${p.path}`,
        group: "Pages",
        label: p.settings.label,
        detail: "Settings",
        to: p.settings.address === undefined ? p.path : p.settings.address(viewer.slug),
      });
    }
  }
  return items;
}

/** portfolioItems lists the products and projects of the Projects pages, when this build has them. */
function portfolioItems(portfolio: Portfolio): PaletteItem[] {
  return [
    ...portfolio.products.map((p) => ({
      id: `product:${p.id}`,
      group: "Products",
      label: p.name,
      to: productAddress(p.id),
    })),
    ...portfolio.projects.map((p) => ({
      id: `project:${p.id}`,
      group: "Projects",
      label: p.name,
      detail: p.summary,
      to: projectAddress(p.id),
    })),
  ];
}

/** repositoryItems lists the repositories that have a page to go to. */
function repositoryItems(repositories: readonly Repository[]): PaletteItem[] {
  return repositories.map((r) => ({
    id: `repository:${r.name}`,
    group: "Repositories",
    label: r.name,
    ...(r.project === null ? {} : { detail: `in ${r.project.name}` }),
    to: repositoryAddress(r.name),
  }));
}

/** SearchPalette is the Ctrl K box over the pages the viewer may open and, where this build has them, the products, projects and
 * repositories. A repository is listed only with a page to go to. */
export function SearchPalette({ viewer, onClose }: { readonly viewer: Viewer; readonly onClose: () => void }) {
  const { read, hasSource } = usePortfolio();
  const source = repositoriesSource();
  const repos = useRead(
    useCallback(
      (signal: AbortSignal) => (source === null ? Promise.resolve([]) : source.repositories(signal)),
      [source],
    ),
  );
  const pages = pageItems(viewer);
  const more = read.state === "done" && read.value !== null ? portfolioItems(read.value) : [];
  return (
    <Palette
      items={[...pages, ...more, ...(repos.state === "done" ? repositoryItems(repos.value) : [])]}
      onClose={onClose}
      {...(read.state === "loading" && hasSource ? { note: "Reading the projects…" } : {})}
    />
  );
}

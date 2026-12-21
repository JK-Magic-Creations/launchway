import { type ReactNode, useEffect, useId, useState } from "react";
import { StepUpDialog } from "../access/StepUpDialog.tsx";
import { SearchPalette } from "./SearchPalette.tsx";
import { Sidebar } from "./Sidebar.tsx";
import { TopBar } from "./TopBar.tsx";
import { useViewer } from "./viewer.ts";

/** useSearchKey opens the search on Ctrl K (or Command K), from anywhere on the page. */
function useSearchKey(open: () => void): void {
  useEffect(() => {
    const press = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        open();
      }
    };
    document.addEventListener("keydown", press);
    return () => document.removeEventListener("keydown", press);
  }, [open]);
}

/** Layout is the frame of every page: the top bar, the sidebar and the content. On a narrow screen the sidebar is a drawer, opened
 * by the menu button on the page where it was pressed; moving to another page closes it. The step-up dialog is drawn here, over
 * whatever page asked. */
export function Layout({
  path,
  focal,
  children,
}: {
  readonly path: string;
  /** The selector of the page's focal point, from its brief: the browser gate measures where it sits. */
  readonly focal?: string | undefined;
  readonly children: ReactNode;
}) {
  const [openOn, setOpenOn] = useState<string | null>(null);
  const [searching, setSearching] = useState(false);
  const open = openOn === path;
  const navId = useId();
  const contentId = useId();
  const viewer = useViewer();
  useSearchKey(() => setSearching(true));
  // Closing the drawer with Escape or the scrim returns the focus to the button that opened it.
  const closeDrawer = () => {
    setOpenOn(null);
    document.querySelector<HTMLElement>(`[aria-controls="${navId}"]`)?.focus();
  };

  useEffect(() => {
    // Opening the drawer moves the focus into it.
    if (open) {
      document.getElementById(navId)?.querySelector<HTMLElement>("a, button")?.focus();
    }
  }, [open, navId]);

  useEffect(() => {
    // Escape closes the drawer, as it closes every other layer.
    if (!open) {
      return undefined;
    }
    const onEscape = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setOpenOn(null);
        document.querySelector<HTMLElement>(`[aria-controls="${navId}"]`)?.focus();
      }
    };
    document.addEventListener("keydown", onEscape);
    return () => document.removeEventListener("keydown", onEscape);
  }, [open, navId]);

  return (
    <div className="frame">
      <a className="skip" href={`#${contentId}`}>
        Skip to content
      </a>
      <TopBar
        viewer={viewer}
        menu={{ open, controls: navId, toggle: () => setOpenOn(open ? null : path) }}
        onSearch={() => setSearching(true)}
      />
      <Sidebar id={navId} open={open} path={path} viewer={viewer} />
      {open ? (
        <button type="button" className="scrim" aria-label="Close the menu" tabIndex={-1} onClick={closeDrawer} />
      ) : null}
      <main id={contentId} tabIndex={-1} {...(focal === undefined ? {} : { "data-focal-selector": focal })}>
        {children}
      </main>
      {searching ? <SearchPalette viewer={viewer} onClose={() => setSearching(false)} /> : null}
      <StepUpDialog />
    </div>
  );
}

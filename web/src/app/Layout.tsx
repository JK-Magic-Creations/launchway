import { type ReactNode, useEffect, useId, useState } from "react";
import { StepUpDialog } from "../access/StepUpDialog.tsx";
import { SearchPalette } from "./SearchPalette.tsx";
import { Sidebar } from "./Sidebar.tsx";
import { TopBar } from "./TopBar.tsx";
import { VisitorBar } from "./VisitorBar.tsx";
import { type Presence, useViewer } from "./viewer.ts";

/** useSearchKey opens the search on Ctrl K (or Command K), from anywhere on the page. */
function useSearchKey(open: () => void, off: boolean): void {
  useEffect(() => {
    if (off) {
      return undefined;
    }
    const press = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        open();
      }
    };
    document.addEventListener("keydown", press);
    return () => document.removeEventListener("keydown", press);
  }, [open, off]);
}

/** Layout is the frame of every page: the top bar, the sidebar and the content. A visitor who is not signed in gets the name and
 * the content only: no search, no sidebar. The content is the same element in both, so a page keeps what it holds when a sign-in
 * brings the frame. On a narrow screen the sidebar is a drawer, opened
 * by the menu button on the page where it was pressed; moving to another page closes it. The step-up dialog is drawn here, over
 * whatever page asked. */
export function Layout({
  path,
  presence,
  focal,
  children,
}: {
  readonly path: string;
  readonly presence: Presence;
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
  const bare = presence !== "signed-in";
  useSearchKey(() => setSearching(true), bare);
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
    <div className={bare ? "frame bare" : "frame"}>
      <a className="skip" href={`#${contentId}`}>
        Skip to content
      </a>
      {bare ? (
        <VisitorBar ways={presence === "visitor" && path === "/"} />
      ) : (
        <TopBar
          menu={{ open, controls: navId, toggle: () => setOpenOn(open ? null : path) }}
          onSearch={() => setSearching(true)}
        />
      )}
      {bare ? null : <Sidebar id={navId} open={open} path={path} viewer={viewer} />}
      {open && !bare ? (
        <button type="button" className="scrim" aria-label="Close the menu" tabIndex={-1} onClick={closeDrawer} />
      ) : null}
      <main id={contentId} tabIndex={-1} {...(focal === undefined ? {} : { "data-focal-selector": focal })}>
        {children}
      </main>
      {searching && !bare ? <SearchPalette viewer={viewer} onClose={() => setSearching(false)} /> : null}
      <StepUpDialog />
    </div>
  );
}

import type { MouseEvent, ReactNode } from "react";
import { newBuildWaits } from "../api/newBuild.ts";

/** The event the shell's router listens for when a link moves to another page of the application. */
export const navigationEvent = "launchway:navigate";

let leaveWarning: string | null = null;
/** The address of the page the warning is for. */
let warnedAt = "";

// What a person typed on the page shown, whether or not the page says it is unsaved.
let typed = false;
document.addEventListener(
  "input",
  (e) => {
    const t = e.target;
    typed ||= t instanceof HTMLTextAreaElement || (t instanceof HTMLInputElement && t.type === "text");
  },
  true,
);
window.addEventListener("popstate", () => {
  typed = false;
});

/** unsaved says whether loading the document again could lose something the person wrote. */
export const unsaved = (): boolean => typed || leaveWarning !== null;

// The browser's back and forward ask too. This listener is added when the module loads, before the router's: a person who stays
// is put back at the page's address and the router is not told.
window.addEventListener("popstate", (e) => {
  const here = window.location.pathname + window.location.search;
  if (leaveWarning !== null && here !== warnedAt && !window.confirm(leaveWarning)) {
    e.stopImmediatePropagation();
    window.history.pushState(null, "", warnedAt);
  }
});

/** warnBeforeLeaving makes a move to another page of the application, and a closing of the tab, ask first while a page holds changes it
 * has not saved; with null it stops. It returns nothing: a page calls it again with null when its changes are saved or gone. */
export function warnBeforeLeaving(message: string | null): void {
  leaveWarning = message;
  warnedAt = window.location.pathname + window.location.search;
}

/** navigate moves to a page of the application without loading the document again. With replace, the page moved from is
 * not kept in the history, so going back does not return to it. */
export function navigate(to: string, replace = false): void {
  const held = leaveWarning !== null;
  if (leaveWarning !== null && !window.confirm(leaveWarning)) {
    return;
  }
  typed = false;
  // A newer build is taken by going there with the whole document. A page that holds changes is not asked twice: it is taken
  // at the move after.
  if (!held && newBuildWaits()) {
    window.location[replace ? "replace" : "assign"](to);
    return;
  }
  if (replace) {
    window.history.replaceState(null, "", to);
  } else {
    window.history.pushState(null, "", to);
  }
  window.dispatchEvent(new Event(navigationEvent));
}

function plainClick(e: MouseEvent<HTMLAnchorElement>): boolean {
  return e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey;
}

/** Link goes to a page of the application. It is a real link: it can be opened in a new tab, and a plain click moves without
 * a reload. current marks the link to the page shown now. */
export function Link({
  to,
  children,
  current = false,
  className,
  focal = false,
  data,
}: {
  readonly to: string;
  readonly children: ReactNode;
  readonly current?: boolean;
  readonly className?: string;
  /** This link is the page's focal point (WD-10). */
  readonly focal?: boolean;
  /** Marks the kit puts on the link when it is a block of a page: data-kit, data-weight and data-span. */
  readonly data?: Readonly<Record<`data-${string}`, string | number>>;
}) {
  return (
    <a
      href={to}
      className={className}
      aria-current={current ? "page" : undefined}
      {...(focal ? { "data-focal": "" } : {})}
      {...data}
      onClick={(e) => {
        if (plainClick(e)) {
          e.preventDefault();
          navigate(to);
        }
      }}
    >
      {children}
    </a>
  );
}

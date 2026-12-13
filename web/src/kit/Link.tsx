import type { MouseEvent, ReactNode } from "react";

/** The event the shell's router listens for when a link moves to another page of the application. */
export const navigationEvent = "launchway:navigate";

/** navigate moves to a page of the application without loading the document again. With replace, the page moved from is
 * not kept in the history, so going back does not return to it. */
export function navigate(to: string, replace = false): void {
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
}: {
  readonly to: string;
  readonly children: ReactNode;
  readonly current?: boolean;
  readonly className?: string;
}) {
  return (
    <a
      href={to}
      className={className}
      aria-current={current ? "page" : undefined}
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

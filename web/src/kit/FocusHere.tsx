import { type ReactNode, useEffect, useRef } from "react";

/** FocusHere takes the focus when it appears, so that after an action whose control went away the keyboard goes on from its
 * result, and a screen reader reads it. It is a region a person can be sent to, never a stop of the Tab order. */
export function FocusHere({ children, label }: { readonly children: ReactNode; readonly label?: string }) {
  const here = useRef<HTMLDivElement>(null);
  useEffect(() => {
    here.current?.focus();
  }, []);
  return (
    <div
      ref={here}
      tabIndex={-1}
      className="focus-here"
      {...(label === undefined ? {} : { "aria-label": label, role: "group" })}
    >
      {children}
    </div>
  );
}

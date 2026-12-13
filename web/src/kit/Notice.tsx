import { useEffect, useRef } from "react";
import { Button } from "./Button.tsx";

/** Notice tells the outcome of what the person just did. It stays until it is dismissed or replaced: it never disappears on a
 * timer, so it can be read at any pace. A screen reader announces it when it appears. Given focus, it takes the focus when it
 * appears, for an action whose control went away with it. */
export function Notice({
  children,
  tone,
  onDismiss,
  focus = false,
}: {
  readonly children: string;
  readonly tone: "ok" | "bad";
  readonly onDismiss: () => void;
  readonly focus?: boolean;
}) {
  const here = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (focus) {
      here.current?.focus();
    }
  }, [focus]);
  return (
    <div ref={here} className={`notice ${tone}`} role="status" aria-live="polite" tabIndex={-1}>
      <p>{children}</p>
      <Button kind="quiet" onClick={onDismiss} label="Dismiss this notice">
        Dismiss
      </Button>
    </div>
  );
}

import { Button } from "./Button.tsx";

/** Notice tells the outcome of what the person just did. It stays until it is dismissed or replaced: it never disappears on a
 * timer, so it can be read at any pace. A screen reader announces it when it appears. */
export function Notice({
  children,
  tone = "info",
  onDismiss,
}: {
  readonly children: string;
  readonly tone?: "info" | "ok" | "bad";
  readonly onDismiss: () => void;
}) {
  return (
    <div className={`notice ${tone}`} role="status" aria-live="polite">
      <p>{children}</p>
      <Button kind="quiet" onClick={onDismiss} label="Dismiss this notice">
        Dismiss
      </Button>
    </div>
  );
}

import type { ReactNode } from "react";

/** Button is an action on this page. The kind says how much weight it carries: one primary action a page at most. */
export function Button({
  children,
  onClick,
  kind = "secondary",
  busy = false,
  label,
  expanded,
  controls,
}: {
  readonly children: ReactNode;
  readonly onClick: () => void;
  readonly kind?: "primary" | "secondary" | "quiet";
  readonly busy?: boolean;
  /** A name for screen readers, when the visible text is an icon or does not say enough. */
  readonly label?: string;
  /** For a button that shows and hides a region: whether it is shown, and the region's id. */
  readonly expanded?: boolean;
  readonly controls?: string;
}) {
  return (
    <button
      type="button"
      className={`button ${kind}`}
      onClick={onClick}
      disabled={busy}
      aria-busy={busy}
      aria-label={label}
      aria-expanded={expanded}
      aria-controls={controls}
    >
      {children}
    </button>
  );
}

import type { ReactNode } from "react";

/** Button is an action on this page. The kind says how much weight it carries: one primary action a page at most. "remove" takes
 * something away quietly, in red words, and is for what can be taken back or is asked about next; "danger" is solid red, for the press
 * that cannot be undone. A submit
 * button sends its form, whose own handler acts. A busy button stays in the focus order and says it is busy, so a keyboard
 * user does not lose their place while the action runs. */
export function Button({
  children,
  onClick,
  kind = "secondary",
  label,
  expanded,
  controls,
  submit = false,
  busy = false,
  disabled = false,
}: {
  readonly children: ReactNode;
  readonly onClick?: () => void;
  readonly kind?: "primary" | "secondary" | "quiet" | "danger" | "remove";
  /** A name for screen readers, when the visible text is an icon or does not say enough. */
  readonly label?: string;
  /** For a button that shows and hides a region: whether it is shown, and the region's id. */
  readonly expanded?: boolean;
  readonly controls?: string;
  readonly submit?: boolean;
  /** The action is running: a press does nothing until it ends. */
  readonly busy?: boolean;
  /** The action is not available now; the page says why next to it. */
  readonly disabled?: boolean;
}) {
  return (
    <button
      type={submit ? "submit" : "button"}
      className={`button ${kind}`}
      onClick={(e) => {
        if (busy) {
          e.preventDefault();
          return;
        }
        onClick?.();
      }}
      aria-label={label}
      aria-expanded={expanded}
      aria-controls={controls}
      aria-busy={busy ? true : undefined}
      aria-disabled={busy ? true : undefined}
      disabled={disabled}
    >
      {children}
    </button>
  );
}

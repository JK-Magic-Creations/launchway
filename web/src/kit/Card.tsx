import { type ReactNode, useId } from "react";
import type { Weight } from "./layout.tsx";
import { Link } from "./Link.tsx";

/** How many of the twelve columns of a grid a block takes. */
export type Span = 3 | 4 | 6 | 8 | 9 | 12;

/** Card is one block of a page: a small heading, the link to where the whole thing is, and the content. The heading names the
 * block for screen readers. wide makes it as wide as its row. */
export function Card({
  title,
  go,
  span,
  focal = false,
  weight = "supporting",
  children,
}: {
  /** Text, or text with a name from a file or a branch in a Name, which the card draws as it is. */
  readonly title: ReactNode;
  /** The link to the full view of what the card sums up. */
  readonly go?: { readonly label: string; readonly to: string };
  /** How many of the twelve columns of a Grid it takes, when it stands in one. */
  readonly span?: Span;
  /** The one thing the eye should land on first on this page (WD-10): marked for the page brief and its test. */
  readonly focal?: boolean;
  /** How heavy the block is on its screen (WD-13). The focal block is the one marked `focal`; the others are supporting or quiet. */
  readonly weight?: Exclude<Weight, "focal">;
  readonly children: ReactNode;
}) {
  const id = useId();
  return (
    <section
      className={[span === undefined ? "card" : `card span-${span}`, focal ? "focal" : weight].join(" ")}
      aria-labelledby={id}
      data-kit="card"
      data-weight={focal ? "focal" : weight}
      {...(span === undefined ? {} : { "data-span": span })}
      {...(focal ? { "data-focal": "" } : {})}
    >
      <header className="card-head">
        <h2 id={id} className="card-title">
          {title}
        </h2>
        {go === undefined ? null : (
          <Link to={go.to} className="card-go">
            {go.label}
          </Link>
        )}
      </header>
      {children}
    </section>
  );
}

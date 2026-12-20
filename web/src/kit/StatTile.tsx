import type { ReactNode } from "react";
import type { Span } from "./Card.tsx";
import { Link } from "./Link.tsx";

/** StatTile is one number with its name and one line under it. With a link it is all one link, so the whole tile is the target. */
export function StatTile({
  label,
  value,
  unit,
  to,
  span,
  focal = false,
  weight = "supporting",
  children,
}: {
  readonly label: string;
  readonly value: string;
  /** What follows the number in a lighter weight: "/ 76 healthy". */
  readonly unit?: string;
  readonly to?: string;
  readonly span?: Span;
  /** The one thing the eye should land on first on this page (WD-10). */
  readonly focal?: boolean;
  readonly weight?: "supporting" | "quiet";
  /** The line under the number. */
  readonly children?: ReactNode;
}) {
  const body = (
    <>
      <span className="tile-label">{label}</span>
      <span className="tile-value">
        {value}
        {unit === undefined ? null : <span className="tile-unit"> {unit}</span>}
      </span>
      {children === undefined ? null : <span className="tile-sub">{children}</span>}
    </>
  );
  const kind = `${span === undefined ? "tile" : `tile span-${span}`} ${focal ? "focal" : weight}`;
  const marks = {
    "data-kit": "tile",
    "data-weight": focal ? "focal" : weight,
    ...(span === undefined ? {} : { "data-span": span }),
  };
  return to === undefined ? (
    <div className={kind} {...marks} {...(focal ? { "data-focal": "" } : {})}>
      {body}
    </div>
  ) : (
    <Link to={to} className={`${kind} link`} focal={focal} data={marks}>
      {body}
    </Link>
  );
}

import type { ReactNode } from "react";
import { Icon, type IconName } from "./Icon.tsx";
import { Link } from "./Link.tsx";
import { Light, type LightState } from "./Runway.tsx";

/** The weight of an icon or a mark: color never carries the meaning alone, the words beside it do. */
export type Tone = "neutral" | "info" | "ok" | "warn" | "bad";

/** One line of a RowList: what it is, one line about it, and what is at its end. With a link the whole line opens it. */
export type ListRow = {
  readonly id: string;
  readonly title: ReactNode;
  readonly detail?: ReactNode;
  /** The detail is a code: a branch, a commit, an address. */
  readonly code?: boolean;
  /** Before the text: a result pill or a small mark. */
  readonly lead?: ReactNode;
  readonly icon?: { readonly name: IconName; readonly tone: Tone };
  /** How it stands, as a light before the text; the words of the row say the same. */
  readonly light?: LightState;
  /** Between the text and the end: the last runs. */
  readonly aside?: ReactNode;
  readonly end?: ReactNode;
  readonly to?: string;
};

function Line({ row }: { readonly row: ListRow }) {
  return (
    <>
      {row.icon === undefined ? null : (
        <span className={`list-icon ${row.icon.tone}`}>
          <Icon name={row.icon.name} />
        </span>
      )}
      {row.light === undefined ? null : <Light state={row.light} />}
      {row.lead === undefined ? null : <span className="list-lead">{row.lead}</span>}
      <span className="list-main">
        <span className="list-title">{row.title}</span>
        {row.detail === undefined ? null : (
          <span className={row.code === true ? "list-detail code" : "list-detail"}>{row.detail}</span>
        )}
      </span>
      {row.aside}
      {row.end === undefined ? null : <span className="list-end">{row.end}</span>}
    </>
  );
}

/** RowList is a plain list of lines, one per thing, each with its result or kind at the front and its time at the end. */
export function RowList({ label, rows }: { readonly label: string; readonly rows: readonly ListRow[] }) {
  return (
    <ul className="list" aria-label={label}>
      {rows.map((row) => (
        <li key={row.id}>
          {row.to === undefined ? (
            <div className="list-row">
              <Line row={row} />
            </div>
          ) : (
            <Link to={row.to} className="list-row link">
              <Line row={row} />
            </Link>
          )}
        </li>
      ))}
    </ul>
  );
}

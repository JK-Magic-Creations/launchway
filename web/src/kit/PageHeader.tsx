import type { ReactNode } from "react";

/** PageHeader is the title of a page, one line that says what the page is for, the page's actions and its help. The title is
 * the page's one h1, and it takes the focus when the page is reached through a link, so a screen reader starts there. */
export function PageHeader({
  title,
  lead,
  actions,
  help,
  badge,
  mark,
}: {
  readonly title: string;
  readonly lead?: string;
  readonly actions?: ReactNode;
  readonly help?: string;
  /** A small mark beside the title, such as the one that says a page shows sample data. */
  readonly badge?: ReactNode;
  /** A mark before the title: the tile of a project or product. */
  readonly mark?: ReactNode;
}) {
  return (
    <header className="page-header">
      <div className="page-title">
        <div className="page-name">
          {mark}
          <h1 tabIndex={-1}>{title}</h1>
          {badge === undefined ? null : <span className="page-badge">{badge}</span>}
        </div>
        {actions === undefined ? null : <div className="page-actions">{actions}</div>}
      </div>
      {lead === undefined ? null : <p className="lead">{lead}</p>}
      {help === undefined ? null : (
        <details className="help">
          <summary>About this page</summary>
          <p>{help}</p>
        </details>
      )}
    </header>
  );
}

import type { ReactNode } from "react";

/** PageHeader is the title of a page, one line that says what the page is for, the page's actions and its help. The title is
 * the page's one h1, and it takes the focus when the page is reached through a link, so a screen reader starts there. */
export function PageHeader({
  title,
  lead,
  actions,
  help,
}: {
  readonly title: string;
  readonly lead?: string;
  readonly actions?: ReactNode;
  readonly help?: string;
}) {
  return (
    <header className="page-header">
      <div className="page-title">
        <h1 tabIndex={-1}>{title}</h1>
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

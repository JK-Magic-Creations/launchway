import { Link } from "./Link.tsx";

/** A tab: where it goes, and a count when the thing it opens has one. */
type TabItem = { readonly id: string; readonly label: string; readonly to: string; readonly count?: number };

/** Tabs are the parts of one page, each at its own address, so each can be linked to and the back button works. The current
 * one is marked for screen readers as the current page. */
export function Tabs({
  label,
  tabs,
  current,
}: {
  readonly label: string;
  readonly tabs: readonly TabItem[];
  readonly current: string;
}) {
  return (
    <nav className="tabs" aria-label={label}>
      <ul>
        {tabs.map((t) => (
          <li key={t.id}>
            <Link to={t.to} current={t.id === current}>
              {t.label}
              {t.count === undefined ? null : <span className="tab-count">{t.count}</span>}
            </Link>
          </li>
        ))}
      </ul>
    </nav>
  );
}

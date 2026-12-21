import { Link } from "./Link.tsx";

/** Breadcrumb shows where a page sits above: each place is a link, and the last, the page itself, is not. */
export function Breadcrumb({
  trail,
  here,
}: {
  readonly trail: readonly { readonly label: string; readonly to: string }[];
  readonly here: string;
}) {
  return (
    <nav className="crumbs" aria-label="Breadcrumb">
      <ol>
        {trail.map((t) => (
          <li key={t.to}>
            <Link to={t.to}>{t.label}</Link>
          </li>
        ))}
        <li aria-current="page">{here}</li>
      </ol>
    </nav>
  );
}

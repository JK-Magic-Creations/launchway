import { Link } from "../kit/Link.tsx";
import { Page } from "../kit/layout.tsx";

/** NotFound is the page for an address that names no page, or a page the caller may not open: the two look the same. */
export function NotFound() {
  return (
    <>
      <Page title="Page not found" lead="No page has this address, or you may not see it." />
      <section className="section">
        <p>
          Check the address, or <Link to="/">go to Home</Link>.
        </p>
      </section>
    </>
  );
}

import { Icon } from "../kit/Icon.tsx";
import { Link } from "../kit/Link.tsx";

/** The top of a page for who is not signed in: the mark and name, and on the front page the two ways on. */
export function VisitorBar({ ways }: { readonly ways: boolean }) {
  return (
    <header className="top">
      <Link to="/" className="brand">
        <Icon name="logo" large={true} />
        <span>Launchway</span>
      </Link>
      {ways ? (
        <div className="top-actions">
          <Link to="/organization/sign-in" className="button secondary">
            Sign in
          </Link>
          <Link to="/register" className="button primary">
            Register
          </Link>
        </div>
      ) : null}
    </header>
  );
}

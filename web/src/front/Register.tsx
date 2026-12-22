import { Icon } from "../kit/Icon.tsx";
import { Link } from "../kit/Link.tsx";
import { Page } from "../kit/layout.tsx";

/** Register says how a new Organization is opened. The server has no operation by which a visitor registers one, so this page asks
 * for nothing: it has no field and sends nothing. */
export function Register() {
  return (
    <div className="auth" data-kit="focal" data-focal="" data-weight="focal">
      <div className="auth-head">
        <Icon name="logo" large={true} />
        <Page title="Register" lead="New Organizations are opened by invitation for now." />
      </div>
      <h2>If you have an invitation</h2>
      <p>
        Open the link you were sent. It takes you to a page where you create a passkey, and you are in as the first
        Owner of your Organization. There is no password to choose. The link works once.
      </p>
      <h2>If you do not have one</h2>
      <p>You cannot register on your own yet. Whoever runs this installation opens new Organizations.</p>
      <p className="auth-foot">
        Already have a passkey? <Link to="/organization/sign-in">Sign in</Link>
      </p>
    </div>
  );
}

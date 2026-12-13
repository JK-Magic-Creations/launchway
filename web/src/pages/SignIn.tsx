import { Link } from "../kit/Link.tsx";
import { PageHeader } from "../kit/PageHeader.tsx";

/** SignIn is the signed-out state. The server offers no way to sign in yet: there is no form here until there is one. */
export function SignIn() {
  return (
    <>
      <PageHeader title="Sign in" lead="You are signed out." />
      <section className="section">
        <p>
          This server does not offer sign-in yet. Signing in, with a passkey, arrives with the identity part of the
          platform. Until then every page shown here is public, and nothing here acts in anyone's name.
        </p>
        <p>
          <Link to="/">Go to Home</Link>
        </p>
      </section>
    </>
  );
}

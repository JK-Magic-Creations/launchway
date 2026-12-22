import { memberSession } from "../access/memberSession.ts";

/** OrganizationLabel names the Organization the person is signed in to. A session is for one Organization, so this is a label,
 * not a menu that pretends to switch: to work in another, the person signs out and in to it. Nothing shows for the operator,
 * who is in no Organization. The Organization has no display name yet, so its slug is shown. */
export function OrganizationLabel() {
  const session = memberSession.useSession();
  if (session.state !== "signed-in") {
    return null;
  }
  const name = session.me.organization.slug;
  return (
    <div className="org">
      <span className="org-button">
        <span className="org-mark" aria-hidden="true">
          {name.slice(0, 2).toUpperCase()}
        </span>{" "}
        <span className="org-name">{name}</span>
      </span>
    </div>
  );
}

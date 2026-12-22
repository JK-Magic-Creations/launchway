import { useOrganizationSlug } from "../access/memberSession.ts";
import { settingsPages } from "../app/registry.ts";
import { useViewer } from "../app/viewer.ts";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Link } from "../kit/Link.tsx";
import { Page } from "../kit/layout.tsx";
import { RowList } from "../kit/RowList.tsx";

const groups = [
  {
    section: "organization",
    title: "Your Organization",
    lead: "What you and the other members use every day.",
  },
  {
    section: "installation",
    title: "This installation",
    lead: "For the operator of this server: Organizations, the installation's own record and the operator's account.",
  },
] as const;

/** Settings lists, in groups with a line about each, every page of settings the person may open: the Organization's to a person
 * signed in to one, and the installation's to its operator. */
export function Settings() {
  const viewer = useViewer();
  const slug = useOrganizationSlug();
  const shown = groups.filter((g) => (g.section === "organization" ? viewer.member : viewer.operator));
  return (
    <Page title="Settings" lead="Where things are set up, grouped by what they are for.">
      {shown.length === 0 ? (
        <EmptyState title="Nothing to set up while you are signed out">
          <Link to="/sign-in">Sign in as the operator</Link> or{" "}
          <Link to="/organization/sign-in">sign in to an Organization</Link> to see its settings.
        </EmptyState>
      ) : null}
      {shown.map((g, n) => (
        <Card key={g.section} title={g.title} focal={n === 0} weight={n === 0 ? "supporting" : "quiet"}>
          <p className="muted">{g.lead}</p>
          <div className="settings-group">
            <RowList
              label={g.title}
              rows={settingsPages()
                .filter((p) => p.settings.section === g.section)
                .map((p) => ({
                  id: p.path,
                  title: p.settings.label,
                  detail: p.settings.description,
                  icon: { name: p.settings.icon, tone: "info" as const },
                  to: p.settings.address === undefined ? p.path : p.settings.address(slug),
                }))}
            />
          </div>
        </Card>
      ))}
    </Page>
  );
}

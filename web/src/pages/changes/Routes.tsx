import { ChangePage } from "./ChangePage";
import { ChangesPage } from "./ChangesPage";
import { BusinessApplicationsPage } from "./BusinessApps";
import { IncidentPage, IncidentsPage } from "./IncidentsPage";

/** The pages of changes, incidents and business applications, loaded together the first time one is opened. */
export function ChangeRoute({ at, p }: { at: string; p: Record<string, string> }) {
  switch (at) {
    case "/changes": return <ChangesPage view="calendar" />;
    case "/changes/records": return <ChangesPage view="records" />;
    case "/changes/:page": return <ChangePage key={p.page} id={p.page} />;
    case "/incidents": return <IncidentsPage />;
    case "/incidents/:id": return <IncidentPage key={p.id} id={p.id} />;
    default: return <BusinessApplicationsPage />;
  }
}

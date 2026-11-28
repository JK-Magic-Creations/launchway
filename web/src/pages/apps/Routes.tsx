import { lazy } from "react";

// One entry for the Applications pages and the grants page, so the table of addresses holds one lazy import and each page is still a chunk of its own.
const List = lazy(() => import("./ProjectApplications").then((m) => ({ default: m.ProjectApplicationsPage })));
const One = lazy(() => import("./ApplicationPage").then((m) => ({ default: m.ApplicationPage })));
const Grants = lazy(() => import("./WorkloadAccess").then((m) => ({ default: m.WorkloadAccessPage })));

export function AppsRoute({ at, p }: { at: string; p: Record<string, string> }) {
  if (at.startsWith("/settings")) return <Grants />;
  return at.endsWith("applications") ? <List key={p.name} unit={p.name} /> : <One key={p.name + "/" + p.repo + "/" + p.service} unit={p.name} repo={p.repo} service={p.service} />;
}

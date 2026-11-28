// Calls for the inventory of Projects (stored as units): application-service facts, components, rules, the CMDB
// connection, changes, incidents. They mirror internal/api/inventory*.go; the address words are the permanent ones.

import { call } from "./api";
import type { AttentionItem } from "./organizeApi";
import type { FlightRow } from "./squadronsApi";

export interface ProjectRow {
  name: string; display_name: string; description?: string; owner?: string; support_group?: string; business_application?: string; cmdb_id?: string;
  pci_scope: boolean; organization?: string; source: string; flights: number; components: number; needs: number; running: number;
  health: "healthy" | "failing" | "running" | "none"; mine: boolean; last_at: number;
}
export interface BusinessApp { name: string; display_name?: string; business_owner?: string; cmdb_id?: string; source: string }
export interface Connection { provider: string; last_synced_at: number; last_status?: string; last_error?: string; has_secret: boolean; config?: unknown; kinds?: string[]; last_counts?: SyncResult }
export interface ProjectList {
  projects: ProjectRow[]; business_applications: BusinessApp[]; connection: Connection; unassigned: number; conflicts: number; may_manage: boolean; why?: string;
}
export interface Service {
  project: string; owner?: string; support_group?: string; business_application?: string; cmdb_id?: string; pci_scope: boolean; organization?: string; source: string; updated_at: number;
}
export interface Component {
  id: string; kind: "repository" | "pipeline" | "image"; name: string; ref: string; flight?: string; home_project?: string; cmdb_id?: string;
  source: string; projects: string[]; allowed_environments: string[];
}
export interface PendingLink { component: Component; project: string; why: "file" | "rule" }
export interface LaunchCell { version?: string; since?: number; run?: string; allowed: boolean }
export interface ChangeLink { id: string; external_id?: string; project: string; component_id?: string; summary?: string; state?: string; approval_note?: string; source: string; created_at: number; run_id?: string }
export interface Incident { id: string; external_id?: string; title: string; severity?: string; state: string; project: string; component_id?: string; caused_by?: string; opened_at: number; closed_at?: number; draft?: boolean }
export interface Delivery { launches: number; failures: number; frequency_per_week: number; lead_time_median_s: number; change_failure_rate: number; time_to_restore_median_s: number; unrestored: number }
export interface Restore { incidents: number; mean_minutes: number; median_minutes: number; available: boolean }
export interface ChangeFailure { changes: number; caused_incidents: number; rate: number; available: boolean }
export interface ProjectInventory {
  name: string; display_name: string; service: Service; components: Component[]; counts: Record<string, number>; environments: string[];
  launches: Record<string, Record<string, LaunchCell>>; flights: FlightRow[]; clearances: AttentionItem[]; changes: ChangeLink[]; incidents: Incident[]; restore?: Restore;
  change_failure: ChangeFailure; delivery: Delivery | null; metrics_days: number; connection: Connection; may_edit: boolean; may_manage: boolean; why?: string;
}
export interface Rule { id: string; kind: "cmdb" | "topic" | "name"; pattern: string; project: string; created_by?: string }
export interface Suggestion { project: string; score: number; why: string }
export interface CMDBService { id: string; name: string; owner?: string; support_group?: string; business_application?: string; pci_scope: boolean; project?: string }
export interface Difference { id: string; entity: string; key: string; field: string; ours: string; theirs: string; found_at: number; resolved_at?: number }
export interface SyncResult { provider: string; services: number; available: number; components: number; created: number; pushed: number; conflicts: number; notes?: string[] }
export interface FactsInput {
  owner?: string; support_group?: string; business_application?: string; cmdb_id?: string; pci_scope?: boolean; organization?: string;
}

const enc = encodeURIComponent;
export const projectsApi = {
  list: () => call<ProjectList>("GET", "/api/v1/inventory"),
  show: (name: string) => call<ProjectInventory>("GET", `/api/v1/units/${enc(name)}/inventory`),
  setFacts: (name: string, facts: FactsInput) => call<Service>("PUT", `/api/v1/units/${enc(name)}/service`, facts),
  components: (q: { project?: string; unassigned?: boolean } = {}) =>
    call<{ components: Component[] }>("GET", `/api/v1/inventory/components?${new URLSearchParams({ ...(q.project ? { project: q.project } : {}), ...(q.unassigned ? { unassigned: "1" } : {}) })}`),
  setComponent: (id: string, body: { cmdb_id?: string; allowed_environments?: string[] }) => call<Component>("PUT", `/api/v1/inventory/components/${enc(id)}`, body),
  pending: (project: string) => call<{ pending: PendingLink[] }>("GET", `/api/v1/inventory/components?${new URLSearchParams({ pending: "1", project })}`),
  confirm: (id: string, project: string) => call<Component>("POST", `/api/v1/inventory/components/${enc(id)}/confirm`, { project }),
  assign: (id: string, project: string, home = false) => call<Component>("POST", `/api/v1/inventory/components/${enc(id)}/assign`, { project, home }),
  unassign: (id: string, project: string) => call<Component>("POST", `/api/v1/inventory/components/${enc(id)}/unassign`, { project }),
  suggestions: (id: string) => call<{ suggestions: Suggestion[] }>("GET", `/api/v1/inventory/components/${enc(id)}/suggestions`),
  rules: () => call<{ rules: Rule[] }>("GET", "/api/v1/inventory/rules"),
  addRule: (r: { kind: string; pattern: string; project: string }) => call<{ rule: Rule }>("POST", "/api/v1/inventory/rules", r),
  deleteRule: (id: string) => call<void>("DELETE", `/api/v1/inventory/rules/${enc(id)}`),
  connection: () => call<Connection>("GET", "/api/v1/inventory/connection"),
  saveConnection: (body: { provider: string; config?: unknown; secret?: unknown }) => call<Connection>("PUT", "/api/v1/inventory/connection", body),
  sync: () => call<SyncResult>("POST", "/api/v1/inventory/sync"),
  services: () => call<{ services: CMDBService[]; provider: string }>("GET", "/api/v1/inventory/services"),
  importService: (cmdb_id: string, name?: string) => call<{ project: string }>("POST", "/api/v1/inventory/import", { cmdb_id, name }),
  differences: () => call<{ conflicts: Difference[] }>("GET", "/api/v1/inventory/conflicts"),
  resolveDifference: (id: string) => call<void>("POST", `/api/v1/inventory/conflicts/${enc(id)}/resolve`),
  addChange: (project: string, b: { external_id?: string; summary?: string; component_id?: string; file?: boolean }) => call<ChangeLink>("POST", `/api/v1/units/${enc(project)}/changes`, b),
  addIncident: (project: string, b: { title: string; external_id?: string; severity?: string; caused_by?: string; component_id?: string; file?: boolean }) =>
    call<Incident>("POST", `/api/v1/units/${enc(project)}/incidents`, b),
  closeIncident: (id: string) => call<void>("POST", `/api/v1/inventory/incidents/${enc(id)}/close`),
  evidenceHref: (project: string, from: string, to: string, format: "zip" | "ndjson" = "zip") =>
    `/api/v1/units/${enc(project)}/evidence?${new URLSearchParams({ from, to, format })}`,
};

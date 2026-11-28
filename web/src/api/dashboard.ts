import { call } from "../api";

// The Home dashboard: the widget catalog (data the server serves), a person's arrangement and each role's default.
// They mirror internal/api/dashboard.go.

export type WidgetSize = "s" | "m" | "l";
export type WidgetScope = "mine" | "team" | "all";
export type WidgetView = "list" | "number" | "chart" | "table" | "line-of-changes";

export interface WidgetDef {
  id: string; title: string; description: string; view: WidgetView; sizes: WidgetSize[]; scopes: WidgetScope[];
  source: string; settings: Record<string, unknown>; tall?: boolean;
}
export interface DashboardItem { id: string; size: WidgetSize; scope?: WidgetScope; settings?: Record<string, unknown> }
export interface DashboardLayout { widgets: DashboardItem[] }
export interface RoleInfo { id: string; title: string }
export interface Catalog { widgets: WidgetDef[]; roles: RoleInfo[]; max_widgets: number }
export interface MyDashboard { role: string; layout: DashboardLayout; default: DashboardLayout; customized: boolean }

export const dashboardApi = {
  catalog: () => call<Catalog>("GET", "/api/v1/dashboard/widgets"),
  mine: (role: string) => call<MyDashboard>("GET", `/api/v1/me/dashboard?role=${encodeURIComponent(role)}`),
  saveMine: (role: string, layout: DashboardLayout) => call<MyDashboard>("PUT", `/api/v1/me/dashboard?role=${encodeURIComponent(role)}`, layout),
  resetMine: (role: string) => call<MyDashboard>("DELETE", `/api/v1/me/dashboard?role=${encodeURIComponent(role)}`),
  role: (role: string) => call<{ role: string; layout: DashboardLayout; customized: boolean; built_in: DashboardLayout }>("GET", `/api/v1/dashboards/roles/${encodeURIComponent(role)}`),
  saveRole: (role: string, layout: DashboardLayout) => call<{ layout: DashboardLayout }>("PUT", `/api/v1/dashboards/roles/${encodeURIComponent(role)}`, layout),
  resetRole: (role: string) => call<{ layout: DashboardLayout }>("DELETE", `/api/v1/dashboards/roles/${encodeURIComponent(role)}`),
};

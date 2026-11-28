import { call } from "../api";

// The Home dashboard: the widget catalog (data the server serves), a person's arrangement and each role's default.
// They mirror internal/api/dashboard.go.

export type WidgetSize = "s" | "m" | "l";
export type WidgetScope = "mine" | "team" | "all";
export type WidgetView = "list" | "number" | "chart" | "table" | "line-of-changes" | "text" | "link";

export interface WidgetDef {
  id: string; title: string; description: string; view: WidgetView; sizes: WidgetSize[]; scopes: WidgetScope[];
  source: string; settings: Record<string, unknown>; tall?: boolean; multiple?: boolean;
  /** Other views a shipped widget may be drawn in, and the filters a layout item may set (view, filter_project, filter_branch). */
  views?: WidgetView[]; filters?: string[];
  /** The definition of a custom widget; absent for a shipped one. */
  custom?: CustomWidget;
}
export type Audience = "person" | "project" | "organization";
export interface WidgetQuery { entity: string; filters?: Record<string, string>; sort?: string; limit?: number }
export interface CustomSource {
  kind: "query" | "insights" | "code";
  query?: WidgetQuery; insights?: { metric: string; days?: number; project?: string }; code?: { project: string; file?: string; step: string };
}
export interface CustomWidget {
  id: string; title: string; description?: string; view: WidgetView; sizes: WidgetSize[]; audience: Audience; project?: string;
  settings?: Record<string, string>; source: CustomSource; owner?: string; updated_at?: number; may_edit?: boolean;
}
export interface WidgetRow { label: string; detail?: string; href?: string; state?: "ok" | "bad" | "run" | "wait" | "idle"; at?: number; value?: string }
export interface WidgetData { view: WidgetView; rows: WidgetRow[]; count: number; value?: number; unit?: string; series?: { at: number; value: number }[]; preparing?: boolean; note?: string; at: number }
export interface SharedOffer { project: string; name: string; by: string; at: number }
export interface Following { project: string; name: string; by: string; at: number }
export interface CustomList { widgets: CustomWidget[]; views: WidgetView[]; entities: Record<string, Record<string, string[] | null>>; metrics: string[] }
export interface DashboardItem { id: string; size: WidgetSize; scope?: WidgetScope; settings?: Record<string, unknown> }
export interface DashboardLayout { widgets: DashboardItem[] }
export interface RoleInfo { id: string; title: string }
export interface Catalog { widgets: WidgetDef[]; roles: RoleInfo[]; max_widgets: number }
export interface MyDashboard { role: string; layout: DashboardLayout; default: DashboardLayout; customized: boolean; following: Following | null; shared: SharedOffer[] }

export const dashboardApi = {
  catalog: () => call<Catalog>("GET", "/api/v1/dashboard/widgets"),
  mine: (role: string) => call<MyDashboard>("GET", `/api/v1/me/dashboard?role=${encodeURIComponent(role)}`),
  saveMine: (role: string, layout: DashboardLayout) => call<MyDashboard>("PUT", `/api/v1/me/dashboard?role=${encodeURIComponent(role)}`, layout),
  resetMine: (role: string) => call<MyDashboard>("DELETE", `/api/v1/me/dashboard?role=${encodeURIComponent(role)}`),
  role: (role: string) => call<{ role: string; layout: DashboardLayout; customized: boolean; built_in: DashboardLayout }>("GET", `/api/v1/dashboards/roles/${encodeURIComponent(role)}`),
  saveRole: (role: string, layout: DashboardLayout) => call<{ layout: DashboardLayout }>("PUT", `/api/v1/dashboards/roles/${encodeURIComponent(role)}`, layout),
  use: (project: string, mode: "adopt" | "follow", role: string) => call<MyDashboard>("POST", `/api/v1/me/dashboard/shared?role=${encodeURIComponent(role)}`, { project, mode }),
  unfollow: (role: string) => call<MyDashboard>("DELETE", `/api/v1/me/dashboard/shared?role=${encodeURIComponent(role)}`),
  share: (project: string, name: string, layout: DashboardLayout) => call<{ shared: SharedOffer | null }>("PUT", `/api/v1/projects/${encodeURIComponent(project)}/dashboard`, { name, layout }),
  unshare: (project: string) => call<{ shared: SharedOffer | null }>("DELETE", `/api/v1/projects/${encodeURIComponent(project)}/dashboard`),
  custom: () => call<CustomList>("GET", "/api/v1/dashboard/custom-widgets"),
  createCustom: (w: Omit<CustomWidget, "id">) => call<CustomWidget>("POST", "/api/v1/dashboard/custom-widgets", w),
  updateCustom: (id: string, w: Omit<CustomWidget, "id">) => call<CustomWidget>("PUT", `/api/v1/dashboard/custom-widgets/${encodeURIComponent(id)}`, w),
  deleteCustom: (id: string) => call<{ deleted: string }>("DELETE", `/api/v1/dashboard/custom-widgets/${encodeURIComponent(id)}`),
  customData: (id: string, background = false) => call<WidgetData>("GET", `/api/v1/dashboard/custom-widgets/${encodeURIComponent(id)}/data`, undefined, { background }),
  resetRole: (role: string) => call<{ layout: DashboardLayout }>("DELETE", `/api/v1/dashboards/roles/${encodeURIComponent(role)}`),
};

/** The text settings a widget declares (its settings schema's string properties), for the editor. */
export interface SettingField { key: string; title: string; format: "line" | "textarea" | "address" | "project"; maxLength: number }
export function settingFields(d: WidgetDef): SettingField[] {
  const props = (d.settings?.properties ?? {}) as Record<string, { type?: string; title?: string; format?: SettingField["format"]; maxLength?: number }>;
  return Object.entries(props).filter(([, p]) => p.type === "string").map(([key, p]) => ({ key, title: p.title ?? key, format: p.format ?? "line", maxLength: p.maxLength ?? 200 }));
}

/** The widget an item stands for: its id is the widget's, or the widget's and a suffix ("note-2"). */
export const baseId = (id: string) => (isCustom(id) ? id : id.split("-")[0]);
/** A custom widget's id: x- and a few letters and digits. */
export const isCustom = (id: string) => /^x-[a-z0-9]{6,16}$/.test(id);

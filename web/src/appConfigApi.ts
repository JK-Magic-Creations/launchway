import { call } from "./api";

// Application configuration: typed settings of one application in each environment. The server decides everything (what
// a value may be, which layer wins, whether a change waits for an approval, what is delivered where); these are its
// answers and the calls the pages make. A secret is only ever a reference.

export type SettingType = "string" | "number" | "bool" | "json" | "duration" | "secret";
export const SETTING_TYPES: SettingType[] = ["string", "number", "bool", "json", "duration", "secret"];
export type SettingMode = "static" | "live";

export interface Rules { regex?: string; min?: number; max?: number; min_length?: number; max_length?: number; enum?: string[]; min_duration?: string; max_duration?: string; schema?: unknown }
export interface Setting { name: string; type: SettingType; mode: SettingMode; description?: string; rules?: Rules; safe?: unknown; version: number; updated_at: number; updated_by: string }
export interface Layer { owner: "application" | "repository"; environment?: string; zone?: string; value: unknown }
export interface Why { rule: string; winner?: Layer; shadowed?: { layer: Layer; why: string }[] }
export interface SettingValue { name: string; type: SettingType; mode: SettingMode; description?: string; safe?: unknown; set: boolean; value?: unknown; why: Why; conflict?: string }
export interface ConfigChange {
  id: number; at: number; project: string; service: string; environment?: string; zone?: string; name: string; action: string;
  old?: unknown; new?: unknown; actor: string; reason?: string; via?: string; status: "applied" | "pending" | "rejected" | "withdrawn";
  retreat?: boolean; approvals: { need?: number; by?: { user: string; at: number; comment?: string }[] }; decided_by?: string; version?: number; change_record?: string;
}
export interface ConfigView { project: string; service: string; settings: Setting[]; environment?: string; values?: SettingValue[]; waiting: ConfigChange[] }
export interface Diff { name: string; kind: "added" | "removed" | "changed"; from?: unknown; to?: unknown }
export interface Comparison { from: string; to: string; changes: Diff[]; same: number }
export interface Drift { name: string; kind: "changed" | "missing" | "extra"; held?: string; observed?: string }
export interface Delivered {
  project: string; service: string; environment: string; zone?: string; spec: { runtime: string; kubernetes?: { namespace: string; config_map?: string; reload?: string; workload_kind?: string; workload_name?: string }; host?: { path: string; format?: string } };
  state: string; result?: string; channel: "runner" | "manual"; hash: string; delivered_at?: number; observed_at?: number; behind: boolean; drifted: boolean; drift?: Drift[];
}
export interface AppKey { id: string; environment: string; name?: string; prefix: string; created_at: number; expires_at?: number; revoked_at?: number; last_used_at?: number }
export interface SetOutcome { change: ConfigChange; waiting?: boolean; needs?: string }
export interface ImportItem { name: string; type: SettingType; value: string; result: string; detail?: string }

const base = (project: string, service: string) => `/api/v1/projects/${encodeURIComponent(project)}/applications/${encodeURIComponent(service)}/config`;
const q = (o: Record<string, string | undefined>) => { const s = new URLSearchParams(); for (const [k, v] of Object.entries(o)) if (v) s.set(k, v); const t = s.toString(); return t ? `?${t}` : ""; };

export const appConfigApi = {
  view: (project: string, service: string, environment: string, background = false) =>
    call<ConfigView>("GET", base(project, service) + q({ environment }), undefined, { background }),
  define: (project: string, service: string, name: string, body: { type: SettingType; mode: SettingMode; description?: string; rules?: Rules; safe?: unknown; reason: string }) =>
    call<Setting>("PUT", `${base(project, service)}/settings/${encodeURIComponent(name)}`, body),
  set: (project: string, service: string, name: string, body: { environment: string; zone?: string; owner?: string; value?: unknown; unset?: boolean; reason: string }) =>
    call<SetOutcome>("PUT", `${base(project, service)}/values/${encodeURIComponent(name)}`, body),
  retreat: (project: string, service: string, name: string, body: { environment: string; zone?: string; reason?: string }) =>
    call<SetOutcome>("POST", `${base(project, service)}/retreat/${encodeURIComponent(name)}`, body),
  compare: (project: string, service: string, from: string, to: string) => call<Comparison>("GET", `${base(project, service)}/compare${q({ from, to })}`),
  history: (project: string, service: string, environment: string, setting = "", background = false) =>
    call<{ changes: ConfigChange[] }>("GET", `${base(project, service)}/history${q({ environment, setting })}`, undefined, { background }),
  delivery: (project: string, service: string, background = false) => call<{ deliveries: Delivered[] }>("GET", `${base(project, service)}/delivery`, undefined, { background }),
  setDelivery: (project: string, service: string, body: { environment: string; zone?: string; spec: unknown }) => call<Delivered>("PUT", `${base(project, service)}/delivery`, body),
  render: (project: string, service: string, environment: string, format: string) => call<{ body: string; step: string; hash: string }>("GET", `${base(project, service)}/render${q({ environment, format })}`),
  import: (project: string, service: string, body: { environment: string; format: string; text: string; apply: boolean; live?: boolean; reason?: string }) =>
    call<{ items: ImportItem[]; applied: boolean }>("POST", `${base(project, service)}/import`, body),
  keys: (project: string, service: string, environment: string) => call<{ keys: AppKey[] }>("GET", `${base(project, service)}/keys${q({ environment })}`),
  makeKey: (project: string, service: string, body: { environment: string; name: string; kind?: "server" | "client" }) => call<{ key: string; info: AppKey; note: string }>("POST", `${base(project, service)}/keys`, body),
  rotateKey: (project: string, service: string, id: string) => call<{ key: string; info: AppKey; note: string }>("POST", `${base(project, service)}/keys/${encodeURIComponent(id)}/rotate`, {}),
  revokeKey: (project: string, service: string, id: string) => call<unknown>("DELETE", `${base(project, service)}/keys/${encodeURIComponent(id)}`),
  decide: (project: string, id: number, what: "approve" | "reject" | "withdraw" | "revert", comment: string) =>
    call<unknown>("POST", `/api/v1/projects/${encodeURIComponent(project)}/config-changes/${id}/${what}`, { comment }),
};

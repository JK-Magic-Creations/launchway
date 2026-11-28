// Calls for change records, incidents and the change calendar. They mirror internal/api/changes.go, incidents.go and
// change_calendar.go.
import { call } from "./api";

const enc = encodeURIComponent;

export interface RiskReason { rule: string; weight: number; why?: string }
export interface StepFact { step: string; kind?: string; status: string; detail?: string }
export interface ChangeRecord {
  id: string; external_id?: string; provider: string; project?: string; repository?: string; environment?: string; service?: string; tier?: string;
  run_id?: string; run_number?: number; deployment_id?: string; version?: string; previous_version?: string; commit?: string; branch?: string;
  summary?: string; why?: string; type: "standard" | "normal" | "emergency"; mode: string; receipt: boolean; state: string;
  risk_score: number; risk_level?: string; risk_reasons: RiskReason[]; starter?: string; authors: string[];
  evidence: { facts: { files_changed: number; tests: string; known_range: boolean }; steps?: StepFact[]; unmapped_authors?: string[]; mapped_authors?: { email: string; user: string }[] };
  back_out?: string; result?: string; result_detail?: string; rollback_run?: string; source: string; created_at: number; closed_at?: number;
  emergency_reason?: string; reviewed_by?: string; reviewed_at?: number; template?: string; needed?: number; approval_note?: string;
}
export interface TimelineEntry { seq: number; at: number; kind: string; actor?: string; detail?: string }
export interface Clearance { actor: string; decision: string; stage: string; comment?: string; at: number }
export interface ChangeView { change: ChangeRecord; events: TimelineEntry[]; approvals: Clearance[]; open: boolean; needs_review: boolean }

export interface IncidentRecord {
  id: string; external_id?: string; project?: string; repository?: string; environment?: string; title: string; detail?: string; severity?: string;
  state: "open" | "mitigated" | "resolved"; draft: boolean; source: string; change_id?: string; opened_at: number; mitigated_at?: number; resolved_at?: number; created_by?: string;
}
export interface Cause { change_id: string; score: number; strong: boolean; reason: string; state: string; decided_by?: string }
export interface RollbackOffer { available: boolean; why?: string; change?: string; environment?: string; from_version?: string; to_version?: string; risk?: string }
export interface IncidentView { incident: IncidentRecord; events: TimelineEntry[]; causes: Cause[]; rollback?: RollbackOffer; minutes_to_restore?: number }

export interface CalendarEnvironment { name: string; tier: string; change: string; window?: { words: string }; hold?: { kind: string; why: string } }
export interface Freeze { id: string; environment?: string; starts_at: number; ends_at: number; reason: string }
export interface Calendar { from: number; to: number; environments: CalendarEnvironment[]; freezes: Freeze[]; changes: ChangeRecord[] }

const q = (o: Record<string, string | number | boolean | undefined>) => {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(o)) if (v !== undefined && v !== "" && v !== false) p.set(k, v === true ? "1" : String(v));
  const s = p.toString();
  return s ? "?" + s : "";
};

export const changesApi = {
  list: (f: { project?: string; repository?: string; environment?: string; state?: string; open?: boolean; limit?: number } = {}, background = false) =>
    call<ChangeRecord[]>("GET", "/api/v1/changes" + q(f), undefined, { background }),
  get: (id: string, background = false) => call<ChangeView>("GET", `/api/v1/changes/${enc(id)}`, undefined, { background }),
  approve: (id: string, comment: string) => call<unknown>("POST", `/api/v1/changes/${enc(id)}/approve`, { comment }),
  reject: (id: string, comment: string) => call<unknown>("POST", `/api/v1/changes/${enc(id)}/reject`, { comment }),
  calendar: (f: { from?: string; to?: string; environment?: string } = {}, background = false) =>
    call<Calendar>("GET", "/api/v1/change-calendar" + q(f), undefined, { background }),
  incidents: (f: { project?: string; state?: string; open?: boolean; drafts?: boolean; limit?: number } = {}, background = false) =>
    call<IncidentRecord[]>("GET", "/api/v1/incidents" + q(f), undefined, { background }),
  incident: (id: string, background = false) => call<IncidentView>("GET", `/api/v1/incidents/${enc(id)}`, undefined, { background }),
  incidentAct: (id: string, action: "confirm" | "mitigate" | "resolve" | "rollback" | "link", body: { change?: string; note?: string } = {}) =>
    call<unknown>("POST", `/api/v1/incidents/${enc(id)}/${action}`, body),
};

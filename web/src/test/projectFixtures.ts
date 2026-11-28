/** The inventory of Projects: the list, one Project's page of cards, and what the dialogs ask for. */
export function projectFixtures(): Record<string, unknown> {
  const row = (name: string, over: Record<string, unknown> = {}) => ({ name, display_name: "", pci_scope: false, source: "builtin", flights: 1, components: 2, needs: 0, running: 0, health: "healthy", mine: false, last_at: 1794646800000, ...over });
  const component = (id: string, kind: string, name: string, over: Record<string, unknown> = {}) => ({ id, kind, name, ref: name, flight: name.split(" ")[0], home_project: "payments", source: "builtin", projects: ["payments"], allowed_environments: [], ...over });
  return {
    "/api/v1/inventory": {
      projects: [
        row("payments", { display_name: "Payments API", description: "Card payments, refunds and settlement", owner: "ada", support_group: "payments-oncall", business_application: "Card Payments", cmdb_id: "APM0004211", pci_scope: true, mine: true, flights: 2, components: 4, needs: 1, health: "failing" }),
        row("storefront", { display_name: "Storefront", owner: "dana", business_application: "Web", last_at: 1794646000000 }),
        row("loyalty", { display_name: "Loyalty", health: "running", running: 1, last_at: 1794645000000 }),
      ],
      business_applications: [{ name: "card-payments", display_name: "Card Payments", source: "manual" }],
      connection: { provider: "builtin", last_synced_at: 0, has_secret: false }, unassigned: 2, conflicts: 0, may_manage: true },
    "/api/v1/units/payments/inventory": {
      name: "payments", display_name: "Payments API", service: { project: "payments", owner: "ada", support_group: "payments-oncall", business_application: "Card Payments", cmdb_id: "APM0004211", pci_scope: true, organization: "Retail", source: "manual", updated_at: 1794646800000 },
      components: [component("cmp_api", "repository", "payments-api", { flight: "payments-api", allowed_environments: ["staging"], cmdb_id: "CI-01" }), component("cmp_sdk", "repository", "card-sdk", { flight: "card-sdk", home_project: "storefront", projects: ["payments", "storefront"] }),
        component("cmp_ci", "pipeline", "payments-api default", { flight: "payments-api" }), component("cmp_img", "image", "registry.example/payments/api", { flight: "" })],
      counts: { repository: 2, pipeline: 1, image: 1 }, environments: ["staging", "production"],
      launches: { cmp_api: { staging: { version: "v2.4.1", allowed: true }, production: { allowed: false } }, cmp_sdk: { staging: { version: "3.1.0", allowed: true }, production: { version: "3.0.9", allowed: true } },
        cmp_ci: { staging: { allowed: true }, production: { allowed: true } } },
      flights: [{ name: "payments-api", favorite: false, last: "running", last_id: "run_212", last_number: 212, running: 1, needs: 0, history: [], pipelines: 1 }],
      clearances: [{ key: "d1", kind: "decision", tone: "warn", project: "payments-api", title: "payments-db 41 to production", why: "CAB", do: "Review", since: 1794646000000, href: "/runs/run_9" }],
      changes: [{ id: "chg_1", external_id: "CHG0031170", project: "payments", summary: "payments-api v2.4.1", source: "servicenow", created_at: 1794646000000 }],
      incidents: [{ id: "inc_1", external_id: "INC0098812", title: "refund latency", severity: "P3", state: "open", project: "payments", caused_by: "chg_1", opened_at: 1794646500000 }],
      change_failure: { changes: 1, caused_incidents: 1, rate: 1, available: true },
      delivery: { launches: 9, failures: 1, frequency_per_week: 9, lead_time_median_s: 21600, change_failure_rate: 0.04, time_to_restore_median_s: 2280, unrestored: 0 }, metrics_days: 90,
      connection: { provider: "builtin", last_synced_at: 0, has_secret: false }, may_edit: true, may_manage: true },
    "/api/v1/inventory/components": { components: [
      component("cmp_new", "repository", "payments-webhooks", { projects: [], home_project: "", cmdb_id: "CI-05" }), component("cmp_other", "repository", "fraud-rules", { projects: [], home_project: "" }), component("cmp_p", "pipeline", "payments-webhooks default", { projects: [], home_project: "" })] },
    "/api/v1/inventory/components?pending=1&project=payments": { pending: [{ component: component("cmp_evil", "repository", "evil-repo", { projects: [], home_project: "", cmdb_id: "" }), project: "payments", why: "file" }] },
    "/api/v1/inventory/components/cmp_new/suggestions": { suggestions: [{ project: "payments", score: 100, why: "the repository's service file names this application service" }] },
    "/api/v1/inventory/rules": { rules: [{ id: "rul_1", kind: "topic", pattern: "payments", project: "payments" }] },
    "/api/v1/inventory/connection": { provider: "builtin", last_synced_at: 0, has_secret: false, config: {}, kinds: ["builtin", "servicenow", "rest", "code"] },
    "/api/v1/inventory/conflicts": { conflicts: [] },
    "/api/v1/inventory/services": { provider: "servicenow", services: [{ id: "APM0004230", name: "Payments Console", owner: "Maya Patel", business_application: "Payments", pci_scope: false }, { id: "APM0004211", name: "Payments API", project: "payments", pci_scope: true }] },
  };
}

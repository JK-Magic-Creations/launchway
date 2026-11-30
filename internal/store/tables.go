package store

import "sort"

// Class says what a table is for the wall.
type Class int

const (
	// Global tables belong to the installation, not to a Base: the schema
	// marker, the keyring's root-wrapped keys, the list of Bases, accounts
	// (opaque ids only), the host's own identity.
	Global Class = iota + 1
	// Scoped tables (Base tables) carry base_id, begin every key with it, and (on PostgreSQL,
	// with several Bases on) a row-level security policy.
	Scoped
	// Pending tables will be Scoped tables in the stage named; until then they
	// are unprotected. The list is an allow-list that only shrinks: moving a
	// table to Scoped removes its line, and nothing may be added to it
	// (docs/development/the-wall.md).
	Pending
)

func (c Class) String() string {
	switch c {
	case Global:
		return "global"
	case Scoped:
		return "base"
	case Pending:
		return "pending"
	}
	return "?"
}

// Growth says how a table's row count moves, which decides what must bound it and how its migrations may touch it
// (docs/development/growth-classes.md).
type Growth string

const (
	// GrowthSmall tables hold a number of rows that people decide: configuration, identity, one row per Repository or
	// per Organization, counters, keys. Pipeline throughput does not add rows to them.
	GrowthSmall Growth = "small"
	// GrowthGrows tables gain rows with activity (Flights, events, comments, history, evidence). Each needs a bound.
	GrowthGrows Growth = "grows"
	// GrowthQueue tables hold work or leases in flight, and must stay small because rows leave when the work does.
	GrowthQueue Growth = "queue"
	// GrowthRollup tables hold one row per key and period (a day, a month); they grow with time, not with volume.
	GrowthRollup Growth = "rollup"
)

// NoBound begins the Bound of a table nothing limits today. Such a table must be named in the shrink-only list
// quality/growth-baseline.json, so that the unbounded tables are counted and cannot be added to.
const NoBound = "NONE TODAY"

// Table is one row of the registry.
type Table struct {
	Name  string
	Class Class
	// Stage names the stage of docs/development/the-wall.md that moves a
	// Pending table (S2 ... S6); empty otherwise.
	Stage string
	// Why says in a few words what a Global table is, or what a Pending
	// table is keyed by today.
	Why string
	// Growth is the table's growth class. Every table declares one.
	Growth Growth
	// Bound says in plain words what limits the table as the code is today: the retention rule that removes rows (and
	// its default), a cap, the parent whose removal takes the rows, or what makes the table small. NoBound ("NONE
	// TODAY: ...") says honestly that nothing does.
	Bound string
	// BoundKey is the column a bound or a partition would key on (a time, or the parent's id). Required unless the
	// table is small.
	BoundKey string
}

// Tables lists every table of the schema once. A test migrates a fresh
// database and fails if a table is missing here, or listed and absent. A branch
// that adds a table adds its line in the same change (see the-wall.md).
var Tables = []Table{
	// Global.
	{Name: "meta", Class: Global, Why: "schema version and liveness"},
	{Name: "bases", Class: Global, Why: "the list of Organizations (the operator's view)"},
	{Name: "accounts", Class: Global, Why: "opaque account ids only: no name, no address"},
	{Name: "setup_state", Class: Global, Why: "the installation's one-time first-administrator code"},
	{Name: "encryption_state", Class: Global, Why: "the installation id and the keyring's progress"},
	{Name: "encryption_keks", Class: Global, Why: "key-encryption keys wrapped by the root key"},
	{Name: "ssh_host_keys", Class: Global, Why: "the Git-over-SSH server's own identity"},
	{Name: "installation_limits", Class: Global, Why: "the operator's ceilings"},

	// Base, Stage 1: identity.
	{Name: "users", Class: Scoped},
	{Name: "sessions", Class: Scoped},
	{Name: "api_tokens", Class: Scoped},
	{Name: "local_accounts", Class: Scoped},
	{Name: "local_links", Class: Scoped},
	{Name: "local_recovery_codes", Class: Scoped},
	{Name: "memberships", Class: Scoped},
	{Name: "service_accounts", Class: Scoped},
	{Name: "dashboard_layouts", Class: Scoped},

	// Base, Stage S4: configuration, variables and keys.
	{Name: "config_objects", Class: Scoped},
	{Name: "config_changes", Class: Scoped},
	{Name: "config_imports", Class: Scoped},
	{Name: "config_revisions", Class: Scoped},
	{Name: "variables", Class: Scoped},
	{Name: "variable_changes", Class: Scoped},
	{Name: "encryption_deks", Class: Scoped},
	{Name: "encryption_base_keks", Class: Scoped},

	// Base, Stage S3: the Git hosting core (schema 82).
	{Name: "forge_connections", Class: Scoped},
	{Name: "forge_repositories", Class: Scoped},
	{Name: "forge_events", Class: Scoped},
	{Name: "forge_deliveries", Class: Scoped},
	{Name: "outside_hooks", Class: Scoped},
	{Name: "repo_aliases", Class: Scoped},
	{Name: "repo_trash", Class: Scoped},
	{Name: "ssh_keys", Class: Scoped},

	// Base, Stage S5: the Runners' identities (schema 82).
	{Name: "runner_join_tokens", Class: Scoped},
	{Name: "runner_identities", Class: Scoped},
	{Name: "runner_access_tokens", Class: Scoped},
	{Name: "runner_assertions", Class: Scoped},

	// Base, Stage S5: the Runners' roster and the build caches (schemas 82 and 90).
	{Name: "runners", Class: Scoped},
	{Name: "caches", Class: Scoped},
	{Name: "cache_usage", Class: Scoped},
	{Name: "cache_policy", Class: Scoped},

	// Base, Stage S4.1 part 1: work items and what hangs on them, the scopes' numbering and settings, comments, links (schema 93).
	{Name: "work_items", Class: Scoped},
	{Name: "work_scopes", Class: Scoped},
	{Name: "work_labels", Class: Scoped},
	{Name: "work_assignees", Class: Scoped},
	{Name: "work_watchers", Class: Scoped},
	{Name: "work_criteria", Class: Scoped},
	{Name: "work_comments", Class: Scoped},
	{Name: "work_comment_edits", Class: Scoped},
	{Name: "work_links", Class: Scoped},
	{Name: "work_code_links", Class: Scoped},
	{Name: "work_reactions", Class: Scoped},
	{Name: "work_time_entries", Class: Scoped},
	{Name: "work_decisions", Class: Scoped},

	// Base: the commit each step is known good at (schema 92).
	{Name: "path_bases", Class: Scoped},

	// Base, Stage S5: an Organization's ceilings and its weight in the share of the Runners (schema 82).
	{Name: "base_limits", Class: Scoped},

	// Base: the inventory of Projects (schemas 77 to 79).
	{Name: "business_applications", Class: Scoped},
	{Name: "project_services", Class: Scoped},
	{Name: "components", Class: Scoped},
	{Name: "component_projects", Class: Scoped},
	{Name: "component_environments", Class: Scoped},
	{Name: "assignment_rules", Class: Scoped},
	{Name: "cmdb_connection", Class: Scoped},
	{Name: "cmdb_conflicts", Class: Scoped},
	{Name: "inventory_changes", Class: Scoped},
	{Name: "inventory_incidents", Class: Scoped},

	// Base: change records (schema 83 on).
	{Name: "changes", Class: Scoped},
	{Name: "change_events", Class: Scoped},
	{Name: "risk_policies", Class: Scoped},
	{Name: "change_templates", Class: Scoped},
	{Name: "change_approvals", Class: Scoped},
	{Name: "change_freezes", Class: Scoped},
	{Name: "incidents", Class: Scoped},
	{Name: "incident_events", Class: Scoped},
	{Name: "incident_changes", Class: Scoped},
	// Base: application configuration (schema 81).
	{Name: "appcfg_defs", Class: Scoped},
	{Name: "appcfg_layers", Class: Scoped},
	{Name: "appcfg_changes", Class: Scoped},
	{Name: "appcfg_keys", Class: Scoped},
	{Name: "appcfg_deliveries", Class: Scoped},

	// Pending S2: the run engine.
	{Name: "runs", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "run_archive", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "history_policy", Class: Pending, Stage: "S2", Why: "project name; the installation row has none"},
	{Name: "run_counters", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "run_queue", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "run_variables", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "refs_seen", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "push_pipelines", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "push_decisions", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "events", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "steps", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "logs", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "leases", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "step_inputs", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "step_waits", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "step_usage", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "custom_step_uses", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "release_outside", Class: Pending, Stage: "S2", Why: "release id"},
	{Name: "release_downloads", Class: Pending, Stage: "S2", Why: "release id"},
	{Name: "tag_rules", Class: Scoped},
	{Name: "flight_badges", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "repo_languages", Class: Scoped},
	{Name: "repo_contributors", Class: Scoped},
	{Name: "hosting_settings", Class: Global, Why: "the operator's hosting settings"},
	{Name: "notices", Class: Pending, Stage: "S2", Why: "recipient (a person)"},
	{Name: "notice_prefs", Class: Pending, Stage: "S2", Why: "person"},
	{Name: "notice_watch", Class: Pending, Stage: "S2", Why: "person"},
	{Name: "notice_people", Class: Pending, Stage: "S2", Why: "person"},
	{Name: "mail_queue", Class: Pending, Stage: "S2", Why: "recipient (a person)"},
	{Name: "signing_keys", Class: Pending, Stage: "S2", Why: "owner (a person); fingerprint is unique across the installation"},
	{Name: "signature_cache", Class: Pending, Stage: "S2", Why: "object name (a hash of the object's content)"},
	{Name: "signing_installation", Class: Pending, Stage: "S2", Why: "the installation's own key"},
	{Name: "outside_flights", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "outside_comments", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "lane_holders", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "lane_waiting", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "schedule_fires", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "schedule_seen", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "ai_usage", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "ai_explanations", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "artifacts", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "artifact_files", Class: Pending, Stage: "S2", Why: "artifact"},
	{Name: "artifact_usage", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "coverage_reports", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "coverage_files", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "test_reports", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "test_cases", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "findings", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "finding_reports", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "finding_rules", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "sbom_reports", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "sbom_components", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "images", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "image_refs", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "verifications", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "verify_baselines", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "deployments", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "deployment_timeline", Class: Pending, Stage: "S2", Why: "deployment"},
	{Name: "deploy_queue", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "deploy_locks", Class: Pending, Stage: "S2", Why: "environment and project name"},
	{Name: "deploy_commands", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "environment_state", Class: Pending, Stage: "S2", Why: "environment and project name"},
	{Name: "rollbacks", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "rollback_reverts", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "policy_evaluations", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "policy_waivers", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "policy_waiver_events", Class: Pending, Stage: "S2", Why: "waiver"},

	// Pending S3: Git hosting, pull requests, Git connections.
	{Name: "repo_refs", Class: Scoped},
	{Name: "repo_packs", Class: Scoped},
	{Name: "repo_generation", Class: Scoped},
	{Name: "repo_maintenance", Class: Scoped},
	{Name: "repo_mirrors", Class: Scoped},
	{Name: "repo_pull_settings", Class: Scoped},
	{Name: "repo_webhooks", Class: Scoped},
	{Name: "repo_hook_deliveries", Class: Scoped},
	{Name: "branch_rules", Class: Scoped},
	{Name: "branch_writers", Class: Scoped},
	{Name: "imported_issues", Class: Scoped},
	{Name: "imported_comments", Class: Scoped},
	{Name: "pull_requests", Class: Scoped},
	{Name: "pull_counters", Class: Scoped},
	{Name: "pull_comments", Class: Scoped},
	{Name: "pull_people", Class: Scoped},
	{Name: "pull_reviews", Class: Scoped},
	{Name: "pull_revisions", Class: Scoped},
	{Name: "pull_runs", Class: Scoped},
	{Name: "owner_fork_settings", Class: Scoped},

	// Pending S4: settings, variables, keys.
	{Name: "policy_sources", Class: Pending, Stage: "S4", Why: "name"},
	{Name: "step_resource_defaults", Class: Pending, Stage: "S4", Why: "kind"},
	{Name: "step_resource_limits", Class: Pending, Stage: "S4", Why: "name"},
	{Name: "target_observers", Class: Pending, Stage: "S4", Why: "target"},

	// Pending S5: Stations, caches, blobs.
	{Name: "artifact_blobs", Class: Pending, Stage: "S5", Why: "content hash shared across projects"},
	{Name: "blob_uploads", Class: Pending, Stage: "S5", Why: "key"},
	{Name: "blob_parts", Class: Pending, Stage: "S5", Why: "upload"},
	{Name: "blob_chunks", Class: Pending, Stage: "S5", Why: "upload"},
	{Name: "blob_objects", Class: Pending, Stage: "S5", Why: "key"},

	// Pending S6: audit, notifications, webhooks.
	{Name: "audit", Class: Pending, Stage: "S6", Why: "username; installation-wide sequence"},
	{Name: "notifications", Class: Pending, Stage: "S6", Why: "project name"},
	{Name: "notify_state", Class: Pending, Stage: "S6", Why: "name"},
	{Name: "webhook_deliveries", Class: Pending, Stage: "S6", Why: "project name"},

	// Pending: tables added by the features merged since the registry was made (work tracking, organizing,
	// the Depot, toggles, events, releases, Standing orders, the software graph, configuration as code, fleets).
	// Each names the stage that gives it a Base; none may be added after this release.
	{Name: "cac_reports", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "event_cursors", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "event_decisions", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "event_dedupe", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "event_log", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "event_sources", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "event_source_health", Class: Pending, Stage: "S2", Why: "event source"},
	{Name: "event_windows", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "fleet_hosts", Class: Pending, Stage: "S4", Why: "Environment name"},
	{Name: "graph_edges", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "graph_nodes", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "graph_overrides", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "graph_runs", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "org_activity", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "org_folder_items", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "org_folders", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "org_labels", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "org_layouts", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "org_user_layouts", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "pull_queue", Class: Scoped},
	{Name: "pull_viewed", Class: Scoped},
	{Name: "registry_blobs", Class: Pending, Stage: "S5", Why: "project"},
	{Name: "registry_gc_state", Class: Pending, Stage: "S5", Why: "project"},
	{Name: "registry_manifest_refs", Class: Pending, Stage: "S5", Why: "project"},
	{Name: "registry_manifests", Class: Pending, Stage: "S5", Why: "project"},
	{Name: "registry_policies", Class: Pending, Stage: "S5", Why: "project"},
	{Name: "registry_repo_blobs", Class: Pending, Stage: "S5", Why: "project"},
	{Name: "registry_repositories", Class: Pending, Stage: "S5", Why: "project"},
	{Name: "registry_tags", Class: Pending, Stage: "S5", Why: "project"},
	{Name: "registry_upload_chunks", Class: Pending, Stage: "S5", Why: "project"},
	{Name: "registry_uploads", Class: Pending, Stage: "S5", Why: "project"},
	{Name: "release_assets", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "release_clearances", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "release_formation_members", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "release_formations", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "release_freezes", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "release_gates", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "release_promotions", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "releases", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "release_settings", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "run_trigger_allow", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "run_triggers", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "standing_decisions", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "standing_history", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "standing_settings", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "standing_tracked", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "standing_verdicts", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "test_flake_digests", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "test_stats", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "tf_locks", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "tf_state_versions", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "tf_workspaces", Class: Pending, Stage: "S2", Why: "project name"},
	{Name: "toggle_changes", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "toggle_envs", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "toggle_evals", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "toggle_keys", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "toggle_revs", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "toggles", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "toggle_safeguards", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "toggle_schedules", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "toggle_segments", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_agent_changes", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_agent_log", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_agent_reviews", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_agents", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_attachments", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_autonomy_state", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_claims", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_events", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_inbox", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_milestones", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_proposals", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_review_samples", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_sprint_items", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_sprints", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_usage", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "work_views", Class: Pending, Stage: "S4", Why: "project name or scope"},
	{Name: "inspect_requests", Class: Pending, Stage: "S2", Why: "run"},
	{Name: "inspect_chunks", Class: Pending, Stage: "S2", Why: "request"},
}

// Lookup returns the registry line of a table.
func Lookup(name string) (Table, bool) {
	for _, t := range Tables {
		if t.Name == name {
			return t, true
		}
	}
	return Table{}, false
}

// Names returns the names of the tables of a class, sorted.
func Names(c Class) []string {
	var out []string
	for _, t := range Tables {
		if t.Class == c {
			out = append(out, t.Name)
		}
	}
	sort.Strings(out)
	return out
}

// PendingByStage counts Pending tables by stage.
func PendingByStage() map[string]int {
	out := map[string]int{}
	for _, t := range Tables {
		if t.Class == Pending {
			out[t.Stage]++
		}
	}
	return out
}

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
	{Name: "meta", Class: Global, Why: "schema version and liveness", Growth: GrowthGrows, Bound: "fixed keys plus one idempotency answer per write request, which pruneWrites removes after 7 days", BoundKey: "key"},
	{Name: "schema_state", Class: Global, Why: "the installation's schema version, minimum and catalog fingerprint", Growth: GrowthSmall, Bound: "one row (id = 1), written by migrations and the start-up catalog check"},
	{Name: "schema_migrations", Class: Global, Why: "the migration ledger: what each applied migration ran, when and by which build", Growth: GrowthSmall, Bound: "one row per migration in the build's list, written once when it is applied; the number of migrations is fixed in the source"},
	{Name: "migration_jobs", Class: Global, Why: "the steps of online migrations: where each stands, its cursor, and the server that holds its lease", Growth: GrowthSmall, Bound: "one row per online step of each online or contract migration in the build's list (fixed in the source), written when the migration's transaction commits; a finished row is kept, as the record of when the step ran, and there is no other writer"},
	{Name: "cell_servers", Class: Global, Why: "the servers that are running: build, newest schema known, when last seen (the roster a contract migration reads)", Growth: GrowthSmall, Bound: "one row per server start (a server id is new at each start) and one more for its online runner while it has steps to run, written every ten seconds and removed when the server stops cleanly; the rows of servers that were killed are pruned after 24 hours of silence by the servers that write it"},
	{Name: "migration_actions", Class: Global, Why: "what an operator decided about an online migration: a release or a retry, who, when, why", Growth: GrowthSmall, Bound: "one row per operator decision, made by hand with launchway doctor migrations; a handful in the life of an installation"},
	{Name: "bases", Class: Global, Why: "the list of Organizations (the operator's view)", Growth: GrowthSmall, Bound: "one per Organization; the installation's ceiling"},
	{Name: "accounts", Class: Global, Why: "opaque account ids only: no name, no address", Growth: GrowthSmall, Bound: "one per person; opaque ids only"},
	{Name: "setup_state", Class: Global, Why: "the installation's one-time first-administrator code", Growth: GrowthSmall, Bound: "one row: the first-administrator code"},
	{Name: "encryption_state", Class: Global, Why: "the installation id and the keyring's progress", Growth: GrowthSmall, Bound: "a few keys: installation id and keyring progress"},
	{Name: "encryption_keks", Class: Global, Why: "key-encryption keys wrapped by the root key", Growth: GrowthSmall, Bound: "a few key versions"},
	{Name: "ssh_host_keys", Class: Global, Why: "the Git-over-SSH server's own identity", Growth: GrowthSmall, Bound: "one per algorithm"},
	{Name: "installation_limits", Class: Global, Why: "the operator's ceilings", Growth: GrowthSmall, Bound: "one row per limit name"},

	// Base, Stage 1: identity.
	{Name: "users", Class: Scoped, Growth: GrowthSmall, Bound: "one per person of an Organization"},
	{Name: "sessions", Class: Scoped, Growth: GrowthQueue, Bound: "deleted at sign-out, sign-in sweeps expired and idle ones", BoundKey: "expires_at"},
	{Name: "api_tokens", Class: Scoped, Growth: GrowthSmall, Bound: "per person and service account; expired tokens are listed and revoked by hand"},
	{Name: "local_accounts", Class: Scoped, Growth: GrowthSmall, Bound: "one per local sign-in account"},
	{Name: "local_links", Class: Scoped, Growth: GrowthQueue, Bound: NoBound + ": an unused link is replaced when another of its kind is issued, but a used or expired one stays forever", BoundKey: "expires_at"},
	{Name: "local_recovery_codes", Class: Scoped, Growth: GrowthSmall, Bound: "a fixed set of codes per account"},
	{Name: "memberships", Class: Scoped, Growth: GrowthSmall, Bound: "one per person per Organization"},
	{Name: "service_accounts", Class: Scoped, Growth: GrowthSmall, Bound: "one per service account"},
	{Name: "dashboard_layouts", Class: Scoped, Growth: GrowthSmall, Bound: "one per owner and page"},

	// Base, Stage S4: configuration, variables and keys.
	{Name: "config_objects", Class: Scoped, Growth: GrowthSmall, Bound: "one per configuration object"},
	{Name: "config_changes", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": history.retain removes older changes but is unset by default, so nothing is removed unless an administrator sets it", BoundKey: "at"},
	{Name: "config_imports", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": one row per import call even when nothing changed; nothing deletes", BoundKey: "at"},
	{Name: "config_revisions", Class: Scoped, Growth: GrowthSmall, Bound: "one row per Organization"},
	{Name: "variables", Class: Scoped, Growth: GrowthSmall, Bound: "one per variable and level"},
	{Name: "variable_changes", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": append-only history, never removed", BoundKey: "at"},
	{Name: "encryption_deks", Class: Scoped, Growth: GrowthSmall, Bound: "one per Organization, purpose and version"},
	{Name: "encryption_base_keks", Class: Scoped, Growth: GrowthSmall, Bound: "one live version per Organization plus retired ones"},

	// Base, Stage S3: the Git hosting core (schema 82).
	{Name: "forge_connections", Class: Scoped, Growth: GrowthSmall, Bound: "one per connected host"},
	{Name: "forge_repositories", Class: Scoped, Growth: GrowthSmall, Bound: "one per repository; base_limits.max_repos"},
	{Name: "forge_events", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": PruneEvents exists but only tests call it; nothing trims the table in the server", BoundKey: "at"},
	{Name: "forge_deliveries", Class: Scoped, Growth: GrowthQueue, Bound: "the delivery memory keeps at most a set number of keys per connection and PruneDeliveries drops old ones", BoundKey: "at"},
	{Name: "outside_hooks", Class: Scoped, Growth: GrowthSmall, Bound: "one per connected outside repository"},
	{Name: "repo_aliases", Class: Scoped, Growth: GrowthSmall, Bound: "one per repository rename"},
	{Name: "repo_trash", Class: Scoped, Growth: GrowthSmall, Bound: "one per repository in the trash until purged"},
	{Name: "ssh_keys", Class: Scoped, Growth: GrowthSmall, Bound: "per person or repository"},

	// Base, Stage S5: the Runners' identities (schema 82).
	{Name: "runner_join_tokens", Class: Scoped, Growth: GrowthSmall, Bound: "issued by an administrator; expired tokens stay listed"},
	{Name: "runner_identities", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": nothing deletes a row: leaving only sets revoked_at, and each ephemeral Runner adds a row per job", BoundKey: "enrolled_at"},
	{Name: "runner_access_tokens", Class: Scoped, Growth: GrowthQueue, Bound: "RunnerAuth.Prune deletes expired tokens", BoundKey: "expires_at"},
	{Name: "runner_assertions", Class: Scoped, Growth: GrowthQueue, Bound: "RunnerAuth.Prune deletes expired assertions", BoundKey: "expires_at"},

	// Base, Stage S5: the Runners' roster and the build caches (schemas 82 and 90).
	{Name: "runners", Class: Scoped, Growth: GrowthSmall, Bound: "the live roster; stale rows are pruned"},
	{Name: "caches", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": an ended cache keeps its row (status ended); bytes are bounded by the cache policy's idle days, maximum age and byte quota, rows are not", BoundKey: "created_at"},
	{Name: "cache_usage", Class: Scoped, Growth: GrowthSmall, Bound: "one counter per scope"},
	{Name: "cache_policy", Class: Scoped, Growth: GrowthSmall, Bound: "one per Repository"},

	// Base, Stage S4.1 part 1: work items and what hangs on them, the scopes' numbering and settings, comments, links (schema 93).
	{Name: "work_items", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": no ceiling on items per scope and nothing removes them", BoundKey: "created_at"},
	{Name: "work_scopes", Class: Scoped, Growth: GrowthSmall, Bound: "one per scope that has items"},
	{Name: "work_labels", Class: Scoped, Growth: GrowthGrows, Bound: "at most 50 labels per item", BoundKey: "item_id"},
	{Name: "work_assignees", Class: Scoped, Growth: GrowthGrows, Bound: "at most 20 assignees per item", BoundKey: "item_id"},
	{Name: "work_watchers", Class: Scoped, Growth: GrowthGrows, Bound: "one per person per item; removed on unwatch", BoundKey: "item_id"},
	{Name: "work_criteria", Class: Scoped, Growth: GrowthGrows, Bound: "at most 200 criteria per item", BoundKey: "item_id"},
	{Name: "work_comments", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": no cap on comments per item", BoundKey: "created_at"},
	{Name: "work_comment_edits", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": every edit of a comment is kept", BoundKey: "at"},
	{Name: "work_links", Class: Scoped, Growth: GrowthGrows, Bound: "removed with the link; no cap per item", BoundKey: "from_id"},
	{Name: "work_code_links", Class: Scoped, Growth: GrowthGrows, Bound: "removed with the link; no cap per item", BoundKey: "item_id"},
	{Name: "work_reactions", Class: Scoped, Growth: GrowthGrows, Bound: "one per person per target and reaction; removed on unreact", BoundKey: "target_id"},
	{Name: "work_time_entries", Class: Scoped, Growth: GrowthGrows, Bound: "removed by the person; capped at 24 hours per entry, no cap on entries", BoundKey: "item_id"},
	{Name: "work_decisions", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": one row per question item and work items are never removed; nothing deletes", BoundKey: "decided_at"},

	// Base: the commit each step is known good at (schema 92).
	{Name: "path_bases", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": PathBasesTx.Sweep exists but no server code calls it, so rows stay", BoundKey: "updated_at"},

	// Base, Stage S5: an Organization's ceilings and its weight in the share of the Runners (schema 82).
	{Name: "base_limits", Class: Scoped, Growth: GrowthSmall, Bound: "one per Organization"},

	// Base: the inventory of Projects (schemas 77 to 79).
	{Name: "business_applications", Class: Scoped, Growth: GrowthSmall, Bound: "inventory: one per application"},
	{Name: "project_services", Class: Scoped, Growth: GrowthSmall, Bound: "inventory: one per project"},
	{Name: "components", Class: Scoped, Growth: GrowthSmall, Bound: "inventory: one per component"},
	{Name: "component_projects", Class: Scoped, Growth: GrowthSmall, Bound: "inventory: one per component and project"},
	{Name: "component_environments", Class: Scoped, Growth: GrowthSmall, Bound: "inventory: one per component and environment"},
	{Name: "assignment_rules", Class: Scoped, Growth: GrowthSmall, Bound: "one per rule"},
	{Name: "cmdb_connection", Class: Scoped, Growth: GrowthSmall, Bound: "one per provider"},
	{Name: "cmdb_conflicts", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": conflicts are marked resolved and never removed", BoundKey: "found_at"},
	{Name: "inventory_changes", Class: Scoped, Growth: GrowthSmall, Bound: "unused; no code writes to it"},
	{Name: "inventory_incidents", Class: Scoped, Growth: GrowthSmall, Bound: "unused; no code writes to it"},

	// Base: change records (schema 83 on).
	{Name: "changes", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": change records are kept for evidence and never removed", BoundKey: "created_at"},
	{Name: "change_events", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": change history is kept and never removed", BoundKey: "at"},
	{Name: "risk_policies", Class: Scoped, Growth: GrowthSmall, Bound: "one per Organization"},
	{Name: "change_templates", Class: Scoped, Growth: GrowthSmall, Bound: "one per template"},
	{Name: "change_approvals", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": approvals are evidence and never removed", BoundKey: "at"},
	{Name: "change_freezes", Class: Scoped, Growth: GrowthSmall, Bound: "one per freeze window"},
	{Name: "incidents", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": incident records are kept for evidence and never removed", BoundKey: "opened_at"},
	{Name: "incident_events", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": incident history is kept and never removed", BoundKey: "at"},
	{Name: "incident_changes", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": links of incidents to changes are never removed", BoundKey: "decided_at"},
	// Base: application configuration (schema 81).
	{Name: "appcfg_defs", Class: Scoped, Growth: GrowthSmall, Bound: "one per definition"},
	{Name: "appcfg_layers", Class: Scoped, Growth: GrowthSmall, Bound: "one per layer"},
	{Name: "appcfg_changes", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": append-only history, never removed", BoundKey: "at"},
	{Name: "appcfg_keys", Class: Scoped, Growth: GrowthSmall, Bound: "one per issued key; revoked ones stay listed"},
	{Name: "appcfg_deliveries", Class: Scoped, Growth: GrowthSmall, Bound: "one row per project, service, environment and zone"},

	// Pending S2: the run engine.
	{Name: "runs", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "finished_at"},
	{Name: "run_archive", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: NoBound + ": one row per archived Flight; the bundle is archived but the row stays after the Flight is removed", BoundKey: "archived_at"},
	{Name: "history_policy", Class: Pending, Stage: "S2", Why: "project name; the installation row has none", Growth: GrowthSmall, Bound: "one per overriding Flight plus the installation's"},
	{Name: "run_counters", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "one per project"},
	{Name: "run_queue", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthQueue, Bound: "a row for each queued Flight, deleted when it starts or ends", BoundKey: "since"},
	{Name: "run_variables", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "refs_seen", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: NoBound + ": one row per ref ever seen; nothing deletes", BoundKey: "seen_at"},
	{Name: "push_pipelines", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthQueue, Bound: "a claim is deleted when its ref moves (forgetPipelineClaims); a claim whose change never completes stays", BoundKey: "ref"},
	{Name: "push_decisions", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: "the newest 50 per project, and path-rule outcomes for 30 days (pruneDecisions)", BoundKey: "at"},
	{Name: "events", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "steps", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "logs", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "leases", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthQueue, Bound: "deleted when the attempt ends; the reaper removes expired ones", BoundKey: "expires_at"},
	{Name: "step_inputs", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "step_waits", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthQueue, Bound: "deleted when the attempt is no longer waiting, and with the Flight", BoundKey: "run_id"},
	{Name: "step_usage", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "custom_step_uses", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "release_outside", Class: Pending, Stage: "S2", Why: "release id", Growth: GrowthGrows, Bound: NoBound + ": one row per release and mirror; nothing deletes", BoundKey: "created_at"},
	{Name: "release_downloads", Class: Pending, Stage: "S2", Why: "release id", Growth: GrowthGrows, Bound: NoBound + ": one counter per release asset; nothing deletes", BoundKey: "last_at"},
	{Name: "tag_rules", Class: Scoped, Growth: GrowthSmall, Bound: "one per rule"},
	{Name: "flight_badges", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "one per project"},
	{Name: "repo_languages", Class: Scoped, Growth: GrowthSmall, Bound: "one per repository; replaced on recompute"},
	{Name: "repo_contributors", Class: Scoped, Growth: GrowthSmall, Bound: "one per repository and period; replaced on recompute"},
	{Name: "hosting_settings", Class: Global, Why: "the operator's hosting settings", Growth: GrowthSmall, Bound: "one per setting name"},
	{Name: "notices", Class: Pending, Stage: "S2", Why: "recipient (a person)", Growth: GrowthGrows, Bound: NoBound + ": a person's notices are marked read and done but never removed", BoundKey: "created_at"},
	{Name: "notice_prefs", Class: Pending, Stage: "S2", Why: "person", Growth: GrowthSmall, Bound: "one per person and kind"},
	{Name: "notice_watch", Class: Pending, Stage: "S2", Why: "person", Growth: GrowthSmall, Bound: "one per person and watched scope"},
	{Name: "notice_people", Class: Pending, Stage: "S2", Why: "person", Growth: GrowthSmall, Bound: "one per person"},
	{Name: "mail_queue", Class: Pending, Stage: "S2", Why: "recipient (a person)", Growth: GrowthQueue, Bound: "PruneMail deletes sent and failed messages after the finished-mail retention", BoundKey: "created_at"},
	{Name: "signing_keys", Class: Pending, Stage: "S2", Why: "owner (a person); fingerprint is unique across the installation", Growth: GrowthSmall, Bound: "per person"},
	{Name: "signature_cache", Class: Pending, Stage: "S2", Why: "object name (a hash of the object's content)", Growth: GrowthGrows, Bound: NoBound + ": one row per verified object and nothing sweeps it", BoundKey: "checked_at"},
	{Name: "signing_installation", Class: Pending, Stage: "S2", Why: "the installation's own key", Growth: GrowthSmall, Bound: "a few keys per purpose"},
	{Name: "outside_flights", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: "deleted when the outside repository is disconnected", BoundKey: "created_at"},
	{Name: "outside_comments", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: NoBound + ": removed only when the project is detached from its outside host", BoundKey: "updated_at"},
	{Name: "lane_holders", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "one per lane"},
	{Name: "lane_waiting", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthQueue, Bound: "deleted when the Flight gets the lane or ends", BoundKey: "since"},
	{Name: "schedule_fires", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: "the newest 20 firings per schedule (PruneTriggers)", BoundKey: "fire_at"},
	{Name: "schedule_seen", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "one per schedule key"},
	{Name: "ai_usage", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthRollup, Bound: NoBound + ": one row per project, model and day, never rolled up or removed", BoundKey: "day"},
	{Name: "ai_explanations", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "artifacts", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": an artifact's bytes are bound by the per-project byte quota and its retention, but the row stays after it expires or is deleted", BoundKey: "created_at"},
	{Name: "artifact_files", Class: Pending, Stage: "S2", Why: "artifact", Growth: GrowthGrows, Bound: NoBound + ": file rows stay after their artifact ends", BoundKey: "artifact_id"},
	{Name: "artifact_usage", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "one counter per project"},
	{Name: "coverage_reports", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "coverage_files", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: "a project keeps at most 2,000,000 file rows by default: its oldest Flights are cut first (pruneCoverage); also removed with an unprotected Flight after the history retention", BoundKey: "run_id"},
	{Name: "test_reports", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "test_cases", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: "removed by age (tests.max_age_days, 180 days by default) and beyond the per-project limit (1,000,000 by default), whether or not its Flight is kept (pruneTestsByAge)", BoundKey: "run_id"},
	{Name: "findings", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: "the oldest rows of a project are removed beyond the findings limit (pruneProjectRows)", BoundKey: "run_number"},
	{Name: "finding_reports", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "finding_rules", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: "removed with the project's oldest findings (pruneProjectRows)", BoundKey: "run_number"},
	{Name: "sbom_reports", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "sbom_components", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: "the oldest rows of a project are removed beyond the limit (pruneProjectRows)", BoundKey: "run_number"},
	{Name: "images", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": one row per image build step, never removed with the Flight", BoundKey: "created_at"},
	{Name: "image_refs", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": image tags and digests per build, never removed with the Flight", BoundKey: "created_at"},
	{Name: "verifications", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "verify_baselines", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": one row per passed verification and nothing removes them (the reads keep only the newest few)", BoundKey: "created_at"},
	{Name: "deployments", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": deployment records are kept and never removed with the Flight", BoundKey: "opened_at"},
	{Name: "deployment_timeline", Class: Pending, Stage: "S2", Why: "deployment", Growth: GrowthGrows, Bound: NoBound + ": one row per phase change of a deployment, never removed", BoundKey: "at"},
	{Name: "deploy_queue", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthQueue, Bound: "deleted when the deploy step leaves the queue", BoundKey: "since"},
	{Name: "deploy_locks", Class: Pending, Stage: "S2", Why: "environment and project name", Growth: GrowthSmall, Bound: "one per application and environment"},
	{Name: "deploy_commands", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": every rollout command is kept, finished or not", BoundKey: "created_at"},
	{Name: "environment_state", Class: Pending, Stage: "S2", Why: "environment and project name", Growth: GrowthSmall, Bound: "one per application and environment"},
	{Name: "rollbacks", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": rollback records are kept and never removed", BoundKey: "run_id"},
	{Name: "rollback_reverts", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": one row per reverted deployment, never removed", BoundKey: "run_id"},
	{Name: "policy_evaluations", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "policy_waivers", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "one per granted waiver; expired ones stay"},
	{Name: "policy_waiver_events", Class: Pending, Stage: "S2", Why: "waiver", Growth: GrowthGrows, Bound: NoBound + ": waiver history is kept and never removed", BoundKey: "at"},

	// Pending S3: Git hosting, pull requests, Git connections.
	{Name: "repo_refs", Class: Scoped, Growth: GrowthGrows, Bound: "removed with the ref; a source converged into a hosted repository is refused above 100,000 refs", BoundKey: "repo_id"},
	{Name: "repo_packs", Class: Scoped, Growth: GrowthGrows, Bound: "retired packs are deleted after the grace period; live packs are not capped, one per push until maintenance merges them", BoundKey: "created_at"},
	{Name: "repo_generation", Class: Scoped, Growth: GrowthSmall, Bound: "one per hosted repository"},
	{Name: "repo_maintenance", Class: Scoped, Growth: GrowthSmall, Bound: "one lock row per hosted repository"},
	{Name: "repo_mirrors", Class: Scoped, Growth: GrowthSmall, Bound: "per repository"},
	{Name: "repo_pull_settings", Class: Scoped, Growth: GrowthSmall, Bound: "one per repository"},
	{Name: "repo_webhooks", Class: Scoped, Growth: GrowthSmall, Bound: "per repository"},
	{Name: "repo_hook_deliveries", Class: Scoped, Growth: GrowthQueue, Bound: "PruneRepoDeliveries keeps the newest deliveries per hook", BoundKey: "created_at"},
	{Name: "branch_rules", Class: Scoped, Growth: GrowthSmall, Bound: "one per rule"},
	{Name: "branch_writers", Class: Scoped, Growth: GrowthSmall, Bound: "one per grant"},
	{Name: "imported_issues", Class: Scoped, Growth: GrowthGrows, Bound: "replaced on re-import and removed with the repository", BoundKey: "repo_id"},
	{Name: "imported_comments", Class: Scoped, Growth: GrowthGrows, Bound: "at most 5,000 comments per imported item; removed with the repository", BoundKey: "repo_id"},
	{Name: "pull_requests", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": pull requests are removed only with their repository", BoundKey: "created_at"},
	{Name: "pull_counters", Class: Scoped, Growth: GrowthSmall, Bound: "one per repository"},
	{Name: "pull_comments", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": no cap on comments per pull request; removed only with the repository", BoundKey: "created_at"},
	{Name: "pull_people", Class: Scoped, Growth: GrowthGrows, Bound: "removed on request; removed with the repository", BoundKey: "pull_id"},
	{Name: "pull_reviews", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": reviews are removed only with the repository", BoundKey: "created_at"},
	{Name: "pull_revisions", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": one per force-push, removed only with the repository", BoundKey: "created_at"},
	{Name: "pull_runs", Class: Scoped, Growth: GrowthGrows, Bound: "removed when its Flight is removed (UnlinkPullRun) and with the repository", BoundKey: "created_at"},
	{Name: "owner_fork_settings", Class: Scoped, Growth: GrowthSmall, Bound: "one per owner"},

	// Pending S4: settings, variables, keys.
	{Name: "policy_sources", Class: Pending, Stage: "S4", Why: "name", Growth: GrowthSmall, Bound: "one per source"},
	{Name: "step_resource_defaults", Class: Pending, Stage: "S4", Why: "kind", Growth: GrowthSmall, Bound: "one per kind"},
	{Name: "step_resource_limits", Class: Pending, Stage: "S4", Why: "name", Growth: GrowthSmall, Bound: "one per name"},
	{Name: "target_observers", Class: Pending, Stage: "S4", Why: "target", Growth: GrowthSmall, Bound: "one lease row per target"},

	// Pending S5: Stations, caches, blobs.
	{Name: "artifact_blobs", Class: Pending, Stage: "S5", Why: "content hash shared across projects", Growth: GrowthGrows, Bound: "blobs nothing refers to are removed by the artifact sweep; bytes counted against the project quota", BoundKey: "created_at"},
	{Name: "blob_uploads", Class: Pending, Stage: "S5", Why: "key", Growth: GrowthQueue, Bound: "abandoned uploads are purged", BoundKey: "updated_at"},
	{Name: "blob_parts", Class: Pending, Stage: "S5", Why: "upload", Growth: GrowthGrows, Bound: "removed with their upload or object", BoundKey: "upload_id"},
	{Name: "blob_chunks", Class: Pending, Stage: "S5", Why: "upload", Growth: GrowthGrows, Bound: "removed with their upload or object", BoundKey: "upload_id"},
	{Name: "blob_objects", Class: Pending, Stage: "S5", Why: "key", Growth: GrowthGrows, Bound: "deleted with the stored object", BoundKey: "created_at"},

	// Pending S6: audit, notifications, webhooks.
	{Name: "audit", Class: Pending, Stage: "S6", Why: "username; installation-wide sequence", Growth: GrowthGrows, Bound: "audit.days (400 by default) removes chained entries older than it (AuditPrune); off on an upgraded installation until pruning is turned on", BoundKey: "at"},
	{Name: "notifications", Class: Pending, Stage: "S6", Why: "project name", Growth: GrowthGrows, Bound: NoBound + ": sent and failed notifications are never removed", BoundKey: "created_at"},
	{Name: "notify_state", Class: Pending, Stage: "S6", Why: "name", Growth: GrowthSmall, Bound: "a few named counters"},
	{Name: "webhook_deliveries", Class: Pending, Stage: "S6", Why: "project name", Growth: GrowthQueue, Bound: "PruneTriggers removes deliveries older than 7 days", BoundKey: "at"},

	// Pending: tables added by the features merged since the registry was made (work tracking, organizing,
	// the Depot, toggles, events, releases, Standing orders, the software graph, configuration as code, fleets).
	// Each names the stage that gives it a Base; none may be added after this release.
	{Name: "cac_reports", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "event_cursors", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "one cursor per project; written by the trigger loop"},
	{Name: "event_decisions", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: "removed with event_log rows by pruneEvents and the 30-day sweep", BoundKey: "at"},
	{Name: "event_dedupe", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthQueue, Bound: "removed after the dedupe memory of 7 days", BoundKey: "at"},
	{Name: "event_log", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: "the newest 5,000 verified and 200 unverified events per project; anything older than 30 days not behind a Flight is removed", BoundKey: "at"},
	{Name: "event_sources", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "one per source"},
	{Name: "event_source_health", Class: Pending, Stage: "S2", Why: "event source", Growth: GrowthSmall, Bound: "one per source"},
	{Name: "event_windows", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthQueue, Bound: "deleted when the window fires or the source is removed", BoundKey: "due_at"},
	{Name: "fleet_hosts", Class: Pending, Stage: "S4", Why: "Environment name", Growth: GrowthSmall, Bound: "per environment"},
	{Name: "graph_edges", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": edges that end are closed (valid_to) and never removed; only a full rebuild clears them", BoundKey: "valid_from"},
	{Name: "graph_nodes", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": removed nodes are marked (removed_at) and never deleted", BoundKey: "last_seen"},
	{Name: "graph_overrides", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one per override made by a person"},
	{Name: "graph_runs", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": one row per graph refresh, never removed", BoundKey: "at"},
	{Name: "org_activity", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: "at most 400 entries per person and the retention days (RecordActivity trims on every write)", BoundKey: "at"},
	{Name: "org_folder_items", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one per filed item"},
	{Name: "org_folders", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one per folder"},
	{Name: "org_labels", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "at most 50 per item"},
	{Name: "org_layouts", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one per scope and page"},
	{Name: "org_user_layouts", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one per person and page"},
	{Name: "pull_queue", Class: Scoped, Growth: GrowthQueue, Bound: "merge queue entries are removed when merged or dequeued", BoundKey: "queued_at"},
	{Name: "pull_viewed", Class: Scoped, Growth: GrowthGrows, Bound: NoBound + ": removed only when a person clears the mark or the Repository is removed", BoundKey: "viewed_at"},
	{Name: "registry_blobs", Class: Pending, Stage: "S5", Why: "project", Growth: GrowthGrows, Bound: "the registry collection deletes unreferenced blobs after the grace period", BoundKey: "touched_at"},
	{Name: "registry_gc_state", Class: Pending, Stage: "S5", Why: "project", Growth: GrowthSmall, Bound: "one row for the collection lease"},
	{Name: "registry_manifest_refs", Class: Pending, Stage: "S5", Why: "project", Growth: GrowthGrows, Bound: NoBound + ": refs of manifests that stay until an opt-in retention policy removes them", BoundKey: "manifest"},
	{Name: "registry_manifests", Class: Pending, Stage: "S5", Why: "project", Growth: GrowthGrows, Bound: NoBound + ": tags are capped (500 per repository by default) but untagged manifests stay until an opt-in retention policy removes them", BoundKey: "created_at"},
	{Name: "registry_policies", Class: Pending, Stage: "S5", Why: "project", Growth: GrowthSmall, Bound: "one per scope"},
	{Name: "registry_repo_blobs", Class: Pending, Stage: "S5", Why: "project", Growth: GrowthGrows, Bound: "unlinked by the collection when no manifest holds the blob", BoundKey: "linked_at"},
	{Name: "registry_repositories", Class: Pending, Stage: "S5", Why: "project", Growth: GrowthSmall, Bound: "capped at 500 per project by default (MaxRepositoriesPerProject)"},
	{Name: "registry_tags", Class: Pending, Stage: "S5", Why: "project", Growth: GrowthGrows, Bound: "at most 500 tags per repository by default (MaxTagsPerRepository)", BoundKey: "updated_at"},
	{Name: "registry_upload_chunks", Class: Pending, Stage: "S5", Why: "project", Growth: GrowthQueue, Bound: "removed with their upload when it finishes or expires", BoundKey: "upload_id"},
	{Name: "registry_uploads", Class: Pending, Stage: "S5", Why: "project", Growth: GrowthQueue, Bound: "expired uploads are removed (expireUploads)", BoundKey: "updated_at"},
	{Name: "release_assets", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: NoBound + ": one row per release asset; removed only with its release", BoundKey: "added_at"},
	{Name: "release_clearances", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: NoBound + ": approvals of a release are evidence and never removed", BoundKey: "at"},
	{Name: "release_formation_members", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "per formation"},
	{Name: "release_formations", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "per Repository"},
	{Name: "release_freezes", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "per Organization"},
	{Name: "release_gates", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "one per project and airfield"},
	{Name: "release_promotions", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: NoBound + ": promotion records are kept and never removed", BoundKey: "requested_at"},
	{Name: "releases", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: NoBound + ": one row per release, written by release steps; removed only with the Repository", BoundKey: "created_at"},
	{Name: "release_settings", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "one per project"},
	{Name: "run_trigger_allow", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "one per pair of projects"},
	{Name: "run_triggers", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "per project"},
	{Name: "standing_decisions", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": one row per decided finding, including bulk decisions by path; nothing deletes", BoundKey: "decided_at"},
	{Name: "standing_history", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthRollup, Bound: NoBound + ": one row per project and day, never rolled up or removed", BoundKey: "day"},
	{Name: "standing_settings", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one per level and scope"},
	{Name: "standing_tracked", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": a fixed finding only gets status fixed; nothing deletes", BoundKey: "last_at"},
	{Name: "standing_verdicts", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": removed with its Flight after the history retention (90 days by default), but a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, registers a manifest, saves infrastructure state or proposes work is kept forever (store.protectedBy), and deployments and images are never removed", BoundKey: "run_id"},
	{Name: "test_flake_digests", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "unused; no code writes to it"},
	{Name: "test_stats", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthRollup, Bound: "statistics of tests not seen within tests.max_age_days are removed (pruneTestsByAge); a setting of 0 means the 180-day default", BoundKey: "last_at"},
	{Name: "tf_locks", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthQueue, Bound: "removed at unlock; expired locks are taken over", BoundKey: "created_at"},
	{Name: "tf_state_versions", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthGrows, Bound: "the newest 50 versions per workspace are kept (tfstate.KeepVersions), older ones deleted at each write", BoundKey: "created_at"},
	{Name: "tf_workspaces", Class: Pending, Stage: "S2", Why: "project name", Growth: GrowthSmall, Bound: "per project"},
	{Name: "toggle_changes", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": append-only history, never removed", BoundKey: "at"},
	{Name: "toggle_envs", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one per toggle and environment"},
	{Name: "toggle_evals", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthRollup, Bound: NoBound + ": one row per toggle, environment, day, variation and reason; never removed", BoundKey: "day"},
	{Name: "toggle_keys", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one per issued key"},
	{Name: "toggle_revs", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one row per Organization"},
	{Name: "toggles", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one per toggle"},
	{Name: "toggle_safeguards", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one per scope and environment"},
	{Name: "toggle_schedules", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "per toggle; finished ones stay"},
	{Name: "toggle_segments", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one per segment"},
	{Name: "work_agent_changes", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": one row per agent merge outcome, never removed", BoundKey: "at"},
	{Name: "work_agent_log", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": one row per agent action, never removed", BoundKey: "at"},
	{Name: "work_agent_reviews", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": one row per agent review, never removed", BoundKey: "at"},
	{Name: "work_agents", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one per agent; removed with it"},
	{Name: "work_attachments", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": attachments are removed only with their item, and items are never removed", BoundKey: "at"},
	{Name: "work_autonomy_state", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthSmall, Bound: "one row per scope"},
	{Name: "work_claims", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthQueue, Bound: "SweepLeases deletes expired claims (leases last at most 4 hours), but only while a sweep runs", BoundKey: "lease_until"},
	{Name: "work_events", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": the history of every item, never removed", BoundKey: "at"},
	{Name: "work_inbox", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": read and unread entries are never removed", BoundKey: "at"},
	{Name: "work_milestones", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": milestones are never removed", BoundKey: "created_at"},
	{Name: "work_proposals", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": resolved and dismissed proposals are kept and never removed", BoundKey: "last_seen"},
	{Name: "work_review_samples", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": one row per sampled review, never removed", BoundKey: "flagged_at"},
	{Name: "work_sprint_items", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: "removed when the item leaves the sprint", BoundKey: "sprint_id"},
	{Name: "work_sprints", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": sprints are never removed", BoundKey: "created_at"},
	{Name: "work_usage", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: NoBound + ": one row per agent spend entry, never removed", BoundKey: "at"},
	{Name: "work_views", Class: Pending, Stage: "S4", Why: "project name or scope", Growth: GrowthGrows, Bound: "removed by their owner; no cap", BoundKey: "created_at"},
	{Name: "inspect_requests", Class: Pending, Stage: "S2", Why: "run", Growth: GrowthQueue, Bound: "finished requests are purged after a day, but only when the next request is taken (purgeInspect), so they stay if no runner asks", BoundKey: "created_at"},
	{Name: "inspect_chunks", Class: Pending, Stage: "S2", Why: "request", Growth: GrowthQueue, Bound: "purged with their request after a day, but only when the next request is taken", BoundKey: "created_at"},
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

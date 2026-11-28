package parity

// The rows of run history: searching, the archive of pruned runs, kept runs, log search, the retention policy, and the
// audit trail's export and check (docs/guide/history.md).

func init() {
	const tf = "not needed by terraform"
	rows = append(rows,
		Row{Route: "GET /api/v1/archive", MCP: "search_runs", CLI: "history archive list", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/archive/{id}", MCP: "get_archived_run", CLI: "history archive show", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/archive/{id}/logs", MCP: "get_archived_run", CLI: "history archive logs", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/archive/{id}/bundle", CLI: "history archive fetch", Terraform: tf, Status: Exempt,
			Reason: "the bundle is a large compressed file for download; an agent reads an archived run and its logs through get_archived_run"},
		Row{Route: "PUT /api/v1/runs/{id}/keep", MCP: "keep_run", CLI: "history keep", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/log-search", MCP: "search_logs", CLI: "history search-logs", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/history/preview", MCP: "preview_history_prune", CLI: "history preview", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/history/policy", MCP: "get_history_policy", CLI: "history policy get", Terraform: "the history section of launchway_installation", Status: Equal},
		Row{Route: "PUT /api/v1/history/policy", MCP: "set_history_policy", CLI: "history policy set", Terraform: "the history section of launchway_installation", Status: Equal},
		Row{Route: "GET /api/v1/audit/export", CLI: "audit export", Terraform: tf, Status: Exempt,
			Reason: "the export is the whole audit trail as a stream for a file or a log system; the audit list is read a page at a time"},
		Row{Route: "GET /api/v1/audit/verify", MCP: "verify_audit", CLI: "audit verify", Terraform: tf, Status: Equal},
	)
}

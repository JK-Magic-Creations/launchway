package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// The statements of run history (schema 72): how long finished runs are kept, which runs are never pruned, the index of
// the runs that were moved to a bundle in the blob store, and the removal of a run's rows in bounded steps. Like
// parity.go's they run on the connection the caller hands in.

// ---- the policy ----

// HistoryPolicyRow is one row of history_policy: the installation's (Project "") or a Flight's.
type HistoryPolicyRow struct {
	Project   string
	RunDays   int
	Archive   string // "", "on" or "off"
	AuditDays int
	// Pruning is false while nothing is to be removed: an installation that had Sorties or audit entries when history
	// came starts so, until an administrator turns it on.
	Pruning   bool
	UpdatedAt int64
	UpdatedBy string
}

// HistoryPolicies returns every row, the installation's first.
func HistoryPolicies(ctx context.Context, q CtxQueryer) ([]HistoryPolicyRow, error) {
	rows, err := q.Query(ctx, `SELECT project, run_days, archive, audit_days, pruning, updated_at, updated_by FROM history_policy ORDER BY project`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HistoryPolicyRow
	for rows.Next() {
		var r HistoryPolicyRow
		var pruning int
		if err := rows.Scan(&r.Project, &r.RunDays, &r.Archive, &r.AuditDays, &pruning, &r.UpdatedAt, &r.UpdatedBy); err != nil {
			return nil, err
		}
		r.Pruning = pruning != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// HistoryPolicyPut writes the row of a Flight (or the installation), replacing the earlier one.
func HistoryPolicyPut(ctx context.Context, x CtxExecer, r HistoryPolicyRow) error {
	pruning := 0
	if r.Pruning {
		pruning = 1
	}
	_, err := x.Exec(ctx, `INSERT INTO history_policy(project, run_days, archive, audit_days, pruning, updated_at, updated_by) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(project) DO UPDATE SET run_days = excluded.run_days, archive = excluded.archive, audit_days = excluded.audit_days,
		pruning = excluded.pruning, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		r.Project, r.RunDays, r.Archive, r.AuditDays, pruning, r.UpdatedAt, r.UpdatedBy)
	return err
}

// HistoryPolicyDelete removes a Flight's override.
func HistoryPolicyDelete(ctx context.Context, x CtxExecer, project string) error {
	_, err := x.Exec(ctx, `DELETE FROM history_policy WHERE project = ?`, project)
	return err
}

// ---- kept runs ----

// SetRunKept pins or unpins a run, and says whether the run exists.
func SetRunKept(ctx context.Context, x CtxExecer, runID string, kept bool) (bool, error) {
	v := 0
	if kept {
		v = 1
	}
	res, err := x.Exec(ctx, `UPDATE runs SET kept = ? WHERE id = ?`, v, runID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RunKept says whether a run is pinned.
func RunKept(ctx context.Context, q CtxDB, runID string) (bool, error) {
	var v int
	err := q.QueryRow(ctx, `SELECT kept FROM runs WHERE id = ?`, runID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v != 0, err
}

// ---- which runs are due ----

// PruneParams says which runs are due for removal.
type PruneParams struct {
	Now         int64 // Unix ms
	DefaultDays int   // the installation's retention of runs
}

// PruneCandidate is a run that is past its retention.
type PruneCandidate struct {
	ID        string
	Project   string
	CreatedAt int64
}

const dayMS = int64(24 * 3600 * 1000)

// StaleClaimMS is how long a removal that began may be silent before another pass takes the run over.
const StaleClaimMS = int64(10 * 60 * 1000)

// dueWhere is the condition of a finished run past its Flight's retention that is not pinned, not looked at lately and
// not being removed by a pass that is still going. Its arguments are the installation's days, now, the default cutoff,
// now again (for prune_after) and the oldest claim that still counts.
const dueWhere = ` FROM runs r LEFT JOIN history_policy hp ON hp.project = r.project
	WHERE r.status IN ('succeeded','failed','canceled') AND r.kept = 0
	AND r.created_at < CASE WHEN hp.run_days > ? THEN ? - hp.run_days * CAST(86400000 AS BIGINT) ELSE ? END
	AND r.prune_after <= ? AND r.pruning_at < ?`

func dueArgs(p PruneParams) []any {
	return []any{p.DefaultDays, p.Now, p.Now - int64(p.DefaultDays)*dayMS, p.Now, p.Now - StaleClaimMS}
}

// DueRuns returns the oldest finished runs that are past their Flight's retention, at most limit of them. Whether each
// is protected is a separate question (Protected), asked of one run at a time.
func DueRuns(ctx context.Context, q CtxQueryer, p PruneParams, limit int) ([]PruneCandidate, error) {
	rows, err := q.Query(ctx, `SELECT r.id, r.project, r.created_at`+dueWhere+` ORDER BY r.created_at, r.id LIMIT ?`, append(dueArgs(p), limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PruneCandidate
	for rows.Next() {
		var c PruneCandidate
		if err := rows.Scan(&c.ID, &c.Project, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DueSummary counts the runs past their retention that are not protected, and says when the oldest was created. It
// looks at no more than max of them.
func DueSummary(ctx context.Context, q CtxDB, p PruneParams, auditCutoff int64, archiving bool, max int) (n int, oldest int64, err error) {
	rows, err := q.Query(ctx, `SELECT r.id, r.created_at`+dueWhere+` ORDER BY r.created_at, r.id LIMIT ?`, append(dueArgs(p), max)...)
	if err != nil {
		return 0, 0, err
	}
	type c struct {
		id string
		at int64
	}
	var list []c
	for rows.Next() {
		var x c
		if err := rows.Scan(&x.id, &x.at); err != nil {
			rows.Close()
			return 0, 0, err
		}
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	for _, x := range list {
		prot, err := Protected(ctx, q, x.id, x.at, auditCutoff, archiving)
		if err != nil {
			return 0, 0, err
		}
		if !prot {
			if n == 0 {
				oldest = x.at
			}
			n++
		}
	}
	return n, oldest, nil
}

// protectedBy are the tables whose rows refer to a run and keep it: what was deployed, released, rolled back to,
// kept as an artifact, pushed as an image, applied as infrastructure state, or proposed as work.
var protectedBy = []string{
	"SELECT 1 FROM deployments x WHERE x.run_id = ?",
	"SELECT 1 FROM releases x WHERE x.run_id = ?",
	"SELECT 1 FROM release_promotions x WHERE x.run_id = ?",
	"SELECT 1 FROM rollbacks x WHERE x.run_id = ?",
	"SELECT 1 FROM rollbacks x WHERE x.to_run_id = ?",
	"SELECT 1 FROM artifacts x WHERE x.run_id = ? AND x.status IN ('uploading','kept')",
	"SELECT 1 FROM images x WHERE x.run_id = ?",
	"SELECT 1 FROM registry_manifests x WHERE x.run_id = ?",
	"SELECT 1 FROM tf_state_versions x WHERE x.run_id = ?",
	"SELECT 1 FROM work_proposals x WHERE x.run_id = ?",
}

// Protected says whether a run must stay: something refers to it (see protectedBy), or the audit trail has entries
// about it that outlive it and it is not archived.
func Protected(ctx context.Context, q CtxDB, runID string, createdAt, auditCutoff int64, archiving bool) (bool, error) {
	for _, s := range protectedBy {
		var one int
		err := q.QueryRow(ctx, s+` LIMIT 1`, runID).Scan(&one)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
	}
	if archiving || createdAt < auditCutoff {
		return false, nil
	}
	var one int
	err := q.QueryRow(ctx, `SELECT 1 FROM audit a WHERE a.target = ? OR (a.target >= ? AND a.target < ?) LIMIT 1`, runID, runID+"/", runID+"0").Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// LookAgainAt makes the pruning leave a run alone until the given time (Unix ms).
func LookAgainAt(ctx context.Context, x CtxExecer, runID string, at int64) error {
	_, err := x.Exec(ctx, `UPDATE runs SET prune_after = ? WHERE id = ?`, at, runID)
	return err
}

// ClaimRun marks a run as being removed by this pass, and says whether it got it: not if it is pinned, or another pass
// holds it and has not been silent for StaleClaimMS.
func ClaimRun(ctx context.Context, x CtxExecer, runID string, now int64) (bool, error) {
	res, err := x.Exec(ctx, `UPDATE runs SET pruning_at = ? WHERE id = ? AND kept = 0 AND pruning_at < ?`, now, runID, now-StaleClaimMS)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RenewClaim keeps a claim fresh while a long removal goes on.
func RenewClaim(ctx context.Context, x CtxExecer, runID string, now int64) error {
	_, err := x.Exec(ctx, `UPDATE runs SET pruning_at = ? WHERE id = ? AND pruning_at > 0`, now, runID)
	return err
}

// ReleaseRun clears the mark of a run whose removal was stopped (it was pinned).
func ReleaseRun(ctx context.Context, x CtxExecer, runID string) error {
	_, err := x.Exec(ctx, `UPDATE runs SET pruning_at = 0 WHERE id = ?`, runID)
	return err
}

// ---- removing a run ----

// PruneChunk removes up to limit rows of one of the big per-run tables (logs, events or test_cases) of a run and says
// how many it removed.
func PruneChunk(ctx context.Context, x CtxExecer, table, runID string, limit int) (int64, error) {
	var q string
	switch table {
	case "logs":
		q = `DELETE FROM logs WHERE (run_id, step_id, attempt, seq) IN (SELECT run_id, step_id, attempt, seq FROM logs WHERE run_id = ? LIMIT ?)`
	case "events":
		q = `DELETE FROM events WHERE seq IN (SELECT seq FROM events WHERE run_id = ? LIMIT ?)`
	case "test_cases":
		q = `DELETE FROM test_cases WHERE id IN (SELECT id FROM test_cases WHERE run_id = ? LIMIT ?)`
	default:
		return 0, errors.New("history: not a table that is removed in chunks: " + table)
	}
	res, err := x.Exec(ctx, q, runID, limit)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// smallRunTables are the tables a run's removal clears in one statement each: they hold a few rows for a run.
var smallRunTables = []string{"ai_explanations", "cac_reports", "coverage_files", "coverage_reports", "custom_step_uses",
	"finding_reports", "findings", "policy_evaluations", "standing_verdicts", "run_variables", "sbom_components", "sbom_reports", "step_inputs",
	"step_usage", "step_waits", "test_reports", "verifications", "steps"}

// PruneRunRows removes the small tables (the links from pull requests to a Flight are removed per Organization, by Pulls.UnlinkPullRun)' rows of a run and then the run itself, in the caller's transaction.
func PruneRunRows(ctx context.Context, x CtxExecer, runID string) error {
	for _, t := range smallRunTables {
		if _, err := x.Exec(ctx, `DELETE FROM `+t+` WHERE run_id = ?`, runID); err != nil {
			return errors.New("removing " + t + " of a run: " + err.Error())
		}
	}
	_, err := x.Exec(ctx, `DELETE FROM runs WHERE id = ? AND kept = 0`, runID)
	return err
}

// ---- what a bundle holds ----

// BundleLog is one log line.
type BundleLog struct {
	Step    string `json:"step"`
	Attempt int    `json:"attempt"`
	Seq     int64  `json:"seq"`
	At      int64  `json:"at"`
	Stream  string `json:"stream"`
	Text    string `json:"text"`
}

// EachRunLog calls fn with each log line of a run in order, reading them as a stream.
func EachRunLog(ctx context.Context, q CtxQueryer, runID string, fn func(BundleLog) error) error {
	rows, err := q.Query(ctx, `SELECT step_id, attempt, seq, at, stream, text FROM logs WHERE run_id = ? ORDER BY step_id, attempt, seq`, runID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var l BundleLog
		if err := rows.Scan(&l.Step, &l.Attempt, &l.Seq, &l.At, &l.Stream, &l.Text); err != nil {
			return err
		}
		if err := fn(l); err != nil {
			return err
		}
	}
	return rows.Err()
}

// BundleTestReport is the summary of one step attempt's test results.
type BundleTestReport struct {
	Step       string `json:"step"`
	Attempt    int    `json:"attempt"`
	Total      int    `json:"total"`
	Passed     int    `json:"passed"`
	Failed     int    `json:"failed"`
	Errored    int    `json:"errored"`
	Skipped    int    `json:"skipped"`
	Flaky      int    `json:"flaky"`
	DurationMS int64  `json:"duration_ms"`
}

// RunTestReports returns the test summaries of a run.
func RunTestReports(ctx context.Context, q CtxQueryer, runID string) ([]BundleTestReport, error) {
	rows, err := q.Query(ctx, `SELECT step_id, attempt, total, passed, failed, errored, skipped, flaky, duration_ms FROM test_reports
		WHERE run_id = ? ORDER BY step_id, attempt`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BundleTestReport{}
	for rows.Next() {
		var r BundleTestReport
		if err := rows.Scan(&r.Step, &r.Attempt, &r.Total, &r.Passed, &r.Failed, &r.Errored, &r.Skipped, &r.Flaky, &r.DurationMS); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// BundleDecision is what was decided about an event that made (or did not make) a run.
type BundleDecision struct {
	EventID string `json:"event_id"`
	At      int64  `json:"at"`
	Trigger string `json:"trigger"`
	Result  string `json:"decision"`
	Reason  string `json:"reason"`
}

// RunDecisions returns the decisions recorded for the run of a Flight with this number.
func RunDecisions(ctx context.Context, q CtxQueryer, project string, number int) ([]BundleDecision, error) {
	rows, err := q.Query(ctx, `SELECT event_id, at, trigger_name, decision, reason FROM event_decisions
		WHERE project = ? AND run_number = ? ORDER BY id`, project, number)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BundleDecision{}
	for rows.Next() {
		var d BundleDecision
		if err := rows.Scan(&d.EventID, &d.At, &d.Trigger, &d.Result, &d.Reason); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ---- the index of archived runs ----

// ArchiveRow is the searchable index entry of a run that was written to a bundle.
type ArchiveRow struct {
	RunID        string `json:"run_id"`
	Project      string `json:"project"`
	Number       int    `json:"number"`
	PipelineFile string `json:"pipeline_file,omitempty"`
	Branch       string `json:"branch,omitempty"`
	Tag          string `json:"tag,omitempty"`
	SHA          string `json:"sha,omitempty"`
	Actor        string `json:"actor,omitempty"`
	Event        string `json:"event,omitempty"`
	Status       string `json:"status"`
	CreatedAt    int64  `json:"created_at"`
	StartedAt    int64  `json:"started_at"`
	FinishedAt   int64  `json:"finished_at"`
	BundleKey    string `json:"bundle_key"`
	BundleDigest string `json:"bundle_digest"`
	BundleBytes  int64  `json:"bundle_bytes"`
	// BundleIndex is the JSON list of the bundle's members: where each step attempt's log lines are in the object.
	BundleIndex string `json:"-"`
	ArchivedAt  int64  `json:"archived_at"`
}

const archiveCols = `run_id, project, number, pipeline_file, branch, tag, sha, actor, event, status, created_at, started_at, finished_at,
	bundle_key, bundle_digest, bundle_bytes, bundle_index, archived_at`

func scanArchive(sc interface{ Scan(...any) error }) (ArchiveRow, error) {
	var r ArchiveRow
	err := sc.Scan(&r.RunID, &r.Project, &r.Number, &r.PipelineFile, &r.Branch, &r.Tag, &r.SHA, &r.Actor, &r.Event, &r.Status,
		&r.CreatedAt, &r.StartedAt, &r.FinishedAt, &r.BundleKey, &r.BundleDigest, &r.BundleBytes, &r.BundleIndex, &r.ArchivedAt)
	return r, err
}

// ArchivePut records a run's bundle, replacing an earlier record of the same run.
func ArchivePut(ctx context.Context, x CtxExecer, r ArchiveRow) error {
	_, err := x.Exec(ctx, `INSERT INTO run_archive(`+archiveCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(run_id) DO NOTHING`,
		r.RunID, r.Project, r.Number, r.PipelineFile, r.Branch, r.Tag, r.SHA, r.Actor, r.Event, r.Status, r.CreatedAt, r.StartedAt,
		r.FinishedAt, r.BundleKey, r.BundleDigest, r.BundleBytes, r.BundleIndex, r.ArchivedAt)
	return err
}

// ArchiveGet returns the index entry of a run.
func ArchiveGet(ctx context.Context, q CtxDB, runID string) (ArchiveRow, bool, error) {
	r, err := scanArchive(q.QueryRow(ctx, `SELECT `+archiveCols+` FROM run_archive WHERE run_id = ?`, runID))
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}

// ArchiveFilter narrows a search of the archive. Zero values match everything.
type ArchiveFilter struct {
	Project, Status, Branch, Tag, PipelineFile, Actor string
	Commit                                            string // a prefix
	From, To                                          int64  // created_at in [From, To)
	OnlyProjects                                      []string
	BeforeAt                                          int64 // the next page: after the run created at this time with this ID
	BeforeID                                          string
	Limit                                             int
}

// ArchiveSearch returns archived runs, newest first.
func ArchiveSearch(ctx context.Context, q CtxQueryer, f ArchiveFilter) ([]ArchiveRow, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}
	var where []string
	var args []any
	file := f.PipelineFile
	if file == "default" {
		file = "" // the default pipeline file is stored as empty
	}
	for _, c := range []struct {
		cond string
		val  any
		set  bool
	}{
		{"project = ?", f.Project, f.Project != ""}, {"status = ?", f.Status, f.Status != ""}, {"branch = ?", f.Branch, f.Branch != ""},
		{"tag = ?", f.Tag, f.Tag != ""}, {"pipeline_file = ?", file, f.PipelineFile != ""}, {"actor = ?", f.Actor, f.Actor != ""},
		{"created_at >= ?", f.From, f.From > 0}, {"created_at < ?", f.To, f.To > 0},
	} {
		if c.set {
			where, args = append(where, c.cond), append(args, c.val)
		}
	}
	if f.Commit != "" {
		lo, hi := CommitRange(f.Commit)
		where = append(where, "sha >= ? AND sha < ? AND sha LIKE ? ESCAPE '\\'")
		args = append(args, lo, hi, likePrefix(f.Commit))
	}
	if f.OnlyProjects != nil {
		if len(f.OnlyProjects) == 0 {
			return []ArchiveRow{}, nil
		}
		marks := make([]string, len(f.OnlyProjects))
		for i, p := range f.OnlyProjects {
			marks[i] = "?"
			args = append(args, p)
		}
		where = append(where, "project IN ("+strings.Join(marks, ",")+")")
	}
	if f.BeforeID != "" {
		where = append(where, "(created_at < ? OR (created_at = ? AND run_id < ?))")
		args = append(args, f.BeforeAt, f.BeforeAt, f.BeforeID)
	}
	query := `SELECT ` + archiveCols + ` FROM run_archive`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	rows, err := q.Query(ctx, query+` ORDER BY created_at DESC, run_id DESC LIMIT ?`, append(args, f.Limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ArchiveRow{}
	for rows.Next() {
		r, err := scanArchive(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func likeText(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.ToLower(s))
}

func likePrefix(s string) string { return likeText(s) + "%" }

// RunAuditTargets returns the audit entries about a run (its ID as target, or the ID, a slash and a step), oldest first.
func RunAuditEntries(ctx context.Context, q CtxQueryer, runID string) ([]AuditRow, error) {
	rows, err := q.Query(ctx, `SELECT `+auditCols+` FROM audit WHERE target = ? OR (target >= ? AND target < ?) ORDER BY id`,
		runID, runID+"/", runID+"0")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditRow{}
	for rows.Next() {
		r, err := scanAudit(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SearchRunLogs calls fn with the lines of a run's logs that contain search (ignoring case), in order, at most limit of
// them.
func SearchRunLogs(ctx context.Context, q CtxQueryer, runID, search string, limit int, fn func(BundleLog) error) error {
	rows, err := q.Query(ctx, `SELECT step_id, attempt, seq, at, stream, text FROM logs WHERE run_id = ? AND LOWER(text) LIKE ? ESCAPE '\'
		ORDER BY step_id, attempt, seq LIMIT ?`, runID, "%"+likeText(search)+"%", limit)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var l BundleLog
		if err := rows.Scan(&l.Step, &l.Attempt, &l.Seq, &l.At, &l.Stream, &l.Text); err != nil {
			return err
		}
		if err := fn(l); err != nil {
			return err
		}
	}
	return rows.Err()
}

// CommitRange bounds the commits that begin with prefix (hexadecimal, so 'g' is above every continuation): a range an
// index on sha serves, where a LIKE would not on PostgreSQL with a locale. The LIKE is kept beside it, to be exact.
func CommitRange(prefix string) (lo, hi string) {
	lo = strings.ToLower(prefix)
	return lo, lo + "g"
}

// AuditDue counts the chained audit entries written before cutoff and says when the oldest was written.
func AuditDue(ctx context.Context, q CtxDB, cutoff int64) (n, oldest int64, err error) {
	var min sql.NullInt64
	err = q.QueryRow(ctx, `SELECT COUNT(*), MIN(at) FROM audit WHERE seq > 0 AND at < ?`, cutoff).Scan(&n, &min)
	return n, min.Int64, err
}

// TryLeader takes the session lock with this key on a connection, without waiting, and says whether it got it: of
// several servers on one PostgreSQL database, the one that does is the one that does a pass of housekeeping.
func TryLeader(ctx context.Context, c *sql.Conn, key int64) (bool, error) {
	var got bool
	err := c.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&got)
	return got, err
}

// ReleaseLeader gives the lock back.
func ReleaseLeader(ctx context.Context, c *sql.Conn, key int64) error {
	_, err := c.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, key)
	return err
}

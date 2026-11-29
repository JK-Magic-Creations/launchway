package store

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// The commit each step of a pipeline is known good at (path_bases, schema 92): one row for each Organization, project,
// branch, pipeline file and step, saying the newest commit the step covers (it passed there, or was correctly found not
// needed there), where it last actually passed, a fingerprint of the step's definition, and the order of the Flight that
// wrote it. The step id "" is the pipeline as a whole. A path rule compares a push with this commit instead of with the
// push before it.
//
// This file is storage only: what a row means, and when one is written, is the caller's. A row that is late or missing is
// always safe for a caller (it only makes more run), so nothing here is strict about it; what must hold is that a row
// never claims more than was written for the Organization that owns it, and never moves to a lower Flight order.
//
// Every method acts for the Organization of the Scope its PathBasesTx was made with, and every statement is bounded: a read
// by a hard row limit, a write by at most PathBasesMaxRows rows in one statement, a sweep by at most PathBasesSweepMax rows.

const (
	// PathBasesMaxRows is the most rows one Advance writes: the most steps a pipeline may have after its loops are expanded
	// (500), and the pipeline as a whole. It is not a limit on what a pipeline file holds: rows of steps that were renamed
	// or whose loop values changed stay until the sweep removes them.
	PathBasesMaxRows = 501
	// PathBasesMaxFiles is the most pipeline files one Read asks for.
	PathBasesMaxFiles = 50
	// PathBasesSweepMax is the most rows one Sweep deletes.
	PathBasesSweepMax = 500
	// PathBasesMaxKeyBytes is the longest key a row may have: project, branch, pipeline file and step id together, in
	// bytes. PostgreSQL refuses an index entry above about 2700 bytes, and one such row would fail a whole Advance
	// statement, so a longer key is never stored.
	PathBasesMaxKeyBytes = 2000
)

// The ceilings the methods hold to. They are variables only so that a test in this package can lower them; nothing else
// changes them.
var (
	pathBasesReadCeiling  = PathBasesMaxRows * PathBasesMaxFiles
	pathBasesSweepCeiling = PathBasesSweepMax
)

// PathBase is one row.
type PathBase struct {
	Project, Branch, PipelineFile, StepID string
	CoveredSHA, CoveredRun                string
	CoveredNumber                         int
	PassedSHA, PassedRun                  string
	PassedNumber                          int
	Fingerprint                           string
	FlightOrder                           int
	UpdatedAt                             int64 // Unix milliseconds
}

const pathBaseCols = `project, branch, pipeline_file, step_id, covered_sha, covered_run, covered_number, passed_sha, passed_run, passed_number, fingerprint, flight_order, updated_at`

// PathBasesTx is the path bases of one Organization on one transaction.
type PathBasesTx struct{ q *Q }

// PathBases runs fn on the Organization's path bases in a transaction of its own (a write holds the write lock on SQLite).
func (e *Env) PathBases(sc Scope, write bool, fn func(*PathBasesTx) error) error {
	return e.Do(sc, write, func(q *Q) error { return fn(&PathBasesTx{q}) })
}

// PathBasesIn is the path bases of the Organization a transaction is bound to (see Env.Bind).
func (e *Env) PathBasesIn(tx *ScopedTx) *PathBasesTx { return &PathBasesTx{e.In(tx)} }

// Read is the rows of one project and branch in the given pipeline files, in key order (file, then step), at most limit of
// them (and never more than PathBasesMaxRows for each of PathBasesMaxFiles files). The limit covers all the asked files
// together. It is one statement over the key's prefix. more says that there were rows beyond the limit, that is, that the
// answer is incomplete: a caller that cannot use a partial answer treats it as "not known". A project and branch whose key
// would be longer than PathBasesMaxKeyBytes have no rows (none is ever stored), so the answer is empty, not an error.
func (p *PathBasesTx) Read(project, branch string, files []string, limit int) (rows []PathBase, more bool, err error) {
	if len(files) == 0 || limit < 1 {
		return nil, false, nil
	}
	if len(files) > PathBasesMaxFiles {
		return nil, false, fmt.Errorf("a read of %d pipeline files: at most %d", len(files), PathBasesMaxFiles)
	}
	if limit > pathBasesReadCeiling {
		limit = pathBasesReadCeiling
	}
	// A file that would make the key too long has no rows: leave it out of the statement.
	kept := make([]string, 0, len(files))
	for _, f := range files {
		if len(project)+len(branch)+len(f) <= PathBasesMaxKeyBytes {
			kept = append(kept, f)
		}
	}
	if files = kept; len(files) == 0 {
		return nil, false, nil
	}
	args := []any{p.q.Base(), project, branch}
	for _, f := range files {
		args = append(args, f)
	}
	args = append(args, limit+1)
	res, err := p.q.Query(`SELECT `+pathBaseCols+` FROM path_bases WHERE base_id = ? AND project = ? AND branch = ? AND pipeline_file IN (`+
		strings.TrimSuffix(strings.Repeat("?,", len(files)), ",")+`) ORDER BY pipeline_file, step_id LIMIT ?`, args...)
	if err != nil {
		return nil, false, err
	}
	defer res.Close()
	for res.Next() {
		var r PathBase
		if err := res.Scan(&r.Project, &r.Branch, &r.PipelineFile, &r.StepID, &r.CoveredSHA, &r.CoveredRun, &r.CoveredNumber,
			&r.PassedSHA, &r.PassedRun, &r.PassedNumber, &r.Fingerprint, &r.FlightOrder, &r.UpdatedAt); err != nil {
			return nil, false, err
		}
		rows = append(rows, r)
	}
	if err := res.Err(); err != nil {
		return nil, false, err
	}
	if len(rows) > limit {
		rows, more = rows[:limit], true
	}
	return rows, more, nil
}

// Advance moves the rows forward in one statement, and says how many rows it wrote and how many it dropped. A row that does not exist is made. One that
// does is moved only when its Flight order is not higher than the new row's, so a re-run of an old Flight that finishes late
// moves nothing back (an equal order may update). A new row with no passed commit keeps the passed commit, Flight and number
// already stored, and moves only what it covers. The rows are written in key order, so two servers that advance
// overlapping rows take their locks in the same order. At most PathBasesMaxRows rows, and no key twice. A row with no covered
// commit, or with a passed Flight or number but no passed commit, is a mistake of the caller and refuses the whole call.
//
// A row whose key is longer than PathBasesMaxKeyBytes is dropped, without an error, and counted in dropped so that a caller can
// log it. Dropping is safe: a row that is missing only makes the next Flight compare with an older commit (or with none),
// so it runs more steps, never fewer. Writing it is what would do harm, because PostgreSQL cannot index so long a key and
// would fail the whole statement, and with it every other row of the call.
func (p *PathBasesTx) Advance(rows []PathBase) (written, dropped int, err error) {
	if len(rows) == 0 {
		return 0, 0, nil
	}
	if len(rows) > PathBasesMaxRows {
		return 0, 0, fmt.Errorf("an advance of %d rows: at most %d", len(rows), PathBasesMaxRows)
	}
	sorted := make([]PathBase, 0, len(rows))
	for _, r := range rows {
		if r.CoveredSHA == "" {
			return 0, 0, errors.New("an advance row has no covered commit: " + r.PipelineFile + " " + r.StepID)
		}
		if r.PassedSHA == "" && (r.PassedRun != "" || r.PassedNumber != 0) {
			return 0, 0, errors.New("an advance row names a passed Flight but no passed commit: " + r.PipelineFile + " " + r.StepID)
		}
		if len(r.Project)+len(r.Branch)+len(r.PipelineFile)+len(r.StepID) > PathBasesMaxKeyBytes {
			dropped++
			continue
		}
		sorted = append(sorted, r)
	}
	if len(sorted) == 0 {
		return 0, dropped, nil
	}
	sort.Slice(sorted, func(i, j int) bool { return pathBaseKeyLess(sorted[i], sorted[j]) })
	for i := 1; i < len(sorted); i++ {
		if pathBaseKeyLess(sorted[i-1], sorted[i]) {
			continue
		}
		return 0, 0, errors.New("an advance names the same step twice: " + sorted[i].PipelineFile + " " + sorted[i].StepID)
	}
	const row = `(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
	args := make([]any, 0, len(sorted)*14)
	var b strings.Builder
	b.WriteString(`INSERT INTO path_bases(base_id, ` + pathBaseCols + `) VALUES `)
	for i, r := range sorted {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(row)
		args = append(args, p.q.Base(), r.Project, r.Branch, r.PipelineFile, r.StepID, r.CoveredSHA, r.CoveredRun, r.CoveredNumber,
			r.PassedSHA, r.PassedRun, r.PassedNumber, r.Fingerprint, r.FlightOrder, r.UpdatedAt)
	}
	b.WriteString(` ON CONFLICT (base_id, project, branch, pipeline_file, step_id) DO UPDATE SET
		covered_sha = excluded.covered_sha, covered_run = excluded.covered_run, covered_number = excluded.covered_number,
		passed_sha = CASE WHEN excluded.passed_sha <> '' THEN excluded.passed_sha ELSE path_bases.passed_sha END,
		passed_run = CASE WHEN excluded.passed_sha <> '' THEN excluded.passed_run ELSE path_bases.passed_run END,
		passed_number = CASE WHEN excluded.passed_sha <> '' THEN excluded.passed_number ELSE path_bases.passed_number END,
		fingerprint = excluded.fingerprint, flight_order = excluded.flight_order, updated_at = excluded.updated_at
		WHERE path_bases.flight_order <= excluded.flight_order`)
	res, err := p.q.Exec(b.String(), args...)
	if err != nil {
		return 0, 0, err
	}
	n, err := res.RowsAffected()
	return int(n), dropped, err
}

func pathBaseKeyLess(a, b PathBase) bool {
	if a.Project != b.Project {
		return a.Project < b.Project
	}
	if a.Branch != b.Branch {
		return a.Branch < b.Branch
	}
	if a.PipelineFile != b.PipelineFile {
		return a.PipelineFile < b.PipelineFile
	}
	return a.StepID < b.StepID
}

// Sweep deletes rows of the Organization that were last updated before the time (Unix milliseconds), the oldest first and
// at most max of them (never more than PathBasesSweepMax), in one statement, and says how many it deleted. The caller repeats
// it, one batch at a time, until it deletes fewer than it asked for.
func (p *PathBasesTx) Sweep(before int64, max int) (int, error) {
	if max < 1 {
		return 0, nil
	}
	if max > pathBasesSweepCeiling {
		max = pathBasesSweepCeiling
	}
	res, err := p.q.Exec(`DELETE FROM path_bases WHERE base_id = ? AND (project, branch, pipeline_file, step_id) IN (
		SELECT project, branch, pipeline_file, step_id FROM path_bases WHERE base_id = ? AND updated_at < ?
		ORDER BY updated_at, project, branch, pipeline_file, step_id LIMIT ?)`, p.q.Base(), p.q.Base(), before, max)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

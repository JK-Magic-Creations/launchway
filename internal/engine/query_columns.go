package engine

// The columns of the steps table that a step view reads.

const stepCols = `run_id, step_id, position, status, attempt, queued_at, started_at, finished_at, exit_code,
	error, skip_kind, runner, outputs, deadline, decided_by, decided_at, comment, excerpt`

// stepCols8 are the columns of steps that schema 8 added.
const stepCols8 = `, reused_from, reused_from_number, reused_attempt`

// stepCols is the columns scanStep reads.
func (e *Engine) stepCols() string {
	cols := stepCols
	if e.knows(schemaReruns) {
		cols += stepCols8
	}
	if e.knows(schemaDeploy) {
		cols += `, wait_kind`
	}
	if e.knows(schemaFlow) {
		cols += `, allowed, not_before, fail_cause`
	}
	if e.knows(schemaParity2) {
		cols += `, approvals`
	}
	return cols
}

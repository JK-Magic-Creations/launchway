package engine

// Schema 69: which pipeline file a run is of, for a repository that has several (see internal/source/pipelines.go). It
// is number 69, after the extras of work (68).

// schemaPipelineFiles is the schema that brought it.
const schemaPipelineFiles = 69

func init() {
	if len(migrations) != schemaPipelineFiles-1 {
		panic("migration 69 must follow migrations 1 to 68")
	}
	migrations = append(migrations, pipelineFilesMigration)
}

// 69: runs.pipeline_file is the key of the pipeline file a run is of: empty for the default file
// (.launchway/pipeline.yaml), and for another the name in .launchway/pipelines/<key>.yaml. Empty is what every run
// before this has, so no row is rewritten. It is not runs.pipeline, which is the name: in the YAML. The index serves
// the list of one pipeline's runs of a project, newest first, without scanning the project's runs: with very many
// pipelines in a repository a scan per list is not acceptable. It follows runs_project (project, number DESC).
//
//	Compatibility: additive: a column with a default, ignored by an older server, whose inserts leave it out.
//	Downgrade: nothing to undo.
var pipelineFilesMigration = migration{additive, `
ALTER TABLE runs ADD COLUMN pipeline_file TEXT NOT NULL DEFAULT '';
CREATE INDEX runs_pipeline_file ON runs(project, pipeline_file, number DESC);
`}

// runCols69 are the columns of runs that schema 69 added.
const runCols69 = `, pipeline_file`

// insertRunRow stores the run's row, or brings it up to date. A build that knows less than schema 69 leaves
// pipeline_file out, so its inserts work against a database that has it.
func (c *cmd) insertRunRow(st *RunState, draft int, hash string) error {
	t := st.Trigger
	cols, marks := "", ""
	args := []any{st.ID, st.Project, st.Number, st.Pipeline.Name, st.Status, boolInt(st.CancelRequested), t.Event, t.Ref, t.Branch, t.Tag, t.SHA,
		t.Actor, t.Message, t.Author, st.CreatedAt, st.StartedAt, st.FinishedAt, st.LastSeq, st.Runner, draft, hash}
	if c.e.knows(schemaPipelineFiles) {
		cols, marks = ", pipeline_file", ",?"
		args = append(args, st.PipelineFile)
	}
	_, err := c.tx.Exec(`INSERT INTO runs(id, project, number, pipeline, status, cancel_requested, event, ref, branch, tag, sha,
			actor, message, author, created_at, started_at, finished_at, last_seq, runner, draft, pipeline_hash`+cols+`)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?`+marks+`)
		ON CONFLICT(id) DO UPDATE SET status = excluded.status, cancel_requested = excluded.cancel_requested,
			started_at = excluded.started_at, finished_at = excluded.finished_at, last_seq = excluded.last_seq,
			runner = excluded.runner`, args...)
	return err
}

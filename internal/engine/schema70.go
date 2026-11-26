package engine

// Schema 70: one claim for each pipeline of a push. A repository may hold several pipelines (see
// internal/source/pipelines.go), and one push may start a run of each. The push is claimed in refs_seen as ever, by
// the last of the claims; the claims of the pipelines before it are rows here, so that a poll that is tried again,
// or a second server, starts none of them twice.

// schemaPushPipelines is the schema that brought it.
const schemaPushPipelines = 70

func init() {
	if len(migrations) != schemaPushPipelines-1 {
		panic("migration 70 must follow migrations 1 to 69")
	}
	migrations = append(migrations, pushPipelinesMigration)
}

// 70: push_pipelines has a row for each pipeline of a change to a ref that was claimed before the change itself. The
// primary key is what lets exactly one server claim a pipeline of a change. The rows of a ref's earlier commits are
// deleted when a later change of the ref is claimed, so the table holds a few rows for each ref that has several
// pipelines, and none for one that has a single pipeline.
//
//	Compatibility: additive: a new table that an older server never reads or writes.
//	Downgrade: nothing to undo; the rows are only tidying-up debts of the newer server.
var pushPipelinesMigration = migration{additive, `
CREATE TABLE push_pipelines (
	project TEXT NOT NULL,
	ref TEXT NOT NULL,
	sha TEXT NOT NULL,
	pipeline_file TEXT NOT NULL,
	PRIMARY KEY (project, ref, sha, pipeline_file)
);
`}

// PipelinePushes reports whether this server claims a push for each of a repository's pipelines.
func (e *Engine) PipelinePushes() bool { return e.knows(schemaPushPipelines) }

// claimPipeline claims one pipeline of a change, before the change itself is claimed. It reports false if the
// pipeline of this commit was claimed already, by this server's earlier try or by another server.
func claimPipeline(tx *txx, project string, ch RefChange) (bool, error) {
	res, err := tx.Exec(`INSERT INTO push_pipelines(project, ref, sha, pipeline_file) VALUES(?,?,?,?)
		ON CONFLICT(project, ref, sha, pipeline_file) DO NOTHING`, project, ch.Ref, ch.New, ch.Pipeline)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// forgetPipelineClaims deletes the claims of a ref's earlier commits, once the ref has moved on.
func forgetPipelineClaims(tx *txx, project string, ch RefChange) error {
	_, err := tx.Exec(`DELETE FROM push_pipelines WHERE project = ? AND ref = ? AND sha <> ?`, project, ch.Ref, ch.New)
	return err
}

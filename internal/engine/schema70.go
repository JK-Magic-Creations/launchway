package engine

import (
	"slices"
	"sort"
	"strings"
	"sync"
)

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

// PipelinePushes reports whether a push is claimed for each of a repository's pipelines. It is so only when this build
// knows schema 70 and no connected server is of a release that does not (PostgreSQL only; SQLite has one process): such
// a server claims a whole push in one step, which would start the default pipeline twice and lose the others. Until the
// reaper has looked, on PostgreSQL, it says no. Then every push behaves as it did with a single pipeline.
func (e *Engine) PipelinePushes() bool {
	if !e.knows(schemaPushPipelines) {
		return false
	}
	if !e.db.pg {
		return true
	}
	v, ok := olderSeen.Load(e)
	return ok && !v.(olderCheck).pre70
}

// claimPipeline claims one pipeline of a change, before the change itself is claimed. It reports false if the
// pipeline of this commit was claimed already, by this server's earlier try or by another server, or if the ref is no
// longer at the commit the change moves it from: a server whose view is behind must not start what a newer view
// already settled. The caller rolls back a claim that is refused.
//
// The order of the statements matters under READ COMMITTED, where each statement sees what was committed before it
// began. For a ref that has a row, the row is locked first (an update that changes nothing): it waits for a claim of
// the ref still in flight, and is then judged again by the database, so the claim of the pipeline and the claim of the
// ref cannot both succeed out of order. A new ref has no row to lock, so the claim of the pipeline is inserted first
// and the ref is looked for after. Looking first and inserting after would leave a gap in which another server
// inserts the ref's row and deletes the claims (it does not see ours, which is not committed), and this server, having
// seen no row, then inserts its claim and starts a pipeline of a change that was settled. With the insert first, a ref
// row that commits before the look is seen and refuses the claim; one that commits after is the claim of the change
// by the server that is meant to start the last pipeline, which is not a second start.
func claimPipeline(tx *txx, project string, ch RefChange) (bool, error) {
	if ch.Old == "" {
		claimed, err := insertPipelineClaim(tx, project, ch)
		if err != nil || !claimed {
			return false, err
		}
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM refs_seen WHERE project = ? AND ref = ?`, project, ch.Ref).Scan(&n); err != nil || n > 0 {
			return false, err
		}
		return true, nil
	}
	res, err := tx.Exec(`UPDATE refs_seen SET seen_at = seen_at WHERE project = ? AND ref = ? AND sha = ? AND seen_at <= ?`,
		project, ch.Ref, ch.Old, ch.SeenAt)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return false, err
	}
	return insertPipelineClaim(tx, project, ch)
}

// insertPipelineClaim records the claim of a pipeline of a change, and reports false if it was recorded already.
func insertPipelineClaim(tx *txx, project string, ch RefChange) (bool, error) {
	res, err := tx.Exec(`INSERT INTO push_pipelines(project, ref, sha, pipeline_file) VALUES(?,?,?,?)
		ON CONFLICT(project, ref, sha, pipeline_file) DO NOTHING`, project, ch.Ref, ch.New, ch.Pipeline)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// forgetPipelineClaims deletes every claim of a ref, once the change has been claimed and the ref has moved: a claim
// of the change tried again is refused by the ref's row, not by these.
func forgetPipelineClaims(tx *txx, project string, ch RefChange) error {
	_, err := tx.Exec(`DELETE FROM push_pipelines WHERE project = ? AND ref = ?`, project, ch.Ref)
	return err
}

// PipelineModeBlockers says why a push is not claimed for each pipeline of a repository on this server: the
// application names of the connections of the database role that may be servers that do not know schema 70 (an empty
// name is shown as "(no name)"). It is empty when the mode is on, or for SQLite. The reaper looks every few seconds.
func (e *Engine) PipelineModeBlockers() []string {
	if !e.db.pg || !e.knows(schemaPushPipelines) {
		return nil
	}
	v, ok := olderSeen.Load(e)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(v.(olderCheck).blockedBy))
	for _, n := range v.(olderCheck).blockedBy {
		if n == "" {
			n = "(no name)"
		}
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

var lastBlockers sync.Map // *Engine -> string

// logBlockers says in the log, when the answer changes, which connections keep several pipelines off.
func (e *Engine) logBlockers(names []string) {
	key := strings.Join(slices.Sorted(slices.Values(names)), ",")
	if old, ok := lastBlockers.Load(e); ok && old == key || !ok && key == "" {
		return
	}
	lastBlockers.Store(e, key)
	if key == "" {
		e.log.Info("several pipelines in one repository are on: every connection of the database role is of a server that knows schema 70")
		return
	}
	e.log.Warn("several pipelines in one repository are off, as the database role has connections that may be servers that do not know schema 70; "+
		"pushes start only the default pipeline", "application_names", names)
}

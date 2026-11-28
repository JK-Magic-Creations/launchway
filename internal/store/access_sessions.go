package store

import (
	"database/sql"
)

// The statements of interactive sessions in running workloads (see
// internal/engine/access_sessions.go). A session is an inspect request of
// kind exec, debug or forward; what a person types and the marker that its
// end was written down are chunks under the request's id with ".in" and
// ".end". The tables are pending (S2): they move with the runs.

// AccessDB is the engine's database as these statements need it.
type AccessDB interface {
	Exec(q string, args ...any) (sql.Result, error)
	Query(q string, args ...any) (*sql.Rows, error)
	QueryRow(q string, args ...any) Row
}

// AccessSessionRow is a session as stored.
type AccessSessionRow struct {
	ID, Kind, Actor, Project, Target, RunID, Deployment, Params, State, Error, Result string
	CreatedAt, DoneAt                                                                 int64
}

const accessSessionCols = `id, kind, actor, project, target, run_id, deployment_id, params, state, error, result, created_at, done_at`

func scanAccessSession(r Row) (AccessSessionRow, error) {
	var s AccessSessionRow
	err := r.Scan(&s.ID, &s.Kind, &s.Actor, &s.Project, &s.Target, &s.RunID, &s.Deployment, &s.Params, &s.State, &s.Error, &s.Result, &s.CreatedAt, &s.DoneAt)
	return s, err
}

// SessionByID reads one session; sql.ErrNoRows when there is none.
func AccessSessionByID(db AccessDB, id string) (AccessSessionRow, error) {
	return scanAccessSession(db.QueryRow(`SELECT `+accessSessionCols+` FROM inspect_requests WHERE id = ? AND kind IN ('exec','debug','forward')`, id))
}

// SessionList reads recent sessions, of one actor or (actor "") everyone.
func AccessSessionList(db AccessDB, actor string, limit int) ([]AccessSessionRow, error) {
	q := `SELECT ` + accessSessionCols + ` FROM inspect_requests WHERE kind IN ('exec','debug','forward')`
	var args []any
	if actor != "" {
		q += ` AND actor = ?`
		args = append(args, actor)
	}
	rows, err := db.Query(q+` ORDER BY created_at DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccessSessionRow
	for rows.Next() {
		s, err := scanAccessSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SessionsOpen counts the open sessions of an actor and of a target
// created after horizon.
func AccessSessionsOpen(db AccessDB, actor, target string, horizon int64) (mine, onTarget int, err error) {
	live := ` AND state IN ('pending','taken') AND kind IN ('exec','debug','forward') AND created_at > ?`
	if err = db.QueryRow(`SELECT count(*) FROM inspect_requests WHERE actor = ?`+live, actor, horizon).Scan(&mine); err != nil {
		return
	}
	err = db.QueryRow(`SELECT count(*) FROM inspect_requests WHERE target = ?`+live, target, horizon).Scan(&onTarget)
	return
}

// ChunkNextSeq is the next sequence number of a chunk stream.
func ChunkNextSeq(db AccessDB, key string) (n int64, err error) {
	err = db.QueryRow(`SELECT COALESCE(MAX(seq), 0) + 1 FROM inspect_chunks WHERE request_id = ?`, key).Scan(&n)
	return
}

// ChunkLastSeq is the latest sequence number of a chunk stream (0: none).
func ChunkLastSeq(db AccessDB, key string) (n int64, err error) {
	err = db.QueryRow(`SELECT COALESCE(MAX(seq), 0) FROM inspect_chunks WHERE request_id = ?`, key).Scan(&n)
	return
}

// ChunkInsert adds a chunk; an error says the sequence number is taken.
func ChunkInsert(db AccessDB, key string, seq int64, body string, now int64) error {
	_, err := db.Exec(`INSERT INTO inspect_chunks(request_id, seq, body, created_at) VALUES(?,?,?,?)`, key, seq, body, now)
	return err
}

// RequestSeen marks a request as watched at now.
func RequestSeen(db AccessDB, id string, now int64) {
	_, _ = db.Exec(`UPDATE inspect_requests SET seen_at = ? WHERE id = ?`, now, id)
}

// ChunkRow is a chunk with its place and time.
type ChunkRow struct {
	Seq, At int64
	Body    string
}

// ChunksAfter reads up to limit chunks after seq.
func ChunksAfter(db AccessDB, key string, after int64, limit int) ([]ChunkRow, error) {
	return chunkRows(db.Query(`SELECT seq, created_at, body FROM inspect_chunks WHERE request_id = ? AND seq > ? ORDER BY seq LIMIT ?`, key, after, limit))
}

func chunkRows(rows *sql.Rows, err error) ([]ChunkRow, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChunkRow
	for rows.Next() {
		var c ChunkRow
		if err := rows.Scan(&c.Seq, &c.At, &c.Body); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ChunkDelete removes a whole chunk stream.
func ChunkDelete(db AccessDB, key string) {
	_, _ = db.Exec(`DELETE FROM inspect_chunks WHERE request_id = ?`, key)
}

// ChunkTrim forgets what a reader has taken: chunks before seq go, and the
// body of the one at seq (kept so the next number does not repeat).
func ChunkTrim(db AccessDB, key string, seq int64) {
	_, _ = db.Exec(`DELETE FROM inspect_chunks WHERE request_id = ? AND seq < ?`, key, seq)
	_, _ = db.Exec(`UPDATE inspect_chunks SET body = '' WHERE request_id = ? AND seq = ? AND body <> ''`, key, seq)
}

// ChunkFind reads the first chunk of a stream whose body contains text.
func ChunkFind(db AccessDB, key, text string) (ChunkRow, bool, error) {
	var c ChunkRow
	err := db.QueryRow(`SELECT seq, created_at, body FROM inspect_chunks WHERE request_id = ? AND body LIKE ? ORDER BY seq LIMIT 1`, key, "%"+text+"%").Scan(&c.Seq, &c.At, &c.Body)
	if err != nil {
		return c, false, nil //nolint:nilerr // no row is not a failure: the caller says there is none
	}
	return c, true, nil
}

// ChunksBefore lists chunks of a stream made before at (Unix ms).
func ChunksBefore(db AccessDB, key string, at int64, limit int) ([]ChunkRow, error) {
	return chunkRows(db.Query(`SELECT seq, created_at, body FROM inspect_chunks WHERE request_id = ? AND created_at < ? ORDER BY seq LIMIT ?`, key, at, limit))
}

// ChunkDeleteSeq removes one chunk.
func ChunkDeleteSeq(db AccessDB, key string, seq int64) {
	_, _ = db.Exec(`DELETE FROM inspect_chunks WHERE request_id = ? AND seq = ?`, key, seq)
}

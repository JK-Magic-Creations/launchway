package store

// The build caches of an Organization (caches, cache_usage and cache_policy, schema 25 and 35; base_id from schema 90):
// the entries a Flight saves and restores, how many bytes each project of the Organization has charged, and the policy
// that limits them, an installation-wide default that is the Organization's own (the project "" row). Another Organization's
// entry is not found, not charged to the project that has the same name, and not ended by this one's pruner.
//
// What an entry means (keys, scopes, generations, trust) is internal/engine; this file is storage. Every method acts for
// the Organization of the Scope its CacheTx was made with.

// CacheRow is one cache entry.
type CacheRow struct {
	ID, Project, Scope, Name, Key, Platform string
	BlobKey, Store, SHA256                  string
	Bytes                                   int64
	Files                                   int
	CreatedRun, CreatedStep                 string
	CreatedAttempt                          int
	CreatedAt, LastUsedAt, Hits             int64
	Status                                  string
	EndedAt                                 int64
	UploadID                                string
	Received                                int64
	HashState                               string
	Parts                                   string // JSON
	Pipeline                                string
	Sensitive                               bool
	Generation                              int
	Content                                 string
	BornAt                                  int64
}

const cacheCols = `id, project, scope, name, key, platform, blob_key, store, sha256, bytes, files, created_run, created_step, created_attempt,
	created_at, last_used_at, hits, status, ended_at, upload_id, received, hash_state, parts, pipeline, sensitive, generation, content, born_at`

func scanCacheRow(r interface{ Scan(...any) error }) (CacheRow, error) {
	var c CacheRow
	var sens int
	err := r.Scan(&c.ID, &c.Project, &c.Scope, &c.Name, &c.Key, &c.Platform, &c.BlobKey, &c.Store, &c.SHA256, &c.Bytes, &c.Files, &c.CreatedRun,
		&c.CreatedStep, &c.CreatedAttempt, &c.CreatedAt, &c.LastUsedAt, &c.Hits, &c.Status, &c.EndedAt, &c.UploadID, &c.Received, &c.HashState, &c.Parts,
		&c.Pipeline, &sens, &c.Generation, &c.Content, &c.BornAt)
	c.Sensitive = sens != 0
	return c, err
}

// CacheTx is the caches of one Organization on one transaction.
type CacheTx struct{ q *Q }

// Caches runs fn on the Organization's caches in a transaction of its own (a write holds the write lock on SQLite).
func (e *Env) Caches(sc Scope, write bool, fn func(*CacheTx) error) error {
	return e.Do(sc, write, func(q *Q) error { return fn(&CacheTx{e.fitCaches(q)}) })
}

// fitCaches makes the statements of the caches fit the database (see legacy.go).
func (e *Env) fitCaches(q *Q) *Q {
	if e.legacy("caches") {
		q.Querier = legacyQuerier{q.Querier}
	}
	return q
}

// CachesIn is the Organization's caches on a transaction the caller holds (see Env.In).
func (e *Env) CachesIn(tx Querier, sc Scope) (*CacheTx, error) {
	q, err := e.In(tx, sc)
	if err != nil {
		return nil, err
	}
	return &CacheTx{e.fitCaches(q)}, nil
}

// Row reads an entry, or ErrNotFound.
func (c *CacheTx) Row(id string) (CacheRow, error) {
	r, err := scanCacheRow(c.q.QueryRow(`SELECT `+cacheCols+` FROM caches WHERE base_id = ? AND id = ?`, c.q.Base(), id))
	return r, noRowsToNotFound(err)
}

// Existing is the newest entry of the key in the scope, uploading or kept, or ErrNotFound.
func (c *CacheTx) Existing(project, scope, pipeline, name, key, platform, uploading, kept string) (CacheRow, error) {
	r, err := scanCacheRow(c.q.QueryRow(`SELECT `+cacheCols+` FROM caches WHERE base_id = ? AND project = ? AND scope = ? AND pipeline = ? AND name = ? AND key = ? AND platform = ?
		AND status IN (?, ?) ORDER BY generation DESC LIMIT 1`, c.q.Base(), project, scope, pipeline, name, key, platform, uploading, kept))
	return r, noRowsToNotFound(err)
}

// CacheFind says which entry a restore looks for in one scope.
type CacheFind struct {
	Project, Scope, Pipeline, Name, Platform, Store string
	// WriteScope is the scope the run writes: a sensitive entry is read only in it.
	WriteScope string
	Status     string
	Exact      bool
	Key        string
	Fresh      bool
	Cutoff     int64
}

// CacheHit is the entry a restore found.
type CacheHit struct {
	ID, Key, Scope, Platform string
	Bytes                    int64
	Files                    int
	SHA256                   string
	Generation               int
	BornAt                   int64
	Content                  string
}

// Find is the entry that matches, or ErrNotFound: of the key, the newest generation or, not exact, of the name, the newest made.
func (c *CacheTx) Find(f CacheFind) (CacheHit, error) {
	q := `SELECT id, key, scope, platform, bytes, files, sha256, generation, born_at, content FROM caches
		WHERE base_id = ? AND project = ? AND scope = ? AND pipeline = ? AND (sensitive = 0 OR scope = ?) AND name = ? AND platform = ? AND status = ? AND store = ?`
	args := []any{c.q.Base(), f.Project, f.Scope, f.Pipeline, f.WriteScope, f.Name, f.Platform, f.Status, f.Store}
	if f.Exact {
		q += ` AND key = ?`
		args = append(args, f.Key)
	}
	if f.Fresh {
		q += ` AND born_at >= ?`
		args = append(args, f.Cutoff)
	}
	if f.Exact {
		q += ` ORDER BY generation DESC, created_at DESC, id DESC LIMIT 1`
	} else {
		q += ` ORDER BY created_at DESC, generation DESC, id DESC LIMIT 1`
	}
	var h CacheHit
	err := c.q.QueryRow(q, args...).Scan(&h.ID, &h.Key, &h.Scope, &h.Platform, &h.Bytes, &h.Files, &h.SHA256, &h.Generation, &h.BornAt, &h.Content)
	return h, noRowsToNotFound(err)
}

// Use counts a restore of an entry that is still in the status, and (when it was an exact hit) keeps it from falling idle.
// It says whether the entry was still there.
func (c *CacheTx) Use(id, status string, now int64, exact bool) (bool, error) {
	if exact {
		return changed(c.q.Exec(`UPDATE caches SET hits = hits + 1, last_used_at = ? WHERE base_id = ? AND id = ? AND status = ?`, now, c.q.Base(), id, status))
	}
	return changed(c.q.Exec(`UPDATE caches SET hits = hits + 1 WHERE base_id = ? AND id = ? AND status = ?`, c.q.Base(), id, status))
}

// Touched records that the entry was read at now, if that is later than what is recorded.
func (c *CacheTx) Touched(id string, now int64) error {
	_, err := c.q.Exec(`UPDATE caches SET last_used_at = ? WHERE base_id = ? AND id = ? AND last_used_at < ?`, now, c.q.Base(), id, now)
	return err
}

// Insert adds an entry; a second entry of the same key and generation is a conflict (the caller tells it with its driver's rules).
func (c *CacheTx) Insert(r CacheRow) error {
	_, err := c.q.Exec(`INSERT INTO caches(base_id, id, project, scope, name, key, platform, blob_key, store, sha256, bytes, files, created_run, created_step,
		created_attempt, created_at, last_used_at, status, upload_id, pipeline, sensitive, generation, content, born_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.q.Base(), r.ID, r.Project, r.Scope, r.Name, r.Key, r.Platform, r.BlobKey, r.Store, r.SHA256, r.Bytes, r.Files, r.CreatedRun, r.CreatedStep,
		r.CreatedAttempt, r.CreatedAt, r.LastUsedAt, r.Status, r.UploadID, r.Pipeline, b2i(r.Sensitive), r.Generation, r.Content, r.BornAt)
	return err
}

// Progress records a part of an upload if nobody moved it first (received is still what the caller read).
func (c *CacheTx) Progress(id, status string, was, received int64, hashState, parts string, now int64) (bool, error) {
	return changed(c.q.Exec(`UPDATE caches SET received = ?, hash_state = ?, parts = ?, last_used_at = ? WHERE base_id = ? AND id = ? AND status = ? AND received = ?`,
		received, hashState, parts, now, c.q.Base(), id, status, was))
}

// Commit makes an uploading entry kept; false when another server did first.
func (c *CacheTx) Commit(id, from, to string, now int64) (bool, error) {
	return changed(c.q.Exec(`UPDATE caches SET status = ?, last_used_at = ?, hash_state = '', parts = '[]' WHERE base_id = ? AND id = ? AND status = ?`,
		to, now, c.q.Base(), id, from))
}

// Older lists the ids of the entries of the same key whose generation is older than the given one and that are in the status.
func (c *CacheTx) Older(r CacheRow, status string) ([]string, error) {
	return c.ids(`SELECT id FROM caches WHERE base_id = ? AND project = ? AND scope = ? AND pipeline = ? AND name = ? AND key = ? AND platform = ?
		AND status = ? AND generation < ?`, c.q.Base(), r.Project, r.Scope, r.Pipeline, r.Name, r.Key, r.Platform, status, r.Generation)
}

func (c *CacheTx) ids(stmt string, args ...any) ([]string, error) {
	rows, err := c.q.Query(stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// LockUsage takes a project's usage row, which every change of the project's entries must do before it touches an entry:
// the usage row first, then entries, in every transaction, so that servers working on one project wait in one order.
func (c *CacheTx) LockUsage(project string) error {
	if _, err := c.q.Exec(`INSERT INTO cache_usage(base_id, project, bytes) VALUES(?, ?, 0) ON CONFLICT(base_id, project) DO NOTHING`, c.q.Base(), project); err != nil {
		return err
	}
	_, err := c.q.Exec(`UPDATE cache_usage SET bytes = bytes WHERE base_id = ? AND project = ?`, c.q.Base(), project)
	return err
}

// Usage is what a project has charged.
func (c *CacheTx) Usage(project string) (int64, error) {
	var n int64
	err := c.q.QueryRow(`SELECT bytes FROM cache_usage WHERE base_id = ? AND project = ?`, c.q.Base(), project).Scan(&n)
	return n, err
}

// Charge adds bytes to a project's usage if the total stays within limit; false when it would not.
func (c *CacheTx) Charge(project string, bytes, limit int64) (bool, error) {
	return changed(c.q.Exec(`UPDATE cache_usage SET bytes = bytes + ? WHERE base_id = ? AND project = ? AND bytes + ? <= ?`, bytes, c.q.Base(), project, bytes, limit))
}

// Refund gives bytes back to a project's usage.
func (c *CacheTx) Refund(project string, bytes int64) error {
	_, err := c.q.Exec(`UPDATE cache_usage SET bytes = CASE WHEN bytes > ? THEN bytes - ? ELSE 0 END WHERE base_id = ? AND project = ?`, bytes, bytes, c.q.Base(), project)
	return err
}

// Victim is the entry to end first when a project is over its quota: the least recently used one of the scopes that are not
// the default branch's (defaultScope), and the default branch's only when nothing else is left.
func (c *CacheTx) Victim(project, status, defaultScope string) (string, bool, error) {
	var id string
	err := c.q.QueryRow(`SELECT id FROM caches WHERE base_id = ? AND project = ? AND status = ?
		ORDER BY CASE WHEN scope = ? THEN 1 ELSE 0 END, last_used_at, created_at, id LIMIT 1`, c.q.Base(), project, status, defaultScope).Scan(&id)
	if isNoRows(err) {
		return "", false, nil
	}
	return id, err == nil, err
}

// ProjectOf is the project of an entry, or ErrNotFound.
func (c *CacheTx) ProjectOf(id string) (string, error) {
	var p string
	err := c.q.QueryRow(`SELECT project FROM caches WHERE base_id = ? AND id = ?`, c.q.Base(), id).Scan(&p)
	return p, noRowsToNotFound(err)
}

// End ends an entry that is in the status, returning its bytes; ok is false when it was not (another server ended it).
func (c *CacheTx) End(id, from, to, by string, now int64) (bytes int64, ok bool, err error) {
	err = c.q.QueryRow(`UPDATE caches SET status = ?, ended_at = ?, ended_by = ? WHERE base_id = ? AND id = ? AND status = ? RETURNING bytes`,
		to, now, by, c.q.Base(), id, from).Scan(&bytes)
	if isNoRows(err) {
		return 0, false, nil
	}
	return bytes, err == nil, err
}

// Policy is a row of cache_policy.
type CachePolicyRow struct {
	Enabled              bool
	MaxProject, MaxEntry int64
	IdleDays, MaxAgeDays int
	UpdatedAt            int64
	UpdatedBy            string
}

// ReadPolicy reads the policy of a project ("": the Organization's default), without max age when the database is older
// than schema 35 (withAge false). ok is false when there is none.
func (c *CacheTx) ReadPolicy(project string, withAge bool) (CachePolicyRow, bool, error) {
	var p CachePolicyRow
	var enabled int
	var err error
	if withAge {
		err = c.q.QueryRow(`SELECT enabled, max_project_bytes, max_entry_bytes, idle_days, max_age_days, updated_at, updated_by FROM cache_policy WHERE base_id = ? AND project = ?`,
			c.q.Base(), project).Scan(&enabled, &p.MaxProject, &p.MaxEntry, &p.IdleDays, &p.MaxAgeDays, &p.UpdatedAt, &p.UpdatedBy)
	} else {
		err = c.q.QueryRow(`SELECT enabled, max_project_bytes, max_entry_bytes, idle_days, 0, updated_at, updated_by FROM cache_policy WHERE base_id = ? AND project = ?`,
			c.q.Base(), project).Scan(&enabled, &p.MaxProject, &p.MaxEntry, &p.IdleDays, &p.MaxAgeDays, &p.UpdatedAt, &p.UpdatedBy)
	}
	if isNoRows(err) {
		return p, false, nil
	}
	p.Enabled = enabled != 0
	return p, err == nil, err
}

// SetPolicy stores the policy of a project ("": the Organization's default).
func (c *CacheTx) SetPolicy(project string, p CachePolicyRow) error {
	_, err := c.q.Exec(`INSERT INTO cache_policy(base_id, project, enabled, max_project_bytes, max_entry_bytes, idle_days, max_age_days, updated_at, updated_by)
		VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(base_id, project) DO UPDATE SET enabled = excluded.enabled, max_project_bytes = excluded.max_project_bytes,
		max_entry_bytes = excluded.max_entry_bytes, idle_days = excluded.idle_days, max_age_days = excluded.max_age_days, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		c.q.Base(), project, b2i(p.Enabled), p.MaxProject, p.MaxEntry, p.IdleDays, p.MaxAgeDays, p.UpdatedAt, p.UpdatedBy)
	return err
}

// ClearPolicy removes a project's override.
func (c *CacheTx) ClearPolicy(project string) error {
	_, err := c.q.Exec(`DELETE FROM cache_policy WHERE base_id = ? AND project = ?`, c.q.Base(), project)
	return err
}

// CacheListRow is an entry as listed, with the number of the Flight (run) that wrote it.
type CacheListRow struct {
	ID, Name, Key, Scope, Platform string
	Bytes                          int64
	Files                          int
	Status                         string
	CreatedAt, LastUsedAt, Hits    int64
	Pipeline                       string
	Generation                     int
	Sensitive                      bool
	RunID                          string
	RunNumber                      int
}

// List is a project's entries in the two statuses, the most recently used first. The Flight's number is read from the runs,
// which are the installation's own until the Flight engine moves (stage S2): the join names the entry's Organization and the
// run by the id the entry holds.
func (c *CacheTx) List(project, kept, uploading string) ([]CacheListRow, error) {
	rows, err := c.q.Query(`SELECT c.id, c.name, c.key, c.scope, c.platform, c.bytes, c.files, c.status, c.created_at, c.last_used_at, c.hits,
		c.pipeline, c.generation, c.sensitive, c.created_run, COALESCE(r.number, 0) FROM caches c LEFT JOIN runs r ON r.id = c.created_run
		WHERE c.base_id = ? AND c.project = ? AND c.status IN (?, ?) ORDER BY c.last_used_at DESC, c.created_at DESC, c.id DESC`, c.q.Base(), project, kept, uploading)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CacheListRow
	for rows.Next() {
		var v CacheListRow
		var sens int
		if err := rows.Scan(&v.ID, &v.Name, &v.Key, &v.Scope, &v.Platform, &v.Bytes, &v.Files, &v.Status, &v.CreatedAt, &v.LastUsedAt, &v.Hits,
			&v.Pipeline, &v.Generation, &sens, &v.RunID, &v.RunNumber); err != nil {
			return nil, err
		}
		v.Sensitive = sens != 0
		out = append(out, v)
	}
	return out, rows.Err()
}

// Named lists a project's entries of a name that are in either status.
func (c *CacheTx) Named(project, name, kept, uploading string) ([]CacheRow, error) {
	rows, err := c.q.Query(`SELECT `+cacheCols+` FROM caches WHERE base_id = ? AND project = ? AND name = ? AND status IN (?, ?)`, c.q.Base(), project, name, kept, uploading)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CacheRow
	for rows.Next() {
		r, err := scanCacheRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// KeptProjects lists the projects that have entries in the status.
func (c *CacheTx) KeptProjects(status string) ([]string, error) {
	return c.ids(`SELECT DISTINCT project FROM caches WHERE base_id = ? AND status = ?`, c.q.Base(), status)
}

// Idle lists the project's entries in the status not used since the cutoff, the least recently used first.
func (c *CacheTx) Idle(project, status string, cutoff int64, limit int) ([]string, error) {
	return c.ids(`SELECT id FROM caches WHERE base_id = ? AND project = ? AND status = ? AND last_used_at < ? ORDER BY last_used_at LIMIT ?`,
		c.q.Base(), project, status, cutoff, limit)
}

// Aged lists the project's entries in the status that were started from scratch before the cutoff, the oldest first.
func (c *CacheTx) Aged(project, status string, cutoff int64, limit int) ([]string, error) {
	return c.ids(`SELECT id FROM caches WHERE base_id = ? AND project = ? AND status = ? AND born_at < ? ORDER BY born_at LIMIT ?`,
		c.q.Base(), project, status, cutoff, limit)
}

// StaleUploads lists uploads in the status that made no progress since staleBefore, or that began before orphanBefore and whose
// step attempt holds no lease (the leases are the Flight engine's, stage S2).
func (c *CacheTx) StaleUploads(status string, staleBefore, orphanBefore int64, limit int) ([]string, error) {
	return c.ids(`SELECT c.id FROM caches c WHERE c.base_id = ? AND c.status = ? AND (c.last_used_at < ? OR (c.created_at < ?
		AND NOT EXISTS (SELECT 1 FROM leases l WHERE l.run_id = c.created_run AND l.step_id = c.created_step AND l.attempt = c.created_attempt))) LIMIT ?`,
		c.q.Base(), status, staleBefore, orphanBefore, limit)
}

// UsageOf is one project's charge.
type UsageOf struct {
	Project string
	Bytes   int64
}

// Charged lists the projects that have bytes charged.
func (c *CacheTx) Charged() ([]UsageOf, error) {
	rows, err := c.q.Query(`SELECT project, bytes FROM cache_usage WHERE base_id = ? AND bytes > 0`, c.q.Base())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageOf
	for rows.Next() {
		var u UsageOf
		if err := rows.Scan(&u.Project, &u.Bytes); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// RemovalCandidate is an ended entry whose bytes may go.
type RemovalCandidate struct {
	ID, Key, Upload, Status string
	EndedAt                 int64
}

// Removable lists ended entries not used since graceBefore and entries whose removal was claimed before orphanBefore.
func (c *CacheTx) Removable(ended, removing string, graceBefore, orphanBefore int64, limit int) ([]RemovalCandidate, error) {
	rows, err := c.q.Query(`SELECT id, blob_key, upload_id, status, ended_at FROM caches
		WHERE base_id = ? AND ((status = ? AND ended_at < ? AND last_used_at < ?) OR (status = ? AND ended_at < ?)) ORDER BY ended_at LIMIT ?`,
		c.q.Base(), ended, graceBefore, graceBefore, removing, orphanBefore, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RemovalCandidate
	for rows.Next() {
		var r RemovalCandidate
		if err := rows.Scan(&r.ID, &r.Key, &r.Upload, &r.Status, &r.EndedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Claim takes an ended entry for removal if it is still as the caller read it.
func (c *CacheTx) Claim(id, from, to string, endedAt, now int64) (bool, error) {
	return changed(c.q.Exec(`UPDATE caches SET status = ?, ended_at = ? WHERE base_id = ? AND id = ? AND status = ? AND ended_at = ?`, to, now, c.q.Base(), id, from, endedAt))
}

// Forget deletes the row of an entry whose bytes are gone.
func (c *CacheTx) Forget(id, status string) error {
	_, err := c.q.Exec(`DELETE FROM caches WHERE base_id = ? AND id = ? AND status = ?`, c.q.Base(), id, status)
	return err
}

// KeyInUse says whether an entry of the Organization holds the blob key.
func (c *CacheTx) KeyInUse(key string) (bool, error) {
	var one int
	err := c.q.QueryRow(`SELECT 1 FROM caches WHERE base_id = ? AND blob_key = ?`, c.q.Base(), key).Scan(&one)
	if isNoRows(err) {
		return false, nil
	}
	return err == nil, err
}

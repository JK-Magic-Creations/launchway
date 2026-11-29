package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// The Git hosting core of an Organization (schema 26 and later, base_id from schema 82): the connections to Git hosts,
// the repositories that belong to them, the events a connection heard, the webhook deliveries it has seen, the
// webhooks Launchway made on outside hosts, the old addresses of renamed repositories, the trash notes and the SSH
// keys. What a connection is, what a repository may do and how a push is served is internal/forge; this file is
// storage, and every method takes the Scope of the Organization it is for.
//
// A repository's ID is random and opaque ("rep_" and random characters), so the tables that are keyed by it and are not
// yet Organization tables (the refs, the packs, the pull requests, ...) are reachable only with an ID that one of these
// methods returned for the Organization asking: another Organization's repository is ErrNotFound here, exactly as a
// repository that never existed is.

// Forge is the store of the Git hosting core.
type Forge struct{ env *Env }

// NewForge returns the Git hosting store on the environment.
func NewForge(env *Env) *Forge { return &Forge{env: env} }

// TrashPrefix is where the path of a deleted repository starts (internal/forge/store.TrashPrefix).
const TrashPrefix = ".trash/"

// ErrNoRepository is returned for an ID or a path no repository has.
var ErrNoRepository = errors.New("no such repository")

// ---- connections ----

// ConnectionRow is one row of forge_connections.
type ConnectionRow struct {
	ID, Name, Kind, BaseURL, CredEnv, CredFile, Events string
	Enabled                                            bool
	CreatedAt, UpdatedAt                               int64
	CreatedBy                                          string
	AuthKind, AppRef, Owners                           string
	WebhookEnv, WebhookFile, UploadURL                 string
}

const connectionCols = `id, name, kind, base_url, cred_env, cred_file, events, enabled, created_at, updated_at, created_by, auth_kind, app_ref, owners, webhook_env, webhook_file, upload_url`

func scanConnectionRow(sc interface{ Scan(...any) error }) (ConnectionRow, error) {
	var c ConnectionRow
	var enabled int
	err := sc.Scan(&c.ID, &c.Name, &c.Kind, &c.BaseURL, &c.CredEnv, &c.CredFile, &c.Events, &enabled, &c.CreatedAt, &c.UpdatedAt, &c.CreatedBy,
		&c.AuthKind, &c.AppRef, &c.Owners, &c.WebhookEnv, &c.WebhookFile, &c.UploadURL)
	c.Enabled = enabled != 0
	return c, err
}

// CreateConnection stores a connection. A name in use in the Organization is ErrConflict.
func (f *Forge) CreateConnection(sc Scope, c ConnectionRow) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO forge_connections(base_id, `+connectionCols+`) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			q.Base(), c.ID, c.Name, c.Kind, c.BaseURL, c.CredEnv, c.CredFile, c.Events, b2i(c.Enabled), c.CreatedAt, c.UpdatedAt, c.CreatedBy,
			c.AuthKind, c.AppRef, c.Owners, c.WebhookEnv, c.WebhookFile, c.UploadURL)
		if IsConflict(err) {
			return ErrConflict
		}
		return err
	})
}

// Connection returns a connection by ID, or ErrNotFound.
func (f *Forge) Connection(sc Scope, id string) (ConnectionRow, error) {
	var out ConnectionRow
	err := f.env.Do(sc, false, func(q *Q) error {
		c, err := scanConnectionRow(q.QueryRow(`SELECT `+connectionCols+` FROM forge_connections WHERE base_id = ? AND id = ?`, q.Base(), id))
		out = c
		return noRowsToNotFound(err)
	})
	return out, err
}

// ConnectionByName returns a connection by its name, or ErrNotFound.
func (f *Forge) ConnectionByName(sc Scope, name string) (ConnectionRow, error) {
	var out ConnectionRow
	err := f.env.Do(sc, false, func(q *Q) error {
		c, err := scanConnectionRow(q.QueryRow(`SELECT `+connectionCols+` FROM forge_connections WHERE base_id = ? AND name = ?`, q.Base(), name))
		out = c
		return noRowsToNotFound(err)
	})
	return out, err
}

// Connections lists the Organization's connections, oldest first.
func (f *Forge) Connections(sc Scope) ([]ConnectionRow, error) {
	var out []ConnectionRow
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+connectionCols+` FROM forge_connections WHERE base_id = ? ORDER BY created_at, id`, q.Base())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanConnectionRow(rows)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// SetConnectionEnabled turns a connection on or off.
func (f *Forge) SetConnectionEnabled(sc Scope, id string, on bool, at int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		return affectedOne(q.Exec(`UPDATE forge_connections SET enabled = ?, updated_at = ? WHERE base_id = ? AND id = ?`, b2i(on), at, q.Base(), id))
	})
}

// DeleteConnection removes a connection that has no repositories. When it still has some, nothing is removed and the
// count comes back; ErrNotFound when there is no such connection.
func (f *Forge) DeleteConnection(sc Scope, id string) (remaining int, err error) {
	err = f.env.Do(sc, true, func(q *Q) error {
		if err := q.QueryRow(`SELECT count(*) FROM forge_repositories WHERE base_id = ? AND connection_id = ?`, q.Base(), id).Scan(&remaining); err != nil {
			return err
		}
		if remaining > 0 {
			return nil
		}
		return affectedOne(q.Exec(`DELETE FROM forge_connections WHERE base_id = ? AND id = ?`, q.Base(), id))
	})
	return remaining, err
}

func noRowsToNotFound(err error) error {
	if isNoRows(err) {
		return ErrNotFound
	}
	return err
}

func affectedOne(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- repositories ----

// RepositoryRow is one row of forge_repositories (the fork columns are ForkInfo).
type RepositoryRow struct {
	ID, ConnectionID, Home, Name, Path, Project, DefaultBranch, Visibility string
	Archived, Mirror                                                       bool
	CloneHTTPS, CloneSSH                                                   string
	CreatedAt, UpdatedAt                                                   int64
}

const repositoryCols = `id, connection_id, home, name, path, project, default_branch, visibility, archived, mirror, clone_https, clone_ssh, created_at, updated_at`

func scanRepositoryRow(sc interface{ Scan(...any) error }) (RepositoryRow, error) {
	var r RepositoryRow
	var archived, mirror int
	err := sc.Scan(&r.ID, &r.ConnectionID, &r.Home, &r.Name, &r.Path, &r.Project, &r.DefaultBranch, &r.Visibility, &archived, &mirror,
		&r.CloneHTTPS, &r.CloneSSH, &r.CreatedAt, &r.UpdatedAt)
	r.Archived, r.Mirror = archived != 0, mirror != 0
	return r, err
}

func insertRepository(q *Q, r RepositoryRow) error {
	_, err := q.Exec(`INSERT INTO forge_repositories(base_id, `+repositoryCols+`) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		q.Base(), r.ID, r.ConnectionID, r.Home, r.Name, r.Path, r.Project, r.DefaultBranch, r.Visibility, b2i(r.Archived), b2i(r.Mirror),
		r.CloneHTTPS, r.CloneSSH, r.CreatedAt, r.UpdatedAt)
	if IsConflict(err) {
		return ErrConflict
	}
	return err
}

// CreateRepository stores a new repository; a path in use in the connection is ErrConflict. It also takes the address:
// nothing is an alias of the path any more.
func (f *Forge) CreateRepository(sc Scope, r RepositoryRow) error {
	return f.env.Do(sc, true, func(q *Q) error {
		if err := insertRepository(q, r); err != nil {
			return err
		}
		_, err := q.Exec(`DELETE FROM repo_aliases WHERE base_id = ? AND path = ?`, q.Base(), r.Path)
		return err
	})
}

// PutRepository stores a repository of a connection, updating the one the connection has at that path or inserting it
// (with the ID r carries). It returns the stored row. Another server inserting the same path between the two is not an
// error: the row that is there is returned.
func (f *Forge) PutRepository(sc Scope, r RepositoryRow) (RepositoryRow, error) {
	var out RepositoryRow
	err := f.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE forge_repositories SET home = ?, name = ?, project = ?, default_branch = ?, visibility = ?, archived = ?, mirror = ?,
			clone_https = ?, clone_ssh = ?, updated_at = ? WHERE base_id = ? AND connection_id = ? AND path = ?`,
			r.Home, r.Name, r.Project, r.DefaultBranch, r.Visibility, b2i(r.Archived), b2i(r.Mirror), r.CloneHTTPS, r.CloneSSH, r.UpdatedAt,
			q.Base(), r.ConnectionID, r.Path)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			if err := insertRepository(q, r); err != nil {
				return err
			}
		}
		got, err := scanRepositoryRow(q.QueryRow(`SELECT `+repositoryCols+` FROM forge_repositories WHERE base_id = ? AND connection_id = ? AND path = ?`,
			q.Base(), r.ConnectionID, r.Path))
		out = got
		return err
	})
	if errors.Is(err, ErrConflict) {
		// Another server created it between our update and insert: it is there now.
		err = f.env.Do(sc, false, func(q *Q) error {
			got, err := scanRepositoryRow(q.QueryRow(`SELECT `+repositoryCols+` FROM forge_repositories WHERE base_id = ? AND connection_id = ? AND path = ?`,
				q.Base(), r.ConnectionID, r.Path))
			out = got
			return err
		})
	}
	return out, err
}

// Repository returns a repository by ID, or ErrNotFound.
func (f *Forge) Repository(sc Scope, id string) (RepositoryRow, error) {
	var out RepositoryRow
	err := f.env.Do(sc, false, func(q *Q) error {
		r, err := scanRepositoryRow(q.QueryRow(`SELECT `+repositoryCols+` FROM forge_repositories WHERE base_id = ? AND id = ?`, q.Base(), id))
		out = r
		return noRowsToNotFound(err)
	})
	return out, err
}

// RepositoryByPath finds a repository by connection and path, or ErrNotFound.
func (f *Forge) RepositoryByPath(sc Scope, connection, path string) (RepositoryRow, error) {
	var out RepositoryRow
	err := f.env.Do(sc, false, func(q *Q) error {
		r, err := scanRepositoryRow(q.QueryRow(`SELECT `+repositoryCols+` FROM forge_repositories WHERE base_id = ? AND connection_id = ? AND path = ?`,
			q.Base(), connection, path))
		out = r
		return noRowsToNotFound(err)
	})
	return out, err
}

// RepositoryOfProject finds the repository that stands for a watched project, or ErrNotFound.
func (f *Forge) RepositoryOfProject(sc Scope, project string) (RepositoryRow, error) {
	var out RepositoryRow
	err := f.env.Do(sc, false, func(q *Q) error {
		r, err := scanRepositoryRow(q.QueryRow(`SELECT `+repositoryCols+` FROM forge_repositories WHERE base_id = ? AND project = ? ORDER BY created_at LIMIT 1`,
			q.Base(), project))
		out = r
		return noRowsToNotFound(err)
	})
	return out, err
}

// Repositories lists a connection's repositories ("" for all of the Organization's), by path.
func (f *Forge) Repositories(sc Scope, connection string) ([]RepositoryRow, error) {
	var out []RepositoryRow
	err := f.env.Do(sc, false, func(q *Q) error {
		stmt, args := `SELECT `+repositoryCols+` FROM forge_repositories WHERE base_id = ?`, []any{q.Base()}
		if connection != "" {
			stmt, args = stmt+` AND connection_id = ?`, append(args, connection)
		}
		rows, err := q.Query(stmt+` ORDER BY connection_id, path`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanRepositoryRow(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// MoveRepository gives a repository a new home, name and path and clone addresses. A path in use is ErrConflict. The
// address it had keeps answering (as an alias recorded for by, unless it was in the trash) until another repository
// takes it, and the new address is no one's alias.
func (f *Forge) MoveRepository(sc Scope, id, home, name, path, https, ssh string, at int64, by string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		var before string
		if err := q.QueryRow(`SELECT path FROM forge_repositories WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&before); err != nil {
			return noRowsToNotFound(err)
		}
		res, err := q.Exec(`UPDATE forge_repositories SET home = ?, name = ?, path = ?, clone_https = ?, clone_ssh = ?, updated_at = ? WHERE base_id = ? AND id = ?`,
			home, name, path, https, ssh, at, q.Base(), id)
		if IsConflict(err) {
			return ErrConflict
		}
		if err := affectedOne(res, err); err != nil {
			return err
		}
		if !strings.HasPrefix(before, TrashPrefix) && before != path {
			if _, err := q.Exec(`INSERT INTO repo_aliases(base_id, path, repo_id, created_at, created_by) VALUES(?,?,?,?,?)
				ON CONFLICT(base_id, path) DO UPDATE SET repo_id = excluded.repo_id, created_at = excluded.created_at, created_by = excluded.created_by`,
				q.Base(), before, id, at, by); err != nil {
				return err
			}
		}
		_, err = q.Exec(`DELETE FROM repo_aliases WHERE base_id = ? AND path = ?`, q.Base(), path)
		return err
	})
}

// TrashRepositoryPath moves a repository's path to the trash path. ErrNotFound when there is no such live repository.
func (f *Forge) TrashRepositoryPath(sc Scope, id string, at int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		return affectedOne(q.Exec(`UPDATE forge_repositories SET path = ?, updated_at = ? WHERE base_id = ? AND id = ? AND path NOT LIKE ?`,
			TrashPrefix+id, at, q.Base(), id, TrashPrefix+"%"))
	})
}

// repoColumns are the columns SetRepositoryColumn may set: a fixed list, so that no caller's text reaches a statement.
var repoColumns = map[string]bool{"visibility": true, "default_branch": true, "archived": true, "mirror": true}

// SetRepositoryColumn sets one of visibility, default_branch, archived and mirror.
func (f *Forge) SetRepositoryColumn(sc Scope, id, column string, value any, at int64) error {
	if !repoColumns[column] {
		return fmt.Errorf("the repository has no settable column %q", column)
	}
	return f.env.Do(sc, true, func(q *Q) error {
		return affectedOne(q.Exec(`UPDATE forge_repositories SET `+column+` = ?, updated_at = ? WHERE base_id = ? AND id = ?`, value, at, q.Base(), id))
	})
}

// CountRepositories counts a connection's live repositories under a home.
func (f *Forge) CountRepositories(sc Scope, connection, home string) (int, error) {
	var n int
	err := f.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM forge_repositories WHERE base_id = ? AND connection_id = ? AND home = ? AND path NOT LIKE ?`,
			q.Base(), connection, home, TrashPrefix+"%").Scan(&n)
	})
	return n, err
}

// RepositoryIDByPath finds a repository's ID by its path, or ErrNoRepository.
func (f *Forge) RepositoryIDByPath(sc Scope, path string) (string, error) {
	var id string
	err := f.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT id FROM forge_repositories WHERE base_id = ? AND path = ?`, q.Base(), path).Scan(&id)
	})
	if isNoRows(err) {
		return "", ErrNoRepository
	}
	return id, err
}

// ---- forks ----

// ForkInfo is what a repository's row says about forks, templates and the switch. Visibility is the repository's own,
// for the rules that compare it with another's.
type ForkInfo struct {
	ID         string
	Path       string
	Home       string
	Visibility string
	ParentID   string
	RootID     string
	ForkPoint  string
	ForkedBy   string
	ForkedAt   int64
	AllowForks int // -1 follow the default, 0 off, 1 on
	IsTemplate bool
	Trashed    bool
}

const forkCols = `id, path, home, visibility, parent_id, root_id, fork_point, forked_by, forked_at, allow_forks, is_template`

func scanFork(sc interface{ Scan(...any) error }) (ForkInfo, error) {
	var f ForkInfo
	var tpl int
	err := sc.Scan(&f.ID, &f.Path, &f.Home, &f.Visibility, &f.ParentID, &f.RootID, &f.ForkPoint, &f.ForkedBy, &f.ForkedAt, &f.AllowForks, &tpl)
	f.IsTemplate = tpl != 0
	f.Trashed = strings.HasPrefix(f.Path, TrashPrefix)
	return f, err
}

// ForkInfoOf reads one repository's fork row by ID, or ErrNoRepository.
func (f *Forge) ForkInfoOf(sc Scope, id string) (ForkInfo, error) {
	var out ForkInfo
	err := f.env.Do(sc, false, func(q *Q) error {
		fi, err := scanFork(q.QueryRow(`SELECT `+forkCols+` FROM forge_repositories WHERE base_id = ? AND id = ?`, q.Base(), id))
		out = fi
		return err
	})
	if isNoRows(err) {
		return out, ErrNoRepository
	}
	return out, err
}

// ForksOf lists the repositories forked directly from a parent, by path (those in the trash are left out).
func (f *Forge) ForksOf(sc Scope, parent string, limit int) ([]ForkInfo, error) {
	var out []ForkInfo
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+forkCols+` FROM forge_repositories WHERE base_id = ? AND parent_id = ? AND path NOT LIKE ? ORDER BY path LIMIT `+strconv.Itoa(limit),
			q.Base(), parent, TrashPrefix+"%")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			fi, err := scanFork(rows)
			if err != nil {
				return err
			}
			out = append(out, fi)
		}
		return rows.Err()
	})
	return out, err
}

// CountForksOf counts the live forks of a parent.
func (f *Forge) CountForksOf(sc Scope, parent string) (int, error) {
	var n int
	err := f.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT count(*) FROM forge_repositories WHERE base_id = ? AND parent_id = ? AND path NOT LIKE ?`, q.Base(), parent, TrashPrefix+"%").Scan(&n)
	})
	return n, err
}

// RecordFork says a repository is a fork of a parent, at a commit.
func (f *Forge) RecordFork(sc Scope, child, parent, root, point, by string, now int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE forge_repositories SET parent_id = ?, root_id = ?, fork_point = ?, forked_by = ?, forked_at = ? WHERE base_id = ? AND id = ? AND parent_id = ''`,
			parent, root, point, by, now, q.Base(), child)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("%w: repository %s", ErrNoRepository, child)
		}
		return nil
	})
}

// ForksMadeBy counts the forks a person made since a time (Unix ms), in the Organization.
func (f *Forge) ForksMadeBy(sc Scope, by string, since int64) (int, error) {
	var n int
	err := f.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT count(*) FROM forge_repositories WHERE base_id = ? AND forked_by = ? AND forked_at >= ?`, q.Base(), by, since).Scan(&n)
	})
	return n, err
}

// ForksMadeSince counts every fork the Organization made since a time.
func (f *Forge) ForksMadeSince(sc Scope, since int64) (int, error) {
	var n int
	err := f.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT count(*) FROM forge_repositories WHERE base_id = ? AND forked_at >= ?`, q.Base(), since).Scan(&n)
	})
	return n, err
}

// SetAllowForks sets a repository's switch (-1 follows the default).
func (f *Forge) SetAllowForks(sc Scope, id string, v int) error {
	return f.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE forge_repositories SET allow_forks = ? WHERE base_id = ? AND id = ?`, v, q.Base(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("%w: repository %s", ErrNoRepository, id)
		}
		return nil
	})
}

// SetTemplate marks a repository as a template, or not.
func (f *Forge) SetTemplate(sc Scope, id string, on bool) error {
	return f.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE forge_repositories SET is_template = ? WHERE base_id = ? AND id = ?`, b2i(on), q.Base(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("%w: repository %s", ErrNoRepository, id)
		}
		return nil
	})
}

// ---- events ----

// ForgeEventRow is one thing a connection heard or did.
type ForgeEventRow struct {
	Seq                               int64
	Connection, Repository, Kind, Ref string
	Old, New, Outcome, Detail         string
	At                                int64
}

// AppendEvent records an event. The sequence number counts the Organization's events only, so that it says nothing of
// anyone else's activity.
func (f *Forge) AppendEvent(sc Scope, e ForgeEventRow) error {
	var err error
	for try := 0; try < 4; try++ {
		err = f.env.Do(sc, true, func(q *Q) error {
			_, err := q.Exec(`INSERT INTO forge_events(base_id, seq, connection_id, repository_id, kind, ref, old_sha, new_sha, outcome, detail, at)
				SELECT ?, COALESCE(MAX(seq), 0) + 1, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM forge_events WHERE base_id = ?`,
				q.Base(), e.Connection, e.Repository, e.Kind, e.Ref, e.Old, e.New, e.Outcome, e.Detail, e.At, q.Base())
			return err
		})
		if !IsConflict(err) {
			return err
		}
	}
	return err
}

// Events lists a connection's events, newest first. before is a sequence number to page from (0: the newest);
// repository filters when not empty.
func (f *Forge) Events(sc Scope, connection, repository string, before int64, limit int) ([]ForgeEventRow, error) {
	var out []ForgeEventRow
	err := f.env.Do(sc, false, func(q *Q) error {
		stmt := `SELECT seq, connection_id, repository_id, kind, ref, old_sha, new_sha, outcome, detail, at FROM forge_events WHERE base_id = ? AND connection_id = ?`
		args := []any{q.Base(), connection}
		if repository != "" {
			stmt += ` AND repository_id = ?`
			args = append(args, repository)
		}
		if before > 0 {
			stmt += ` AND seq < ?`
			args = append(args, before)
		}
		rows, err := q.Query(stmt+` ORDER BY seq DESC LIMIT `+strconv.Itoa(limit), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e ForgeEventRow
			if err := rows.Scan(&e.Seq, &e.Connection, &e.Repository, &e.Kind, &e.Ref, &e.Old, &e.New, &e.Outcome, &e.Detail, &e.At); err != nil {
				return err
			}
			out = append(out, e)
		}
		return rows.Err()
	})
	return out, err
}

// PruneEvents keeps a connection's newest keep events and drops those older than cutoff (Unix ms; 0 keeps by count
// only). It returns how many were removed.
func (f *Forge) PruneEvents(sc Scope, connection string, keep int, cutoff int64) (int64, error) {
	var removed int64
	err := f.env.Do(sc, true, func(q *Q) error {
		if keep > 0 {
			var cut sql.NullInt64
			err := q.QueryRow(`SELECT seq FROM forge_events WHERE base_id = ? AND connection_id = ? ORDER BY seq DESC LIMIT 1 OFFSET ?`, q.Base(), connection, keep-1).Scan(&cut)
			if err != nil && !isNoRows(err) {
				return err
			}
			if cut.Valid {
				res, err := q.Exec(`DELETE FROM forge_events WHERE base_id = ? AND connection_id = ? AND seq < ?`, q.Base(), connection, cut.Int64)
				if err != nil {
					return err
				}
				n, _ := res.RowsAffected()
				removed += n
			}
		}
		if cutoff > 0 {
			res, err := q.Exec(`DELETE FROM forge_events WHERE base_id = ? AND connection_id = ? AND at < ?`, q.Base(), connection, cutoff)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			removed += n
		}
		return nil
	})
	return removed, err
}

// ---- webhook deliveries seen ----

// SeeDelivery remembers a delivery of a connection by its key and reports whether it is new: a key remembered for
// longer than the window (forgetBefore, Unix ms) is new again, two servers seeing one at once get exactly one true, and
// the memory keeps at most max keys per connection (the oldest evicted first).
func (f *Forge) SeeDelivery(sc Scope, connection, key string, forgetBefore, at int64, max int) (bool, error) {
	var fresh bool
	err := f.env.Do(sc, true, func(q *Q) error {
		if _, err := q.Exec(`DELETE FROM forge_deliveries WHERE base_id = ? AND connection_id = ? AND delivery_id = ? AND at < ?`, q.Base(), connection, key, forgetBefore); err != nil {
			return err
		}
		res, err := q.Exec(`INSERT INTO forge_deliveries(base_id, connection_id, delivery_id, at) VALUES(?, ?, ?, ?) ON CONFLICT DO NOTHING`, q.Base(), connection, key, at)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		fresh = n > 0
		if !fresh {
			return nil
		}
		var have int
		if err := q.QueryRow(`SELECT count(*) FROM forge_deliveries WHERE base_id = ? AND connection_id = ?`, q.Base(), connection).Scan(&have); err != nil || have <= max {
			return err
		}
		keep := max - max/10
		_, err = q.Exec(`DELETE FROM forge_deliveries WHERE base_id = ? AND connection_id = ? AND at <= (
			SELECT at FROM forge_deliveries WHERE base_id = ? AND connection_id = ? ORDER BY at DESC LIMIT 1 OFFSET ?)`, q.Base(), connection, q.Base(), connection, keep)
		return err
	})
	return fresh, err
}

// LastDeliveryAt is when the connection last received a webhook delivery (Unix ms); false when none is on record.
func (f *Forge) LastDeliveryAt(sc Scope, connection string) (int64, bool, error) {
	var at sql.NullInt64
	err := f.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT MAX(at) FROM forge_deliveries WHERE base_id = ? AND connection_id = ?`, q.Base(), connection).Scan(&at)
	})
	return at.Int64, at.Valid, err
}

// PruneDeliveries forgets the Organization's deliveries older than cutoff (Unix ms).
func (f *Forge) PruneDeliveries(sc Scope, cutoff int64) (int64, error) {
	var n int64
	err := f.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`DELETE FROM forge_deliveries WHERE base_id = ? AND at < ?`, q.Base(), cutoff)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

// ---- old addresses ----

// AddRepoAlias records that a repository used to be at path (again: the newest wins).
func (f *Forge) AddRepoAlias(sc Scope, path, repoID string, at int64, by string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO repo_aliases(base_id, path, repo_id, created_at, created_by) VALUES(?,?,?,?,?)
			ON CONFLICT(base_id, path) DO UPDATE SET repo_id = excluded.repo_id, created_at = excluded.created_at, created_by = excluded.created_by`,
			q.Base(), path, repoID, at, by)
		return err
	})
}

// RepoAliasTarget returns the ID of the repository that used to be at path.
func (f *Forge) RepoAliasTarget(sc Scope, path string) (string, bool, error) {
	var id string
	err := f.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT repo_id FROM repo_aliases WHERE base_id = ? AND path = ?`, q.Base(), path).Scan(&id)
	})
	if isNoRows(err) {
		return "", false, nil
	}
	return id, err == nil, err
}

// DeleteRepoAliasesAt removes the alias at path: a repository has that address now.
func (f *Forge) DeleteRepoAliasesAt(sc Scope, path string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM repo_aliases WHERE base_id = ? AND path = ?`, q.Base(), path)
		return err
	})
}

// RepoAliasRow is one old address.
type RepoAliasRow struct {
	Path      string
	CreatedAt int64
	CreatedBy string
}

// RepoAliasesOf lists the old addresses of a repository, newest first.
func (f *Forge) RepoAliasesOf(sc Scope, repoID string) ([]RepoAliasRow, error) {
	var out []RepoAliasRow
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT path, created_at, created_by FROM repo_aliases WHERE base_id = ? AND repo_id = ? ORDER BY created_at DESC, path`, q.Base(), repoID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r RepoAliasRow
			if err := rows.Scan(&r.Path, &r.CreatedAt, &r.CreatedBy); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// ---- the trash ----

// TrashRow says who deleted a repository and when.
type TrashRow struct {
	RepoID         string
	DeletedAt      int64
	DeletedBy      string
	PurgeStartedAt int64
}

// RecordTrash notes that a repository was deleted (again: a later deletion of a restored repository replaces the note).
func (f *Forge) RecordTrash(sc Scope, repoID string, at int64, by string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO repo_trash(base_id, repo_id, deleted_at, deleted_by, purge_started_at) VALUES(?,?,?,?,0)
			ON CONFLICT(base_id, repo_id) DO UPDATE SET deleted_at = excluded.deleted_at, deleted_by = excluded.deleted_by, purge_started_at = 0`,
			q.Base(), repoID, at, by)
		return err
	})
}

// TrashRows returns the notes of every deleted repository of the Organization, by repository.
func (f *Forge) TrashRows(sc Scope) (map[string]TrashRow, error) {
	out := map[string]TrashRow{}
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT repo_id, deleted_at, deleted_by, purge_started_at FROM repo_trash WHERE base_id = ?`, q.Base())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r TrashRow
			if err := rows.Scan(&r.RepoID, &r.DeletedAt, &r.DeletedBy, &r.PurgeStartedAt); err != nil {
				return err
			}
			out[r.RepoID] = r
		}
		return rows.Err()
	})
	return out, err
}

// ClearTrash forgets the note of a repository (it was restored).
func (f *Forge) ClearTrash(sc Scope, repoID string) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM repo_trash WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID)
		return err
	})
}

// MarkPurgeStarted records that the permanent removal of a repository began, so that one that stopped half way is
// found and finished. A repository with no note gets one.
func (f *Forge) MarkPurgeStarted(sc Scope, repoID string, at int64) error {
	return f.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO repo_trash(base_id, repo_id, deleted_at, deleted_by, purge_started_at) VALUES(?,?,?,'',?)
			ON CONFLICT(base_id, repo_id) DO UPDATE SET purge_started_at = excluded.purge_started_at WHERE repo_trash.purge_started_at = 0`,
			q.Base(), repoID, at, at)
		return err
	})
}

// PurgingRepositories lists the Organization's repositories whose removal began and did not finish (a crash).
func (f *Forge) PurgingRepositories(sc Scope) ([]string, error) {
	var out []string
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT repo_id FROM repo_trash WHERE base_id = ? AND purge_started_at > 0 ORDER BY purge_started_at`, q.Base())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out = append(out, id)
		}
		return rows.Err()
	})
	return out, err
}

// repoOwnedScoped are the Organization tables whose rows belong to one repository and go with it; their statements
// name base_id.
var repoOwnedScoped = []string{"branch_rules", "branch_writers", "tag_rules", "repo_webhooks", "repo_pull_settings", "pull_counters", "pull_queue"}

// repoOwnedTables are the tables, not yet Organization tables, whose rows belong to one repository and go with it,
// named by the column that holds the repository's ID. The pull request tables are removed through their pull requests.
// The repository ID is one the Organization's own lookup gave, so these statements cannot reach another's rows.
var repoOwnedTables = []struct{ table, column string }{
	{"repo_mirrors", "repo_id"},
	{"imported_comments", "repo_id"}, {"imported_issues", "repo_id"}, {"repo_languages", "repo_id"}, {"repo_contributors", "repo_id"},
}

// pullChildTables hold a pull request's ID in pull_id.
var pullChildTables = []string{"pull_people", "pull_revisions", "pull_runs", "pull_reviews", "pull_comments", "pull_viewed"}

// RepoOwnedTables names the tables DeleteRepoRows clears, so a test can check that every table that holds a
// repository's ID is either here or accounted for.
func RepoOwnedTables() []string {
	out := make([]string, 0, len(repoOwnedTables)+len(pullChildTables)+3)
	for _, t := range repoOwnedTables {
		out = append(out, t.table)
	}
	out = append(out, repoOwnedScoped...)
	out = append(out, "repo_hook_deliveries")
	return append(append(out, pullChildTables...), "pull_requests", "ssh_keys", "repo_aliases")
}

// DeleteRepoRows removes a trashed repository's own rows (rules, keys, hooks, mirrors, pull requests and their
// children) and, last, the repository row and its trash note. It refuses a repository that is not in the trash. Every
// statement can run again: removal that stopped half way is finished by running it once more.
func (f *Forge) DeleteRepoRows(sc Scope, repoID string) (bool, error) {
	var removed bool
	err := f.env.Do(sc, true, func(q *Q) error {
		// The repository must be this Organization's, and in the trash, before anything of its goes.
		var path string
		err := q.QueryRow(`SELECT path FROM forge_repositories WHERE base_id = ? AND id = ?`, q.Base(), repoID).Scan(&path)
		if isNoRows(err) {
			_, err = q.Exec(`DELETE FROM repo_trash WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID)
			return err
		}
		if err != nil {
			return err
		}
		if !strings.HasPrefix(path, TrashPrefix) {
			return nil
		}
		for _, c := range pullChildTables {
			if _, err := q.Exec(`DELETE FROM `+c+` WHERE base_id = ? AND pull_id IN (SELECT id FROM pull_requests WHERE base_id = ? AND repo_id = ?)`, q.Base(), q.Base(), repoID); err != nil {
				return err
			}
		}
		if _, err := q.Exec(`DELETE FROM pull_requests WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID); err != nil {
			return err
		}
		if _, err := q.Exec(`DELETE FROM repo_hook_deliveries WHERE base_id = ? AND hook_id IN (SELECT id FROM repo_webhooks WHERE base_id = ? AND repo_id = ?)`, q.Base(), q.Base(), repoID); err != nil {
			return err
		}
		for _, t := range repoOwnedScoped {
			if _, err := q.Exec(`DELETE FROM `+t+` WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID); err != nil {
				return err
			}
		}
		for _, t := range repoOwnedTables {
			if _, err := q.Exec(`DELETE FROM `+t.table+` WHERE `+t.column+` = ?`, repoID); err != nil {
				return err
			}
		}
		if _, err := q.Exec(`DELETE FROM ssh_keys WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID); err != nil {
			return err
		}
		if _, err := q.Exec(`DELETE FROM repo_aliases WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID); err != nil {
			return err
		}
		res, err := q.Exec(`DELETE FROM forge_repositories WHERE base_id = ? AND id = ? AND path LIKE ?`, q.Base(), repoID, TrashPrefix+"%")
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		removed = n > 0
		_, err = q.Exec(`DELETE FROM repo_trash WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID)
		return err
	})
	return removed, err
}

// ErrRepositoryCeiling is what making a repository gives when the Organization has as many as its limits allow.
var ErrRepositoryCeiling = errors.New("the Organization has as many repositories as its limits allow")

// RepositoryRoom says whether the Organization may have one more live repository: with no ceiling (the default) it
// may; with one, it may while it has fewer. The count is the Organization's own.
func (f *Forge) RepositoryRoom(sc Scope) (max int, err error) {
	err = f.env.Do(sc, false, func(q *Q) error {
		var have int
		e := q.QueryRow(`SELECT max_repos FROM base_limits WHERE base_id = ?`, q.Base()).Scan(&max)
		if isNoRows(e) || (e == nil && max == 0) {
			return nil
		}
		if e != nil {
			return e
		}
		if e := q.QueryRow(`SELECT count(*) FROM forge_repositories WHERE base_id = ? AND path NOT LIKE ?`, q.Base(), TrashPrefix+"%").Scan(&have); e != nil {
			return e
		}
		if have >= max {
			return ErrRepositoryCeiling
		}
		return nil
	})
	return max, err
}

// Package store keeps forge connections, repositories, events and webhook
// deliveries in the engine's database (tables forge_connections,
// forge_repositories, forge_events and forge_deliveries, schema 26), one
// code path for SQLite and PostgreSQL.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/ids"
	istore "github.com/jk-magic-creations/launchway/internal/store"
)

// DB is what the store needs of a database: the engine's Database satisfies
// it.
type DB interface {
	Exec(ctx context.Context, q string, a ...any) (sql.Result, error)
	Query(ctx context.Context, q string, a ...any) (*sql.Rows, error)
	QueryRow(ctx context.Context, q string, a ...any) *sql.Row
}

// Errors of the store; test with errors.Is.
var (
	ErrNotFound = forge.ErrNotFound
	ErrExists   = forge.ErrExists
)

// Store is the forge's tables. Every method acts for the Organization the context belongs to (Database.ScopeOf): the
// one the request was routed to, or the default one while there is only one. The statements are in internal/store.
type Store struct {
	db    DB
	rows  *istore.Forge
	scope func(ctx context.Context) istore.Scope
	now   func() time.Time
	// ReplayWindow is how long a delivery is remembered (DefaultReplayWindow when 0), and MaxDeliveries how many a
	// connection keeps (DefaultMaxDeliveries when 0): the oldest go first.
	// CloneFor, when set, says the clone addresses of a repository (by path) in the Organization; false: the stored ones.
	CloneFor      func(ctx context.Context, sc istore.Scope, path string) (forge.CloneAddresses, bool)
	ReplayWindow  time.Duration
	MaxDeliveries int
}

// Replay memory: kept in the database, so every server replica shares it, and bounded in time and in size.
const (
	DefaultReplayWindow  = 7 * 24 * time.Hour
	DefaultMaxDeliveries = 50000
)

// Hosted is what a database must give the store beside statements: the Git hosting rows of the wall and the way to name
// the Organization of a context (the engine's Database does).
type Hosted interface {
	ForgeRows() *istore.Forge
	ScopeOf(ctx context.Context) istore.Scope
}

// New makes a store over a database.
func New(db DB) *Store {
	h, ok := db.(Hosted)
	if !ok {
		panic("the forge store needs a database that hosts the Git hosting rows (the engine's Database does)")
	}
	return &Store{db: db, rows: h.ForgeRows(), scope: h.ScopeOf, now: time.Now}
}

// SetClock replaces the clock; for tests.
func (s *Store) SetClock(now func() time.Time) { s.now = now }

func ms(t time.Time) int64     { return t.UnixMilli() }
func fromMS(v int64) time.Time { return time.UnixMilli(v).UTC() }

// Scope is the Organization the work of ctx is for.
func (s *Store) Scope(ctx context.Context) istore.Scope { return s.scope(ctx) }

// Rows is the store the statements are in, for the packages that act on a repository's own rows.
func (s *Store) Rows() *istore.Forge { return s.rows }

// nf turns the store's not-found into the forge's, naming the thing asked for.
func nf(err error, what string) error {
	if errors.Is(err, istore.ErrNotFound) || errors.Is(err, istore.ErrNoRepository) {
		return fmt.Errorf("%w: %s", ErrNotFound, what)
	}
	return err
}

func mapConn(c istore.ConnectionRow) forge.Connection {
	out := forge.Connection{ID: c.ID, Name: c.Name, Kind: forge.Kind(c.Kind), BaseURL: c.BaseURL, Events: forge.EventMode(c.Events), Enabled: c.Enabled,
		AuthKind: c.AuthKind, AppRef: c.AppRef, UploadURL: c.UploadURL, CreatedAt: fromMS(c.CreatedAt), UpdatedAt: fromMS(c.UpdatedAt)}
	out.Credential.Env, out.Credential.File = c.CredEnv, c.CredFile
	out.WebhookSecret.Env, out.WebhookSecret.File = c.WebhookEnv, c.WebhookFile
	if c.Owners != "" {
		out.Owners = strings.Split(c.Owners, ",")
	}
	return out
}

func authKind(k string) string {
	if k == "" {
		return "token"
	}
	return k
}

// CreateConnection validates and stores a connection, giving it an ID.
func (s *Store) CreateConnection(ctx context.Context, c forge.Connection, by string) (forge.Connection, error) {
	if err := c.Validate(); err != nil {
		return c, err
	}
	c.ID = ids.New("con")
	now := s.now()
	c.CreatedAt, c.UpdatedAt = now.UTC(), now.UTC()
	err := s.rows.CreateConnection(s.scope(ctx), istore.ConnectionRow{ID: c.ID, Name: c.Name, Kind: string(c.Kind), BaseURL: c.BaseURL,
		CredEnv: c.Credential.Env, CredFile: c.Credential.File, Events: string(c.Events), Enabled: c.Enabled, CreatedAt: ms(now), UpdatedAt: ms(now), CreatedBy: by,
		AuthKind: authKind(c.AuthKind), AppRef: c.AppRef, Owners: strings.Join(c.Owners, ","), WebhookEnv: c.WebhookSecret.Env, WebhookFile: c.WebhookSecret.File,
		UploadURL: c.UploadURL})
	if errors.Is(err, istore.ErrConflict) {
		return forge.Connection{}, fmt.Errorf("%w: a connection named %q", ErrExists, c.Name)
	}
	if err != nil {
		return forge.Connection{}, err
	}
	return c, nil
}

// Connection returns a connection by ID.
func (s *Store) Connection(ctx context.Context, id string) (forge.Connection, error) {
	c, err := s.rows.Connection(s.scope(ctx), id)
	if err != nil {
		return forge.Connection{}, nf(err, "connection "+id)
	}
	return mapConn(c), nil
}

// ConnectionByName returns a connection by its name.
func (s *Store) ConnectionByName(ctx context.Context, name string) (forge.Connection, error) {
	c, err := s.rows.ConnectionByName(s.scope(ctx), name)
	if err != nil {
		return forge.Connection{}, nf(err, fmt.Sprintf("connection %q", name))
	}
	return mapConn(c), nil
}

// Connections lists every connection, oldest first.
func (s *Store) Connections(ctx context.Context) ([]forge.Connection, error) {
	rows, err := s.rows.Connections(s.scope(ctx))
	if err != nil {
		return nil, err
	}
	var out []forge.Connection
	for _, c := range rows {
		out = append(out, mapConn(c))
	}
	return out, nil
}

// SetEnabled turns a connection on or off. Turning one off keeps its data.
func (s *Store) SetEnabled(ctx context.Context, id string, on bool) error {
	return nf(s.rows.SetConnectionEnabled(s.scope(ctx), id, on, ms(s.now())), "connection "+id)
}

// DeleteConnection removes a connection that has no repositories.
func (s *Store) DeleteConnection(ctx context.Context, id string) error {
	n, err := s.rows.DeleteConnection(s.scope(ctx), id)
	if err != nil {
		return nf(err, "connection "+id)
	}
	if n > 0 {
		return fmt.Errorf("%w: the connection still has %d repositories; remove them first", forge.ErrInvalid, n)
	}
	return nil
}

// mapRepo is mapRepo for the Organization of ctx: when CloneFor says where the Organization's own clone addresses are,
// those are the ones shown, whatever the row stored (a row stores the address the server was reached at when it was made,
// which is the default Organization's host).
func (s *Store) mapRepo(ctx context.Context, r istore.RepositoryRow) (forge.Repository, string) {
	out, project := mapRepo(r)
	if s.CloneFor != nil {
		if c, ok := s.CloneFor(ctx, s.scope(ctx), r.Path); ok {
			out.Clone = c
		}
	}
	return out, project
}

func mapRepo(r istore.RepositoryRow) (forge.Repository, string) {
	out := forge.Repository{ID: r.ID, Connection: r.ConnectionID, Home: r.Home, Name: r.Name, Path: r.Path, DefaultBranch: r.DefaultBranch,
		Visibility: forge.Visibility(r.Visibility), Archived: r.Archived, Mirror: r.Mirror, CreatedAt: fromMS(r.CreatedAt), UpdatedAt: fromMS(r.UpdatedAt)}
	out.Clone.HTTPS, out.Clone.SSH = r.CloneHTTPS, r.CloneSSH
	return out, r.Project
}

func repoRow(r forge.Repository, project string, now time.Time) istore.RepositoryRow {
	return istore.RepositoryRow{ID: r.ID, ConnectionID: r.Connection, Home: r.Home, Name: r.Name, Path: r.Path, Project: project, DefaultBranch: r.DefaultBranch,
		Visibility: string(r.Visibility), Archived: r.Archived, Mirror: r.Mirror, CloneHTTPS: r.Clone.HTTPS, CloneSSH: r.Clone.SSH, CreatedAt: ms(now), UpdatedAt: ms(now)}
}

// PutRepository stores a repository of a connection, creating it or, when the
// connection already has one at that path, updating it. project names the
// watched project it stands for ("" if none). It returns the stored row.
func (s *Store) PutRepository(ctx context.Context, r forge.Repository, project string) (forge.Repository, error) {
	if r.Visibility == "" {
		r.Visibility = forge.Private
	}
	// Only a watched plain Git project may keep the short host:path SSH address; a hosted repository's is a URL.
	validate := r.Validate
	if c, err := s.Connection(ctx, r.Connection); err == nil && c.Kind == forge.KindPlain {
		validate = r.ValidateWatched
	}
	if err := validate(); err != nil {
		return r, err
	}
	if r.Name == "" {
		r.Name = r.Path[strings.LastIndex(r.Path, "/")+1:]
	}
	now := s.now()
	r.UpdatedAt = now.UTC()
	r.ID = ids.New("rep")
	got, err := s.rows.PutRepository(s.scope(ctx), repoRow(r, project, now))
	if err != nil {
		return r, err
	}
	out, _ := s.mapRepo(ctx, got)
	return out, nil
}

// Repository returns a repository by ID.
func (s *Store) Repository(ctx context.Context, id string) (forge.Repository, error) {
	r, err := s.rows.Repository(s.scope(ctx), id)
	if err != nil {
		return forge.Repository{}, nf(err, "repository "+id)
	}
	out, _ := s.mapRepo(ctx, r)
	return out, nil
}

// RepositoryByPath finds a repository by connection and path.
func (s *Store) RepositoryByPath(ctx context.Context, connection, path string) (forge.Repository, error) {
	r, err := s.rows.RepositoryByPath(s.scope(ctx), connection, path)
	if err != nil {
		return forge.Repository{}, nf(err, "repository "+path)
	}
	out, _ := s.mapRepo(ctx, r)
	return out, nil
}

// RepositoryOfProject finds the repository that stands for a watched project.
func (s *Store) RepositoryOfProject(ctx context.Context, project string) (forge.Repository, error) {
	r, err := s.rows.RepositoryOfProject(s.scope(ctx), project)
	if err != nil {
		return forge.Repository{}, nf(err, "no repository for project "+project)
	}
	out, _ := s.mapRepo(ctx, r)
	return out, nil
}

// Repositories lists a connection's repositories ("" for all), by path.
func (s *Store) Repositories(ctx context.Context, connection string) ([]forge.Repository, error) {
	rows, err := s.rows.Repositories(s.scope(ctx), connection)
	if err != nil {
		return nil, err
	}
	var out []forge.Repository
	for _, r := range rows {
		x, _ := s.mapRepo(ctx, r)
		out = append(out, x)
	}
	return out, nil
}

// Event is one thing a connection heard or did, kept so that "why did this
// push not start a run?" has an answer.
type Event struct {
	Seq        int64
	Connection string
	Repository string
	Kind       forge.EventKind
	Ref        string
	Old, New   string
	Outcome    string // started, ignored, error, ...
	Detail     string
	At         time.Time
}

// AppendEvent records an event.
func (s *Store) AppendEvent(ctx context.Context, e Event) error {
	if e.At.IsZero() {
		e.At = s.now()
	}
	return s.rows.AppendEvent(s.scope(ctx), istore.ForgeEventRow{Connection: e.Connection, Repository: e.Repository, Kind: string(e.Kind), Ref: e.Ref,
		Old: e.Old, New: e.New, Outcome: e.Outcome, Detail: clip(e.Detail, 4000), At: ms(e.At)})
}

// Events lists a connection's events, newest first. before is a sequence
// number to page from (0: the newest); repository filters when not empty.
func (s *Store) Events(ctx context.Context, connection, repository string, before int64, limit int) ([]Event, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.rows.Events(s.scope(ctx), connection, repository, before, limit)
	if err != nil {
		return nil, err
	}
	var out []Event
	for _, e := range rows {
		out = append(out, Event{Seq: e.Seq, Connection: e.Connection, Repository: e.Repository, Kind: forge.EventKind(e.Kind), Ref: e.Ref, Old: e.Old, New: e.New,
			Outcome: e.Outcome, Detail: e.Detail, At: fromMS(e.At)})
	}
	return out, nil
}

// PruneEvents keeps a connection's newest keep events and drops older ones
// than maxAge (a zero maxAge keeps by count only). It returns how many were
// removed.
func (s *Store) PruneEvents(ctx context.Context, connection string, keep int, maxAge time.Duration) (int64, error) {
	var cutoff int64
	if maxAge > 0 {
		cutoff = ms(s.now().Add(-maxAge))
	}
	return s.rows.PruneEvents(s.scope(ctx), connection, keep, cutoff)
}

// SeeDelivery remembers a webhook delivery of a connection by its key and
// reports whether it is new, so a replay is ignored. A key remembered for
// longer than the replay window is new again. Two servers seeing the same
// delivery at once: exactly one gets true. The memory is bounded: a
// connection keeps at most MaxDeliveries keys, the oldest evicted first.
func (s *Store) SeeDelivery(ctx context.Context, connection, delivery string) (bool, error) {
	if connection == "" || delivery == "" {
		return false, fmt.Errorf("%w: a delivery needs a connection and an ID", forge.ErrInvalid)
	}
	win := s.ReplayWindow
	if win <= 0 {
		win = DefaultReplayWindow
	}
	limit := s.MaxDeliveries
	if limit <= 0 {
		limit = DefaultMaxDeliveries
	}
	return s.rows.SeeDelivery(s.scope(ctx), connection, clip(delivery, 200), ms(s.now().Add(-win)), ms(s.now()), limit)
}

// PruneDeliveries forgets deliveries older than maxAge.
func (s *Store) PruneDeliveries(ctx context.Context, maxAge time.Duration) (int64, error) {
	return s.rows.PruneDeliveries(s.scope(ctx), ms(s.now().Add(-maxAge)))
}

func affected(res sql.Result, err error, what string) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: %s", ErrNotFound, what)
	}
	return nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

func isUnique(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "23505") || strings.Contains(msg, "duplicate key")
}

// CleanAddress removes any user name and password from a Git address and
// splits it into the field it belongs in. A local path has no address to
// show people.
func CleanAddress(raw string) (https, ssh string) {
	u, err := url.Parse(raw)
	if err == nil && u.Host != "" {
		u.User = nil
		u.RawQuery, u.Fragment = "", ""
		switch u.Scheme {
		case "http", "https":
			return u.String(), ""
		case "ssh":
			return "", u.String()
		}
		return "", ""
	}
	// scp-like: git@host:path
	if i := strings.Index(raw, "@"); i > 0 && strings.Contains(raw[i:], ":") && !strings.Contains(raw, "://") && !strings.HasPrefix(raw, "/") {
		return "", raw[i+1:]
	}
	return "", ""
}

// IsUnique reports whether a database error is a violated uniqueness rule.
func IsUnique(err error) bool { return isUnique(err) }

// DB returns the database the store works on.
func (s *Store) DB() DB { return s.db }

package work

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/ids"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Querier is what the statements that have not moved into internal/store need of a database or a transaction.
type Querier interface {
	Exec(ctx context.Context, q string, a ...any) (sql.Result, error)
	Query(ctx context.Context, q string, a ...any) (*sql.Rows, error)
	QueryRow(ctx context.Context, q string, a ...any) *sql.Row
}

// Tx is a transaction bound to one Organization: it was begun for it, and says which.
type Tx interface {
	Querier
	Commit() error
	Rollback() error
	// BoundScope is the Organization the transaction was begun for. The store joins its own statements to the transaction
	// only for that Organization (store.Env.Bind).
	BoundScope() store.Scope
}

// Database starts transactions, says which database it is and which Organization the work of a context is for. A transaction
// is begun FOR an Organization and stays bound to it (docs/development/the-wall.md, "One binding per transaction"): on
// PostgreSQL the Organization travels with its first statement, and a database that cannot do that refuses.
type Database interface {
	Querier
	BeginTx(ctx context.Context, sc store.Scope) (Tx, error)
	Postgres() bool
	ScopeOf(ctx context.Context) store.Scope
}

// DB is the handle the work package's own statements run on: a transaction or a read handle, bound to the Organization of
// the call. The statements of the tables behind the wall are the store's, reached with W; a statement of a table that has not
// moved yet is run on the handle itself and, when it names a table behind the wall, binds Base to its base_id.
type DB interface {
	Querier
	// W is the work tables of the Organization the handle is bound to (internal/store).
	W() *store.WorkTx
	// Base is that Organization's identifier, for a statement that has not moved into the store.
	Base() string
}

// bound is a Querier with the work tables of one Organization beside it.
type bound struct {
	Querier
	w    *store.WorkTx
	base string
}

func (b bound) W() *store.WorkTx { return b.w }
func (b bound) Base() string     { return b.base }

// ctxTx lets a transaction of the work package carry the store's statements: the store's Tx has no context in its calls, so
// the one the transaction was begun with is used.
type ctxTx struct {
	ctx context.Context
	Tx
}

func (t ctxTx) Exec(q string, a ...any) (sql.Result, error) { return t.Tx.Exec(t.ctx, q, a...) }
func (t ctxTx) Query(q string, a ...any) (*sql.Rows, error) { return t.Tx.Query(t.ctx, q, a...) }
func (t ctxTx) QueryRow(q string, a ...any) store.Row       { return t.Tx.QueryRow(t.ctx, q, a...) }

// Store is the work tables.
type Store struct {
	db       Database
	env      *store.Env
	now      func() time.Time
	chains   Chains
	mu       sync.Mutex
	cache    map[scoped]cached
	hook     Hook
	inboxed  func(ctx context.Context, who, by, kind, itemID, text string)
	closed   map[string]map[string]bool // the states that end work, for each Organization (by its base_id)
	prefixes map[scoped]string
}

// scoped is a work scope inside one Organization: the key of what is remembered for a moment.
type scoped struct {
	base string
	sc   Scope
}

type cached struct {
	eff   *Effective
	until time.Time
}

// cacheFor is how long resolved settings are reused.
const cacheFor = 5 * time.Second

// New makes a store. env is the store's environment (internal/store): every statement of the tables behind the wall runs
// through it, for the Organization the context of the call is for (Database.ScopeOf).
func New(db Database, env *store.Env) *Store { return &Store{db: db, env: env, now: time.Now} }

// SetClock replaces the clock, for tests.
func (s *Store) SetClock(now func() time.Time) { s.now = now }

// Now is the store's time.
func (s *Store) Now() time.Time { return s.now() }

// baseOf is the Organization the work of ctx is for; with several on and none resolved there is none and the store refuses it.
func (s *Store) baseOf(ctx context.Context) store.Scope { return s.db.ScopeOf(ctx) }

// rd is the handle for a read outside any transaction of the caller: each store statement is its own call for the
// Organization of ctx (on PostgreSQL its own transaction, which sets the Organization first), and a statement of a table that
// has not moved goes straight to the database.
func (s *Store) rd(ctx context.Context) DB {
	sc := s.baseOf(ctx)
	return bound{Querier: s.db, w: s.env.WorkOf(sc), base: string(sc.ID())}
}

// isNoRows is "there is no such row" however it was said: by the database, or by the store, which answers the same for a row of
// another Organization.
func isNoRows(err error) bool {
	return errors.Is(err, sql.ErrNoRows) || errors.Is(err, store.ErrNotFound)
}

// tx runs f in one transaction for the Organization of ctx, retried a few times when another writer got there first.
func (s *Store) tx(ctx context.Context, f func(DB) error) error {
	sc := s.baseOf(ctx)
	if !sc.Valid() {
		return store.ErrNotFound
	}
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		var t Tx
		if t, err = s.db.BeginTx(ctx, sc); err != nil {
			return err
		}
		var held *store.ScopedTx
		if held, err = s.env.Bind(ctxTx{ctx, t}, sc, nil); err == nil {
			if err = f(bound{Querier: t, w: s.env.WorkIn(held), base: string(sc.ID())}); err == nil {
				if err = t.Commit(); err == nil {
					return nil
				}
			} else {
				_ = t.Rollback()
			}
		} else {
			_ = t.Rollback()
		}
		if !s.retryable(err) {
			return err
		}
		time.Sleep(time.Duration(attempt+1) * 15 * time.Millisecond)
	}
	return err
}

// retryable: a unique violation or serialization failure.
func (s *Store) retryable(err error) bool {
	if err == nil || errors.Is(err, ErrInvalid) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrConflict) {
		return false
	}
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "deadlock") || strings.Contains(m, "serialize") || strings.Contains(m, "could not serialize") || strings.Contains(m, "database is locked")
}

func newID(prefix string) string { return ids.New(prefix) }

// forUpdate is the clause that locks a row on PostgreSQL (SQLite's transaction
// already holds the write lock).
func (s *Store) forUpdate() string {
	if s.db.Postgres() {
		return " FOR UPDATE"
	}
	return ""
}

// derivePrefix makes a prefix from a scope's name: SHOP for acme/shop-api.
func derivePrefix(sc Scope) string {
	name := sc.ID
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range strings.ToUpper(name) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
		if b.Len() >= 5 {
			break
		}
	}
	if b.Len() == 0 {
		switch sc.Kind {
		case ScopeOrganization:
			return "WING"
		case ScopeInstallation:
			return "BASE"
		}
		return "WORK"
	}
	return b.String()
}

// ensureScope makes the scope's record, with a prefix nobody else has.
func (s *Store) ensureScope(ctx context.Context, tx DB, sc Scope) error {
	has, err := tx.W().ScopeHas(sc.Kind, sc.ID)
	if err != nil || has {
		return err
	}
	base := derivePrefix(sc)
	prefix := base
	for i := 2; ; i++ {
		taken, err := tx.W().ScopePrefixCount(prefix)
		if err != nil {
			return err
		}
		if taken == 0 {
			break
		}
		prefix = fmt.Sprintf("%s%d", base, i)
	}
	return tx.W().ScopeAdd(sc.Kind, sc.ID, prefix, ms(s.now()))
}

// Prefix returns the prefix of a scope's refs (making the scope's record if
// it has none yet).
func (s *Store) Prefix(ctx context.Context, sc Scope) (string, error) {
	key := scoped{string(s.baseOf(ctx).ID()), sc}
	s.mu.Lock()
	if p, ok := s.prefixes[key]; ok {
		s.mu.Unlock()
		return p, nil
	}
	s.mu.Unlock()
	p, err := s.prefixUncached(ctx, sc)
	if err == nil {
		s.mu.Lock()
		if s.prefixes == nil {
			s.prefixes = map[scoped]string{}
		}
		s.prefixes[key] = p
		s.mu.Unlock()
	}
	return p, err
}

// prefixIn is Prefix reading through db (a transaction, when one is open).
func (s *Store) prefixIn(ctx context.Context, db DB, sc Scope) (string, error) {
	key := scoped{db.Base(), sc}
	s.mu.Lock()
	if p, ok := s.prefixes[key]; ok {
		s.mu.Unlock()
		return p, nil
	}
	s.mu.Unlock()
	p, err := db.W().ScopePrefix(sc.Kind, sc.ID)
	if isNoRows(err) {
		if err = s.ensureScope(ctx, db, sc); err == nil {
			p, err = db.W().ScopePrefix(sc.Kind, sc.ID)
		}
	}
	if err == nil {
		s.mu.Lock()
		if s.prefixes == nil {
			s.prefixes = map[scoped]string{}
		}
		s.prefixes[key] = p
		s.mu.Unlock()
	}
	return p, err
}

func (s *Store) prefixUncached(ctx context.Context, sc Scope) (string, error) {
	p, err := s.rd(ctx).W().ScopePrefix(sc.Kind, sc.ID)
	if isNoRows(err) {
		if err := s.tx(ctx, func(tx DB) error { return s.ensureScope(ctx, tx, sc) }); err != nil {
			return "", err
		}
		p, err = s.rd(ctx).W().ScopePrefix(sc.Kind, sc.ID)
	}
	return p, err
}

// ScopeOfPrefix finds the scope a prefix belongs to.
func (s *Store) ScopeOfPrefix(ctx context.Context, prefix string) (Scope, error) {
	kind, id, err := s.rd(ctx).W().ScopeByPrefix(strings.ToUpper(prefix))
	if isNoRows(err) {
		return Scope{}, notFound("no project has the prefix " + prefix)
	}
	return Scope{Kind: kind, ID: id}, err
}

// allocate gives the next number of a scope.
func (s *Store) allocate(ctx context.Context, tx DB, sc Scope) (int, error) {
	if err := s.ensureScope(ctx, tx, sc); err != nil {
		return 0, err
	}
	n, err := tx.W().ScopeNext(sc.Kind, sc.ID, true)
	if err != nil {
		return 0, err
	}
	if err := tx.W().ScopeSetNext(sc.Kind, sc.ID, n+1); err != nil {
		return 0, err
	}
	return n, nil
}

// reserve makes the next number of a scope at least n (for an import that
// keeps the numbers it came with).
func (s *Store) reserve(ctx context.Context, tx DB, sc Scope, n int) error {
	if err := s.ensureScope(ctx, tx, sc); err != nil {
		return err
	}
	return tx.W().ScopeReserve(sc.Kind, sc.ID, n)
}

// Event is one entry of an item's history.
type Event struct {
	Seq       int64          `json:"seq"`
	ItemID    string         `json:"item_id,omitempty"`
	At        string         `json:"at"`
	Actor     string         `json:"actor"`
	ActorKind string         `json:"actor_kind"`
	Via       string         `json:"via,omitempty"`
	Kind      string         `json:"kind"`
	Data      map[string]any `json:"data,omitempty"`
}

// event appends to an item's history; at is the time (0 is now).
func (s *Store) event(ctx context.Context, tx DB, itemID string, a Actor, kind string, at int64, data map[string]any) error {
	if at == 0 {
		at = ms(s.now())
	}
	raw := "{}"
	if len(data) > 0 {
		b, _ := json.Marshal(data)
		raw = string(b)
	}
	if a.Kind == "" {
		a.Kind = KindPerson
	}
	_, err := tx.Exec(ctx, `INSERT INTO work_events(item_id, at, actor, actor_kind, via, kind, data) VALUES(?,?,?,?,?,?,?)`,
		itemID, at, a.Name, a.Kind, a.Via, kind, raw)
	return err
}

// History is an item's events, oldest first, a page at a time.
func (s *Store) History(ctx context.Context, itemID string, after int64, limit int) ([]Event, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.Query(ctx, `SELECT seq, at, actor, actor_kind, via, kind, data FROM work_events WHERE item_id = ? AND seq > ? ORDER BY seq LIMIT ?`, itemID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		var at int64
		var raw string
		if err := rows.Scan(&e.Seq, &at, &e.Actor, &e.ActorKind, &e.Via, &e.Kind, &raw); err != nil {
			return nil, err
		}
		e.ItemID, e.At = itemID, iso(at)
		_ = json.Unmarshal([]byte(raw), &e.Data)
		out = append(out, e)
	}
	return out, rows.Err()
}

// DB exposes the database the store uses, for tests and the importers that
// read the archive's tables.
func (s *Store) DB() Querier { return s.db }

// BeginTx starts a transaction for the Organization of ctx, for the importers and tests that write many rows at once. With
// none, it is store.ErrNotFound.
func (s *Store) BeginTx(ctx context.Context) (Tx, error) {
	sc := s.baseOf(ctx)
	if !sc.Valid() {
		return nil, store.ErrNotFound
	}
	return s.db.BeginTx(ctx, sc)
}

// queryAll runs a query and scans every row with scan. The rows are closed and
// checked before it returns, so the caller may run other queries straight away
// (a SQLite connection cannot interleave them).
func queryAll[T any](ctx context.Context, db Querier, scan func(scanner) (T, error), q string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// scanString scans a one-column row.
func scanString(r scanner) (string, error) {
	var s string
	err := r.Scan(&s)
	return s, err
}

// scanScope scans a (scope kind, scope id) row.
func scanScope(r scanner) (Scope, error) {
	var sc Scope
	err := r.Scan(&sc.Kind, &sc.ID)
	return sc, err
}

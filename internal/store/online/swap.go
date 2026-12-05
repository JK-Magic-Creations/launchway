package online

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// KeyKind says which constraint the swap puts on the new index.
type KeyKind string

const (
	PrimaryKey KeyKind = "primary key"
	Unique     KeyKind = "unique"
)

// SwapSpec changes a table's primary key (or one unique constraint) to other columns, in the order given, with no long lock: the
// unique index on the new columns is built first with writes going on, and the constraint is then switched to it in one short
// transaction.
type SwapSpec struct {
	Table   string
	Columns []string // the new key, in order
	Kind    KeyKind  // default PrimaryKey
	// Name is the new constraint's name (default <table>_pkey for a primary key, <table>_<columns>_key for a unique constraint).
	Name string
	// Replaces is the unique constraint the swap drops (Unique only; a primary key's is found in the catalog). Empty adds the
	// constraint and drops none.
	Replaces string
	Index    IndexSpec // attempts and backoff of the build; its table, name and columns are filled in here
	Lock     LockPolicy
}

func (s SwapSpec) kind() KeyKind {
	if s.Kind == "" {
		return PrimaryKey
	}
	return s.Kind
}

func (s SwapSpec) name() string {
	switch {
	case s.Name != "":
		return s.Name
	case s.kind() == PrimaryKey:
		return shortName(s.Table, "pkey")
	}
	return shortName(s.Table, joinCols(s.Columns), "key")
}

// IndexName is the name of the index the swap builds before it takes the constraint over.
func (s SwapSpec) IndexName() string { return shortName(s.Table, joinCols(s.Columns), "key_new") }

// Statements are the texts the swap runs, in order: the one thing hashed into the migration's checksum.
func (s SwapSpec) Statements() ([]string, error) {
	idx := s.Index
	idx.Table, idx.Name, idx.Columns, idx.Unique = s.Table, s.IndexName(), s.Columns, true
	build, err := idx.Statement()
	if err != nil {
		return nil, err
	}
	t, err := ident(s.Table)
	if err != nil {
		return nil, err
	}
	n, err := ident(s.name())
	if err != nil {
		return nil, err
	}
	i, _ := ident(s.IndexName())
	drop := ""
	switch {
	case s.kind() == PrimaryKey:
		drop = "DROP CONSTRAINT <current primary key>, "
	case s.Replaces != "":
		r, err := ident(s.Replaces)
		if err != nil {
			return nil, err
		}
		drop = "DROP CONSTRAINT " + r + ", "
	}
	return []string{build, fmt.Sprintf("ALTER TABLE %s %sADD CONSTRAINT %s %s USING INDEX %s", t, drop, n, strings.ToUpper(string(s.kind())), i)}, nil
}

// SwapResult says what SwapKey did.
type SwapResult struct {
	AlreadyDone bool          // the key was the new one already
	Index       IndexResult   // the build
	NotNull     time.Duration // making the key's columns NOT NULL, if any were not
	Tries       int           // tries the swap transaction needed to get its lock
	Swap        time.Duration // the swap transaction, from its start to its commit
}

// KeyColumns returns the columns of a table's primary key (name "" for the primary key) or of the named constraint, in key order.
func KeyColumns(ctx context.Context, db *sql.DB, table, constraint string) (name string, cols []string, err error) {
	q := `SELECT c.conname, a.attname FROM pg_constraint c
		CROSS JOIN LATERAL unnest(c.conkey) WITH ORDINALITY AS k(attnum, ord)
		JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.attnum
		WHERE c.conrelid = to_regclass($1) AND `
	args := []any{table}
	if constraint == "" {
		q += `c.contype = 'p'`
	} else {
		q += `c.conname = $2 AND c.contype IN ('p', 'u')`
		args = append(args, constraint)
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY k.ord`, args...)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var col string
		if err := rows.Scan(&name, &col); err != nil {
			return "", nil, err
		}
		cols = append(cols, col)
	}
	return name, cols, rows.Err()
}

// SwapKey changes the key as the spec says and can be run again after any failure. It is done when the constraint is on the
// new columns; before that it builds the unique index (or finds it built, or drops it invalid and builds it again), makes the
// key's columns NOT NULL the safe way if they are not, and runs the swap transaction under the lock policy. The swap drops the
// old constraint and attaches the new one USING INDEX in one transaction, so the table is never without a key. A table that
// another table's foreign key points at cannot have its key dropped: that is an error that says so, and nothing changed.
func SwapKey(ctx context.Context, db *sql.DB, s SwapSpec) (SwapResult, error) {
	var res SwapResult
	if _, err := s.Statements(); err != nil {
		return res, err
	}
	name := s.name()
	var cur string
	var curCols []string
	var err error
	if s.kind() == PrimaryKey {
		cur, curCols, err = KeyColumns(ctx, db, s.Table, "")
	} else {
		cur, curCols, err = KeyColumns(ctx, db, s.Table, name)
	}
	if err != nil {
		return res, err
	}
	if equalCols(curCols, s.Columns) {
		res.AlreadyDone = true
		return res, nil
	}
	if s.kind() == PrimaryKey && cur == "" {
		return res, fmt.Errorf("online: table %s has no primary key to swap; add the key as a unique index and attach it", s.Table)
	}
	started := time.Now()
	for _, c := range s.Columns {
		r, err := SetNotNull(ctx, db, s.Table, c, s.Lock)
		if err != nil {
			return res, err
		}
		_ = r
	}
	res.NotNull = time.Since(started)
	idx := s.Index
	idx.Table, idx.Name, idx.Columns, idx.Unique = s.Table, s.IndexName(), s.Columns, true
	if res.Index, err = BuildIndex(ctx, db, idx); err != nil {
		return res, err
	}
	t, _ := ident(s.Table)
	n, _ := ident(name)
	i, _ := ident(s.IndexName())
	drop := ""
	switch {
	case s.kind() == PrimaryKey:
		old, _ := ident(cur)
		drop = "DROP CONSTRAINT " + old + ", "
	case s.Replaces != "":
		r, _ := ident(s.Replaces)
		drop = "DROP CONSTRAINT IF EXISTS " + r + ", "
	}
	res.Tries, res.Swap, err = withLock(ctx, db, s.Lock, "switching the key of "+s.Table, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s %sADD CONSTRAINT %s %s USING INDEX %s`, t, drop, n, strings.ToUpper(string(s.kind())), i))
		return err
	})
	if sqlState(err) == stateDependent {
		return res, fmt.Errorf("online: the key of %s cannot be dropped while a foreign key of another table depends on it; the swap changed nothing: %w", s.Table, err)
	}
	if errors.Is(err, ErrGaveUp) {
		return res, err
	}
	return res, err
}

func equalCols(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

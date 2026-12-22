package data

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data/internal/dbq"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// ErrIndexMismatch means an index of the name a .partitioned.sql file builds, or of the name the runner gives a partition's
// index, exists with another definition (another table, other columns or order, unique, a predicate, expressions, another
// method or operator class). The runner never skips a step on a name alone; the index is the operator's to look at.
var ErrIndexMismatch = errors.New("data: an index of that name exists with another definition")

// ErrNotPartitioned means a .partitioned.sql file names a table that is not partitioned, or a partition of it is itself
// partitioned.
var ErrNotPartitioned = errors.New("data: the table of a .partitioned.sql file is not partitioned one level deep")

// maxIdentifier is the longest name PostgreSQL keeps, in bytes: a longer one is cut short without an error.
const maxIdentifier = 63

// partitionedIndex is the one statement of a .partitioned.sql file: CREATE INDEX name ON schema.table (column, ...).
type partitionedIndex struct {
	name, schema, table string
	columns             []string
}

// partitionedForm is the one form of the statement of a .partitioned.sql file, matched against its words joined by single
// spaces: the keywords in any case, plain lower-case names (never quoted, so the name the runner reads is the name PostgreSQL
// would), the schema always named, plain columns, an optional semicolon.
func partitionedForm() *regexp.Regexp {
	const name = `[a-z_][a-z0-9_]*`
	return regexp.MustCompile(`^(?i:create) (?i:index) (` + name + `) (?i:on) (` + name + `) \. (` + name + `) \( (` + name + `(?: , ` + name + `)*) \)(?: ;)?$`)
}

// partitionedWords splits the text into words, the marks ( ) , . ; and comments that start with two dashes; any other character
// (a quote, a block comment, an operator) stands alone, and the form then refuses it.
func partitionedWords() *regexp.Regexp {
	return regexp.MustCompile(`--[^\n]*|[(),.;]|[A-Za-z0-9_]+|\S`)
}

// parsePartitionedIndex reads the one statement of a .partitioned.sql file. The runner builds its statements from what it
// reads here and from the catalogue, never from the text of the file; so it reads only one form and refuses every other.
func parsePartitionedIndex(sql string) (partitionedIndex, error) {
	words := slices.DeleteFunc(partitionedWords().FindAllString(sql, -1), func(w string) bool { return strings.HasPrefix(w, "--") })
	m := partitionedForm().FindStringSubmatch(strings.Join(words, " "))
	if m == nil {
		return partitionedIndex{}, errors.New("a .partitioned.sql file holds exactly CREATE INDEX name ON schema.table (column, ...), with plain lower-case names and no other statement")
	}
	ix := partitionedIndex{name: m[1], schema: m[2], table: m[3], columns: strings.Split(m[4], " , ")}
	for _, n := range append([]string{ix.name, ix.schema, ix.table}, ix.columns...) {
		if len(n) > maxIdentifier {
			return partitionedIndex{}, fmt.Errorf("the name %s is longer than the %d bytes PostgreSQL keeps", n, maxIdentifier)
		}
	}
	return ix, nil
}

// childIndexName is the name the runner gives the index it builds on a partition for the index of the partitioned table: the
// partition's name and the index's, cut to fit, and eight hexadecimal digits of a hash of the two, so the name is the same on
// every run, never longer than PostgreSQL keeps, and different for different pairs even where the names cut are the same.
func childIndexName(partition, index string) string {
	sum := sha256.Sum256([]byte(partition + "\x00" + index))
	suffix := "_" + hex.EncodeToString(sum[:4])
	base := partition + "_" + index
	limit := maxIdentifier - len(suffix)
	if len(base) > limit {
		base = base[:limit]
		for !utf8.ValidString(base) {
			base = base[:len(base)-1]
		}
	}
	return base + suffix
}

// quoted is a schema-qualified name, each part quoted by the driver.
func quoted(parts ...string) string { return pgx.Identifier(parts).Sanitize() }

// keyList is the columns of an index, each quoted by the driver, between parentheses.
func keyList(columns []string) string {
	q := make([]string, len(columns))
	for i, c := range columns {
		q[i] = quoted(c)
	}
	return "(" + strings.Join(q, ", ") + ")"
}

// partitioned builds the index of one .partitioned.sql file.
type partitioned struct {
	conn        *pgx.Conn
	q           *dbq.Queries
	ix          partitionedIndex
	step        func(what string) error
	lockTimeout string // the session's lock timeout, in milliseconds, which a concurrent step lifts and then puts back
}

// applyPartitioned builds the index of a .partitioned.sql file and records the file once the index of the partitioned table is
// valid. The steps are: the index of the partitioned table, made with ONLY (it holds no rows and is invalid until every
// partition's index is attached); then, for each partition that has no index attached to it, an index built CONCURRENTLY with
// the same keys, then attached; then the partitions are read again, until none is left without one (a partition made after the
// index of the partitioned table exists gets its own index from PostgreSQL). A step already done is skipped only when the index
// there is verified to be the same as the file's; one of the same name and another definition is ErrIndexMismatch. An invalid
// index left on a partition by a build that stopped half way is dropped concurrently and built again. A run that waited too
// long for a lock, or was ended to break a deadlock, is tried again from the start, every step it finished being skipped.
func applyPartitioned(ctx context.Context, conn *pgx.Conn, m Migration, sc *scripts, retries int) error {
	ix, err := parsePartitionedIndex(m.SQL)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidMigration, err)
	}
	if ix.schema != m.Source {
		return fmt.Errorf("%w: the index is on %s.%s, outside the schema %s of its source", ErrInvalidMigration, ix.schema, ix.table, m.Source)
	}
	start := sc.clock.Now()
	p := &partitioned{conn: conn, q: dbq.New(conn), ix: ix, step: sc.step, lockTimeout: sc.lockTimeout}
	for attempt := 1; ; attempt++ {
		err = p.build(ctx)
		if !lockLost(err) || attempt > retries {
			break
		}
		if werr := wait.For(ctx, "a lock held by another transaction to be released", wait.Jitter(wait.Backoff(attempt, 100*time.Millisecond, 2*time.Second))); werr != nil {
			return classify(ctx, werr)
		}
	}
	if err != nil {
		return classify(ctx, err)
	}
	return classify(ctx, record(ctx, conn, m, sc.clock.Now().Sub(start)))
}

// exec runs one statement the runner made, then the step hook a test may set.
func (p *partitioned) exec(ctx context.Context, what, sql string) error {
	if _, err := p.conn.Exec(ctx, sql, pgx.QueryExecModeSimpleProtocol); err != nil {
		return err
	}
	if p.step != nil {
		return p.step(what)
	}
	return nil
}

func (p *partitioned) build(ctx context.Context) error {
	kinds, err := p.q.TableKind(ctx, dbq.TableKindParams{SchemaName: p.ix.schema, TableName: p.ix.table})
	if err != nil {
		return err
	}
	if len(kinds) != 1 || kinds[0] != "p" {
		return fmt.Errorf("%w: %s.%s", ErrNotPartitioned, p.ix.schema, p.ix.table)
	}
	parent, err := p.verified(ctx, p.ix.schema, p.ix.name, p.ix.table, true)
	if err != nil {
		return err
	}
	if parent == nil {
		if err = p.exec(ctx, "parent", "CREATE INDEX "+quoted(p.ix.name)+" ON ONLY "+quoted(p.ix.schema, p.ix.table)+" USING btree "+keyList(p.ix.columns)); err != nil {
			return err
		}
	}
	if err = p.cover(ctx); err != nil {
		return err
	}
	return p.complete(ctx)
}

// cover builds and attaches an index on every partition that has none attached, reading the partitions again until none is
// left: one made during the run is found on the next reading.
func (p *partitioned) cover(ctx context.Context) error {
	done := map[string]bool{}
	for {
		parts, err := p.partitions(ctx)
		if err != nil {
			return err
		}
		left := slices.DeleteFunc(parts, func(r dbq.PartitionsOfRow) bool { return r.AttachedIndex != "" })
		if len(left) == 0 {
			return nil
		}
		for _, part := range left {
			key := part.SchemaName + "." + part.TableName
			if done[key] {
				return fmt.Errorf("%w: the index attached to %s is gone", ErrIndexMismatch, key)
			}
			done[key] = true
			if err = p.partition(ctx, part); err != nil {
				return err
			}
		}
	}
}

func (p *partitioned) partitions(ctx context.Context) ([]dbq.PartitionsOfRow, error) {
	parts, err := p.q.PartitionsOf(ctx, dbq.PartitionsOfParams{IndexName: p.ix.name, SchemaName: p.ix.schema, TableName: p.ix.table})
	if err != nil {
		return nil, err
	}
	for _, part := range parts {
		if part.Kind != "r" {
			return nil, fmt.Errorf("%w: the partition %s.%s is not a plain table", ErrNotPartitioned, part.SchemaName, part.TableName)
		}
	}
	return parts, nil
}

// partition builds the index of one partition, unless a valid one of the same definition is there, and attaches it.
func (p *partitioned) partition(ctx context.Context, part dbq.PartitionsOfRow) error {
	child := childIndexName(part.TableName, p.ix.name)
	have, err := p.verified(ctx, part.SchemaName, child, part.TableName, false)
	if err != nil {
		return err
	}
	if have != nil && !have.IsValid {
		if err = p.concurrently(ctx, "drop "+part.TableName, "DROP INDEX CONCURRENTLY "+quoted(part.SchemaName, child)); err != nil {
			return err
		}
		have = nil
	}
	if have == nil {
		if err = p.concurrently(ctx, "build "+part.TableName, "CREATE INDEX CONCURRENTLY "+quoted(child)+" ON "+quoted(part.SchemaName, part.TableName)+" USING btree "+keyList(p.ix.columns)); err != nil {
			return err
		}
	}
	err = p.exec(ctx, "attach "+part.TableName, "ALTER INDEX "+quoted(p.ix.schema, p.ix.name)+" ATTACH PARTITION "+quoted(part.SchemaName, child))
	if err == nil {
		return nil
	}
	return p.detached(ctx, part, child, err)
}

// detached handles an attachment that failed: when the table is no longer a partition (it was detached while its index was
// built), the index the run built for it is dropped, so the table keeps nothing of the run; otherwise the failure stands.
func (p *partitioned) detached(ctx context.Context, part dbq.PartitionsOfRow, child string, failure error) error {
	parts, err := p.partitions(ctx)
	if err != nil {
		return errors.Join(failure, err)
	}
	if slices.ContainsFunc(parts, func(r dbq.PartitionsOfRow) bool {
		return r.SchemaName == part.SchemaName && r.TableName == part.TableName
	}) {
		return failure
	}
	return p.concurrently(ctx, "drop "+part.TableName, "DROP INDEX CONCURRENTLY IF EXISTS "+quoted(part.SchemaName, child))
}

// whole makes the index of the partitioned table again, without ONLY, when the table has no partition left, under a lock that
// keeps one from being made meanwhile, and says whether it did. An index made with ONLY while the table had partitions stays
// invalid once they are all gone, as there is no partition's index left to attach to it (one made with ONLY on a table that has no
// partition is valid at once); made whole on a table with no partition, it is valid and builds nothing. What it made is
// checked as every step's is: valid by complete, and verified on the next run.
func (p *partitioned) whole(ctx context.Context) (made bool, err error) {
	tx, err := p.conn.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() {
		if !made {
			err = errors.Join(err, rollback(ctx, tx))
		}
	}()
	// The lock a DROP INDEX takes, and one making or attaching a partition waits for.
	if _, err = tx.Exec(ctx, "LOCK TABLE "+quoted(p.ix.schema, p.ix.table)+" IN ACCESS EXCLUSIVE MODE"); err != nil {
		return false, err
	}
	n, err := dbq.New(tx).PartitionCount(ctx, dbq.PartitionCountParams{SchemaName: p.ix.schema, TableName: p.ix.table})
	if err != nil || n > 0 {
		return false, err
	}
	if _, err = tx.Exec(ctx, "DROP INDEX "+quoted(p.ix.schema, p.ix.name)); err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, "CREATE INDEX "+quoted(p.ix.name)+" ON "+quoted(p.ix.schema, p.ix.table)+" USING btree "+keyList(p.ix.columns)); err != nil {
		return false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return false, err
	}
	made = true
	if p.step != nil {
		return true, p.step("whole")
	}
	return true, nil
}

// liftLockTimeout and putLockTimeout set the session's lock timeout around a concurrent step.
const (
	liftLockTimeout = "SELECT set_config('lock_timeout', '0', false)"
	putLockTimeout  = "SELECT set_config('lock_timeout', $1, false)"
)

// concurrently runs a step built CONCURRENTLY with no lock timeout, then puts the session's back. Such a step waits, by design,
// for every transaction older than it, anywhere in the database, and blocks no other session while it waits: under the lock
// timeout a long transaction elsewhere (a backup, say) would make it give up, leave an invalid index and build it again from the
// start, as often as it is tried. Its one blocking lock, on the table, is the share update exclusive lock that ordinary reads
// and writes do not conflict with. When the lock timeout cannot be put back (the run's context ended during the step), the
// connection is closed: no later statement runs on a session left without a lock timeout.
func (p *partitioned) concurrently(ctx context.Context, what, sql string) (err error) {
	if _, err = p.conn.Exec(ctx, liftLockTimeout); err != nil {
		return err
	}
	defer func() {
		_, perr := p.conn.Exec(ctx, putLockTimeout, p.lockTimeout)
		if perr == nil {
			return
		}
		err = errors.Join(err, perr, p.conn.Close(ctx))
	}()
	return p.exec(ctx, what, sql)
}

// verified is the index of the name in the schema, or nil when there is none, checked to be the file's index on the table:
// the index of the partitioned table itself when parent is set. Any difference is ErrIndexMismatch.
func (p *partitioned) verified(ctx context.Context, schema, name, table string, parent bool) (*dbq.IndexDefinitionRow, error) {
	rows, err := p.q.IndexDefinition(ctx, dbq.IndexDefinitionParams{SchemaName: schema, IndexName: name})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	d := rows[0]
	if d.TableSchema != schema || d.TableName != table || d.IsPartitioned != parent || d.IsUnique || d.HasPredicate ||
		d.HasExpressions || d.Method != "btree" || !d.IsPlain || !slices.Equal(d.Columns, p.ix.columns) {
		return nil, fmt.Errorf("%w: %s.%s", ErrIndexMismatch, schema, name)
	}
	return &d, nil
}

// complete checks, from the catalogue, that the index of the partitioned table is valid. PostgreSQL marks it valid when the
// last partition's index is attached; a partition detached while it had none leaves every remaining one attached and the
// index still invalid, so one attachment is made again, which makes PostgreSQL check the index once more. With no partition
// left at all, there is nothing to attach: the index is made again whole (whole). Either way it is checked once more.
func (p *partitioned) complete(ctx context.Context) error {
	for again := false; ; again = true {
		rows, err := p.q.IndexDefinition(ctx, dbq.IndexDefinitionParams{SchemaName: p.ix.schema, IndexName: p.ix.name})
		if err != nil {
			return err
		}
		if len(rows) == 1 && rows[0].IsValid {
			return nil
		}
		if again {
			return fmt.Errorf("%w: %s.%s", ErrInvalidIndex, p.ix.schema, p.ix.name)
		}
		parts, err := p.partitions(ctx)
		if err != nil {
			return err
		}
		if len(parts) == 0 {
			if _, err = p.whole(ctx); err != nil {
				return err
			}
			continue
		}
		part := parts[0]
		if err = p.exec(ctx, "attach "+part.TableName, "ALTER INDEX "+quoted(p.ix.schema, p.ix.name)+" ATTACH PARTITION "+quoted(part.SchemaName, part.AttachedIndex)); err != nil {
			return err
		}
	}
}

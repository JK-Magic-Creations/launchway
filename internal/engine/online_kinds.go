package engine

// Migration kinds. Every migration up to 94 is of the first kind and runs as it always did; the other two are for work on tables that
// are too big to change while holding a lock for the whole of it.
//
//   - startup: statements run in the one transaction of the migration, where migrations run, before the server serves. The kind of
//     every migration written so far, and of every small additive change still.
//   - online: the migration's own statements (often none) run in its transaction as before, and then named steps run OUTSIDE it, one
//     at a time, while servers serve: build an index concurrently, switch a key to an index that exists, add a constraint NOT VALID
//     and validate it, set NOT NULL from a validated check, fill a column in bounded batches. A step is idempotent and resumable;
//     its progress is a row of migration_jobs, and exactly one server runs it at a time (a lease with a fence).
//   - contract: an online migration that removes what older builds needed (the old key, a column they read). Its steps run only
//     when the migrations it needs are complete and no server below its schema is connected, and when it is complete it raises
//     the database's minimum code schema: it is recorded as breaking for older builds, and only then.
//
// A migration declares its kind by the list it is in: migrationList (migrations_list.go) holds startup migrations; onlineList
// (online_list.go) holds online and contract ones, each written as an onlineMigration with its steps. The schema version is the number
// of the newest migration whose transaction part has been applied; whether its steps are done is asked of the jobs
// (Engine.OnlineDone), and what readiness says is "running" until they are.
//
// SQLite has no concurrent builds and its tables are small: a step declares its SQLite form (SQLite, statements run in the
// migration's own transaction), and the migration is complete when that transaction commits.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/store/online"
)

// The kinds, as the ledger records them.
const (
	kindOnline   = "online"
	kindContract = "contract"
)

// onlineStep is one step of an online or contract migration.
type onlineStep struct {
	Name   string
	RunsAs string   // online.RunsAsOwner (DDL: the role that owns the table) or online.RunsAsApp (batched writes)
	Tables []string // the tables the step changes: an owner step needs the role to own them
	// Text is what the step runs on PostgreSQL, statement by statement, and Version is changed whenever the Go that runs it changes
	// in a way the text does not show. Both are hashed into the migration's checksum, so editing a shipped step is refused like
	// editing a shipped statement.
	Text    []string
	Version string
	// SQLite is the step's simple form: statements run in the migration's transaction on SQLite (empty: nothing to do there).
	SQLite string
	// Backfill steps declare their batch bound, for the lint (online.MaxBatchRows at most).
	Backfill bool
	Batch    int
	// NeedsNoOlder holds the step until no server that does not know this migration is running, as a contract does: the step checks
	// what servers write (validating a constraint over a column the backfill filled), and a server that does not write the column
	// would keep failing it.
	NeedsNoOlder bool
	// made is set by the constructors (online_steps.go): a step written by hand has its text and its bounds unchecked, and is refused
	// when the migration is registered.
	made bool
	run  func(ctx context.Context, r *online.Env) error
}

// onlineMigration is a migration of the online or contract kind.
type onlineMigration struct {
	kind   string // kindOnline or kindContract
	compat compat
	sql    string // the transaction part (may be empty): ordinary statements, run before the steps are queued
	steps  []onlineStep
	// needs, for a contract migration, are the online migrations whose steps must be complete before it starts.
	needs []int
}

// listedOnline is one line of onlineList.
type listedOnline struct {
	schema int
	m      onlineMigration
}

// mergeOnline puts the online migrations among the startup ones, in number order, as the list assembleMigrations checks.
func mergeOnline(plain []listedMigration, on []listedOnline) []listedMigration {
	out := append([]listedMigration(nil), plain...)
	for _, o := range on {
		out = append(out, listedMigration{o.schema, migration{o.m.compat, o.m.sql}})
	}
	// A stable insertion sort by number: the lists are short, and a number listed twice stays for assembleMigrations to refuse.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].schema < out[j-1].schema; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// indexOnline maps each online migration's number to it, refusing what cannot work.
func indexOnline(on []listedOnline) map[int]*onlineMigration {
	out := map[int]*onlineMigration{}
	numbers := map[int]bool{}
	for i := range on {
		numbers[on[i].schema] = true
	}
	for i := range on {
		m := &on[i].m
		n := on[i].schema
		switch {
		case n <= schemaHardening:
			panic(fmt.Sprintf("internal/engine/online_list.go: migration %d is online, and the jobs table and its support exist from migration %d", n, schemaHardening+1))
		case out[n] != nil:
			panic(fmt.Sprintf("internal/engine/online_list.go: migration %d is listed twice", n))
		case m.kind != kindOnline && m.kind != kindContract:
			panic(fmt.Sprintf("internal/engine/online_list.go: migration %d has kind %q", n, m.kind))
		case m.kind == kindContract && m.compat != breaking:
			panic(fmt.Sprintf("internal/engine/online_list.go: migration %d is a contract migration and must be breaking", n))
		case m.kind == kindContract && len(m.needs) == 0:
			panic(fmt.Sprintf("internal/engine/online_list.go: migration %d is a contract migration and must say which online migrations it needs", n))
		case len(m.steps) == 0:
			panic(fmt.Sprintf("internal/engine/online_list.go: migration %d has no steps: a migration with none is a startup migration", n))
		}
		seen := map[string]bool{}
		for _, s := range m.steps {
			if s.Name == "" || seen[s.Name] || strings.Contains(s.Name, ":") {
				panic(fmt.Sprintf("internal/engine/online_list.go: migration %d has a step named %q twice or badly", n, s.Name))
			}
			seen[s.Name] = true
			if !s.made {
				panic(fmt.Sprintf("internal/engine/online_list.go: migration %d step %s was not made by a constructor of online_steps.go: its text and its bounds are not checked", n, s.Name))
			}
			if s.RunsAs != online.RunsAsOwner && s.RunsAs != online.RunsAsApp {
				panic(fmt.Sprintf("internal/engine/online_list.go: migration %d step %s runs as %q", n, s.Name, s.RunsAs))
			}
		}
		for _, d := range m.needs {
			if d >= n {
				panic(fmt.Sprintf("internal/engine/online_list.go: migration %d needs %d, which does not come before it", n, d))
			}
			if !numbers[d] {
				panic(fmt.Sprintf("internal/engine/online_list.go: migration %d needs %d, which is not an online migration (it would wait for ever: a startup migration has no steps to finish)", n, d))
			}
		}
		out[n] = m
	}
	return out
}

// onlineByNumber is the online and contract migrations of this build, by number.
var onlineByNumber = indexOnline(onlineList)

// onlineOf returns the online migration at number n (1-based), or nil for a startup one.
func onlineOf(n int) *onlineMigration { return onlineByNumber[n] }

// kindOf is the kind of migration n as the ledger records it.
func kindOf(n int) string {
	if m := onlineOf(n); m != nil {
		return m.kind
	}
	return kindStartup
}

// onlineChecksum is the checksum of an online or contract migration on the database in use: the rendered statements of its own
// transaction, then its kind, what it needs, and each step in order with its name, who runs it, its version and the statements it
// runs on this database. A startup migration is hashed as before (migrationChecksum), so nothing already pinned changes.
func onlineChecksum(pg bool, number int, m *onlineMigration) string {
	h := sha256.New()
	h.Write([]byte(render(pg, migrations[number-1].sql)))
	fmt.Fprintf(h, "\n-- kind: %s\n-- needs: %v\n", m.kind, m.needs)
	for _, s := range m.steps {
		fmt.Fprintf(h, "-- step: %s runs_as=%s version=%s needs_no_older=%v\n", s.Name, s.RunsAs, s.Version, s.NeedsNoOlder)
		if pg {
			for _, t := range s.Text {
				fmt.Fprintf(h, "%s;\n", t)
			}
		} else {
			fmt.Fprintf(h, "%s\n", render(false, s.SQLite))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

package data

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data/internal/dbq"
)

// ErrAhead means the database holds a removing migration this build does not know: a newer build has taken away something this
// build may still read, so this build must not run on it.
var ErrAhead = errors.New("data: the schema is ahead of this build")

// removingPrefix starts the name of a removing migration: NNNN_contract_name.sql.
const removingPrefix = "contract_"

// Removing says the migration is a removing one (NNNN_contract_name.sql): it takes away or tightens what an older build may still
// use, so it is applied after the rollout of the build that no longer needs it, by MigrateConfig.Removing. The migration check holds
// every file to the kind its name declares (tools/migcheck: drop, rename, expand-tightens, removing-shape).
func (m Migration) Removing() bool { return strings.HasPrefix(m.Name, removingPrefix) }

// SourceVersion is how far one source of migrations is: the highest number this build has and the highest the database holds.
type SourceVersion struct {
	Source   string
	Build    int32
	Database int32
}

// SchemaState is what CheckSchema found.
type SchemaState struct {
	// Versions are the sources this build has, in the order they apply.
	Versions []SourceVersion
	// Ahead are the expanding migrations the database holds and this build does not know, as source/NNNN_name: a newer build added
	// them. This build runs on such a schema (it only gained what this build does not read), which is what lets a rollout start
	// new servers while older ones still serve, and lets an operator go back to the previous build.
	Ahead []string
	// Left are the sources the ledger of migrations records and this build has no migration of, by name: a module that left the
	// build, or one a newer build added. It is an inference from the ledger alone: the check does not look for the schema, its
	// tables or its rows in the database, so a schema that was dropped by hand while its rows stayed in the ledger is named as well.
	// The schema of a source is presumed to be still there; nothing removes it, and this only says the build does not serve it.
	Left []string
	// Waiting are the removing migrations of this build that are not applied yet, as source/NNNN_name: they wait for the job after
	// the rollout, and nothing this build reads depends on them.
	Waiting []string
}

// String names the versions, and what is ahead or waiting, for a log line or an operator's check.
func (s SchemaState) String() string {
	parts := make([]string, 0, len(s.Versions))
	for _, v := range s.Versions {
		parts = append(parts, fmt.Sprintf("%s: build %04d, database %04d", v.Source, v.Build, v.Database))
	}
	out := strings.Join(parts, "; ")
	if len(s.Ahead) > 0 {
		out += "; ahead of this build (expanding only): " + strings.Join(s.Ahead, ", ")
	}
	if len(s.Left) > 0 {
		out += "; sources recorded in the ledger of migrations that this build does not have, their schemas presumably left behind (kept, not removed): " + strings.Join(s.Left, ", ")
	}
	if len(s.Waiting) > 0 {
		out += "; removing migrations waiting for the job after the rollout: " + strings.Join(s.Waiting, ", ")
	}
	return out
}

// CheckSchema checks, for a server about to start (and for its readiness), that the database fits this build, and says how. It
// refuses, naming the versions:
//   - ErrBehind: an expanding migration of this build is not applied (run `server migrate` before this build);
//   - ErrAhead: the database holds a removing migration this build does not know (a newer build removed something);
//   - ErrChanged, ErrOutOfOrder, ErrInvalidMigration: an applied migration was edited, or the files are broken.
//
// A source of the ledger that the build has no migration of is named as a schema presumably left behind (SchemaState.Left, read from
// the ledger, not from the database's schemas): reported, never removed.
//
// It accepts, and reports in SchemaState, expanding migrations ahead of the build and this build's own removing migrations that
// wait for the job after the rollout: migrations run before the rollout (expanding) and after it (removing), so both are normal
// while a rollout is under way.
func (p *Pool) CheckSchema(ctx context.Context, sources ...Source) (SchemaState, error) {
	files, err := Load(append([]Source{KernelSource()}, sources...)...)
	if err != nil {
		return SchemaState{}, err
	}
	var rows []applied
	err = p.InTx(ctx, TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx DBTX) (err error) {
		rows, err = readLedger(ctx, dbq.New(tx))
		return err
	})
	if err != nil {
		return SchemaState{}, err
	}
	return judgeSchema(files, rows)
}

// Migrated says whether the ledger of migrations holds the migration of the source with the name (without its number). A part whose work
// must wait for a removing migration asks it, because the removing ones run when the servers of the older build have stopped.
func (p *Pool) Migrated(ctx context.Context, source, name string) (found bool, err error) {
	err = p.InTx(ctx, TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx DBTX) (err error) {
		found, err = MigratedIn(ctx, tx, source, name)
		return err
	})
	return found, err
}

// MigratedIn is Pool.Migrated in a transaction that is open already, for a caller that must not wait for a second connection.
func MigratedIn(ctx context.Context, tx DBTX, source, name string) (bool, error) {
	rows, err := readLedger(ctx, dbq.New(tx))
	return slices.ContainsFunc(rows, func(r applied) bool { return r.Source == source && r.Name == name }), err
}

// UnfinishedReleaseError is the refusal of a build whose expanding migration follows removing ones that have not run: the release that brought
// those was rolled out and not finished, or was skipped. CheckSchema gives it with ErrBehind.
type UnfinishedReleaseError struct {
	// Migration is the expanding migration that is not applied, and Held the removing ones before it that have not run.
	Migration string
	Held      []string
	Versions  string
}

func (e *UnfinishedReleaseError) Error() string {
	return fmt.Sprintf("%s is not applied, and it follows %s, which have not run (%s): the release that brought those must be finished before this build starts. Stop every server of an older build, run `server migrate -removing -older-builds-stopped`, and start this build again",
		e.Migration, strings.Join(e.Held, " and "), e.Versions)
}

// judgeSchema compares the files of the build with the ledger; see CheckSchema.
func judgeSchema(files []Migration, rows []applied) (SchemaState, error) {
	state := SchemaState{Versions: versions(files, rows)}
	known := map[string]bool{}
	sources := map[string]bool{}
	for _, m := range files {
		known[fmt.Sprintf("%s/%d", m.Source, m.Version)] = true
		sources[m.Source] = true
	}
	for _, r := range rows {
		if !sources[r.Source] && !slices.Contains(state.Left, r.Source) {
			state.Left = append(state.Left, r.Source)
			slices.Sort(state.Left)
		}
		if known[fmt.Sprintf("%s/%d", r.Source, r.Version)] {
			continue
		}
		name := fmt.Sprintf("%s/%04d_%s", r.Source, r.Version, r.Name)
		if strings.HasPrefix(r.Name, removingPrefix) {
			return state, fmt.Errorf("%w: the database holds %s, a removing migration this build does not know (%s): run the newer build",
				ErrAhead, name, state.versionsOf(r.Source))
		}
		state.Ahead = append(state.Ahead, name)
	}
	pending, err := plan(files, rows, false)
	if err != nil {
		return state, err
	}
	held := map[string][]string{}
	for _, m := range pending {
		name := fmt.Sprintf("%s/%04d_%s", m.Source, m.Version, m.Name)
		switch {
		case m.Removing():
			held[m.Source] = append(held[m.Source], name)
			state.Waiting = append(state.Waiting, name)
		case len(held[m.Source]) > 0:
			return state, fmt.Errorf("%w: %w", ErrBehind, &UnfinishedReleaseError{Migration: name, Held: held[m.Source], Versions: state.versionsOf(m.Source)})
		default:
			return state, fmt.Errorf("%w: %s is not applied (%s): run `server migrate` before this build", ErrBehind, name, state.versionsOf(m.Source))
		}
	}
	return state, nil
}

// versions lists each source of the build with its highest number in the files and in the ledger.
func versions(files []Migration, rows []applied) []SourceVersion {
	var out []SourceVersion
	at := map[string]int{}
	for _, m := range files {
		i, ok := at[m.Source]
		if !ok {
			i = len(out)
			at[m.Source] = i
			out = append(out, SourceVersion{Source: m.Source})
		}
		out[i].Build = max(out[i].Build, m.Version)
	}
	for _, r := range rows {
		if i, ok := at[r.Source]; ok {
			out[i].Database = max(out[i].Database, r.Version)
		}
	}
	return out
}

func (s SchemaState) versionsOf(source string) string {
	for _, v := range s.Versions {
		if v.Source == source {
			return fmt.Sprintf("this build has %s up to %04d, the database holds up to %04d", source, v.Build, v.Database)
		}
	}
	return "this build has no migrations of " + source
}

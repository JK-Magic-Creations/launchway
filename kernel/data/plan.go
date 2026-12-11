package data

import (
	"errors"
	"fmt"
)

// Why the runner refuses to go on. Each wraps a sentence that names the migration.
var (
	// ErrChanged means a migration that was applied has a different checksum now: a past migration was edited.
	// Fix the change with a new migration; never edit one that has run.
	ErrChanged = errors.New("data: an applied migration has changed")
	// ErrMissing means the ledger holds a migration the files no longer have.
	ErrMissing = errors.New("data: an applied migration is missing")
	// ErrOutOfOrder means a migration that has not been applied has a lower number than one that has: it was
	// added behind the ledger's back (a merge, a renumber).
	ErrOutOfOrder = errors.New("data: a migration was added behind the ledger")
	// ErrBehind means the schema lacks migrations this build expects.
	ErrBehind = errors.New("data: the schema is behind this build")
)

// applied is one row of the ledger as the plan reads it.
type applied struct {
	Source   string
	Version  int32
	Name     string
	Checksum string
}

// plan compares the migrations in the files with the ledger and returns the ones still to apply, in order. With
// strict it also refuses ledger rows the files do not have: the migrator must know everything that ran. Without
// it those rows are left alone, because an older build may run on a schema a newer one has migrated.
func plan(files []Migration, rows []applied, strict bool) ([]Migration, error) {
	byKey := map[string]Migration{}
	for _, m := range files {
		byKey[fmt.Sprintf("%s/%d", m.Source, m.Version)] = m
	}
	highest := map[string]int32{}
	for _, r := range rows {
		m, ok := byKey[fmt.Sprintf("%s/%d", r.Source, r.Version)]
		switch {
		case !ok && strict:
			return nil, fmt.Errorf("%w: %s %04d_%s is in the ledger but not in the files", ErrMissing, r.Source, r.Version, r.Name)
		case !ok:
			continue
		case m.Checksum != r.Checksum || m.Name != r.Name:
			return nil, fmt.Errorf("%w: %s %s was applied as %04d_%s with checksum %.12s and is now %.12s",
				ErrChanged, r.Source, m.File(), r.Version, r.Name, r.Checksum, m.Checksum)
		}
		highest[r.Source] = max(highest[r.Source], r.Version)
	}
	done := map[string]bool{}
	for _, r := range rows {
		done[fmt.Sprintf("%s/%d", r.Source, r.Version)] = true
	}
	var pending []Migration
	for _, m := range files {
		if done[fmt.Sprintf("%s/%d", m.Source, m.Version)] {
			continue
		}
		if m.Version < highest[m.Source] {
			return nil, fmt.Errorf("%w: %s %s is new but the ledger already holds %s number %d", ErrOutOfOrder, m.Source, m.File(), m.Source, highest[m.Source])
		}
		pending = append(pending, m)
	}
	return pending, nil
}

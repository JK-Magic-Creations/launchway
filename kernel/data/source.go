package data

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The kernel's own migrations: the ledger, and whatever else the data layer itself needs.
//
//go:embed migrations/*.sql
var kernelMigrations embed.FS

// KernelName is the name of the kernel's migration source. It always runs first.
const KernelName = "kernel"

// ErrInvalidMigration means a migration source breaks the rules of the files: a name that does not follow the
// pattern, a gap or a repeat in the numbers, an empty file.
var ErrInvalidMigration = errors.New("data: invalid migration")

// Source is the set of migrations one part of the program contributes: the kernel, and later each module, which
// registers its own source the same way (see KernelSource). A source is a directory of plain .sql files named
// NNNN_what_it_does.sql, numbered from 1 without gaps; a file named NNNN_what_it_does.notx.sql runs outside a
// transaction (for CREATE INDEX CONCURRENTLY) and holds one statement; a file named NNNN_what_it_does.partitioned.sql
// holds one CREATE INDEX on a partitioned table, which the runner builds partition by partition (see Migrate). Sources are
// kept apart in the ledger, so two parts never share a number.
type Source struct {
	// Name is the name of the part, in lower-case words joined by underscores. The tables of a module live in a
	// database schema of the same name.
	Name string
	// FS holds the files.
	FS fs.FS
	// Dir is the directory of the files in FS; empty means "migrations".
	Dir string
}

// KernelSource is the kernel's own migrations.
func KernelSource() Source { return Source{Name: KernelName, FS: kernelMigrations} }

// Migration is one migration file, read and checked.
type Migration struct {
	Source        string
	Version       int32
	Name          string
	Transactional bool
	// Partitioned marks a file that holds one index on a partitioned table, built by the runner partition by partition.
	Partitioned bool
	SQL         string
	Checksum    string
}

// File is the name of the file, without its directory.
func (m Migration) File() string {
	suffix := ".sql"
	switch {
	case m.Partitioned:
		suffix = ".partitioned.sql"
	case !m.Transactional:
		suffix = ".notx.sql"
	}
	return fmt.Sprintf("%04d_%s%s", m.Version, m.Name, suffix)
}

func sourceName() *regexp.Regexp { return regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`) }
func fileName() *regexp.Regexp {
	return regexp.MustCompile(`^(\d{4})_([a-z][a-z0-9_]*?)(\.notx|\.partitioned)?\.sql$`)
}

// Load reads and checks the migrations of the sources. The order does not depend on the order the caller gives the
// sources in: the kernel's first, then the others sorted by name, each in the order of its numbers.
func Load(sources ...Source) ([]Migration, error) {
	var out []Migration
	seen := map[string]bool{}
	ordered := slices.Clone(sources)
	slices.SortStableFunc(ordered, func(a, b Source) int {
		switch {
		case a.Name == b.Name:
			return 0
		case a.Name == KernelName:
			return -1
		case b.Name == KernelName:
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	for _, src := range ordered {
		if !sourceName().MatchString(src.Name) {
			return nil, fmt.Errorf("%w: source name %q is not lower-case words joined by underscores", ErrInvalidMigration, src.Name)
		}
		if seen[src.Name] {
			return nil, fmt.Errorf("%w: source %s is registered twice", ErrInvalidMigration, src.Name)
		}
		seen[src.Name] = true
		ms, err := loadSource(src)
		if err != nil {
			return nil, err
		}
		out = append(out, ms...)
	}
	return out, nil
}

func loadSource(src Source) ([]Migration, error) {
	dir := src.Dir
	if dir == "" {
		dir = "migrations"
	}
	entries, err := fs.ReadDir(src.FS, dir)
	if err != nil {
		return nil, fmt.Errorf("%w: source %s: %w", ErrInvalidMigration, src.Name, err)
	}
	var out []Migration
	for _, e := range entries {
		m, err := readMigration(src, dir, e)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	for i, m := range out {
		if int(m.Version) != i+1 {
			return nil, fmt.Errorf("%w: source %s: the numbers must run 1, 2, 3 without gaps or repeats, but %s is number %d at place %d",
				ErrInvalidMigration, src.Name, m.File(), m.Version, i+1)
		}
	}
	return out, nil
}

func readMigration(src Source, dir string, e fs.DirEntry) (Migration, error) {
	parts := fileName().FindStringSubmatch(e.Name())
	if e.IsDir() || parts == nil {
		return Migration{}, fmt.Errorf("%w: source %s: %s is not a migration file (NNNN_name.sql, NNNN_name.notx.sql or NNNN_name.partitioned.sql)", ErrInvalidMigration, src.Name, e.Name())
	}
	body, err := fs.ReadFile(src.FS, dir+"/"+e.Name())
	if err != nil {
		return Migration{}, fmt.Errorf("%w: source %s: %w", ErrInvalidMigration, src.Name, err)
	}
	if strings.TrimSpace(string(body)) == "" {
		return Migration{}, fmt.Errorf("%w: source %s: %s is empty", ErrInvalidMigration, src.Name, e.Name())
	}
	version, err := strconv.ParseInt(parts[1], 10, 32)
	if err != nil || version < 1 {
		return Migration{}, fmt.Errorf("%w: source %s: %s has no number from 1", ErrInvalidMigration, src.Name, e.Name())
	}
	if parts[3] == ".partitioned" {
		if _, err := parsePartitionedIndex(string(body)); err != nil {
			return Migration{}, fmt.Errorf("%w: source %s: %s: %w", ErrInvalidMigration, src.Name, e.Name(), err)
		}
	}
	sum := sha256.Sum256(body)
	return Migration{Source: src.Name, Version: int32(version), Name: parts[2], Transactional: parts[3] == "",
		Partitioned: parts[3] == ".partitioned", SQL: string(body), Checksum: hex.EncodeToString(sum[:])}, nil
}

// Fingerprint is one hash of a list of migrations: it changes when any file does, is added or removed.
func Fingerprint(ms []Migration) string {
	var b strings.Builder
	for _, m := range ms {
		fmt.Fprintf(&b, "%s/%d/%s/%s\n", m.Source, m.Version, m.Name, m.Checksum)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

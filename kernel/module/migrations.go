package module

import (
	"io/fs"
	"strings"
)

// Migrations is what a module hands the kernel to register its tables: the files of its migrations, embedded with //go:embed
// from modules/<name>/migrations (the directory the migration check reads; a test of the server holds the two to the same
// files), named NNNN_what_it_does.sql (or .notx.sql, .partitioned.sql, as the data layer's runner reads them). The module's
// name is the name of its migration source and of the one database schema it owns; the server's wiring turns this into the
// data layer's own source type, so a module never imports the data layer (the import rules refuse it), and `server migrate`
// applies it.
type Migrations struct {
	// FS holds the files.
	FS fs.FS
	// Dir is the directory of the files in FS; empty means "migrations".
	Dir string
}

// has says whether one of the files is the migration of the name: NNNN_name and any of the extensions the runner reads.
func (m *Migrations) has(name string) bool {
	if m == nil || m.FS == nil {
		return false
	}
	dir := m.Dir
	if dir == "" {
		dir = "migrations"
	}
	files, err := fs.ReadDir(m.FS, dir)
	if err != nil {
		return false
	}
	for _, f := range files {
		_, rest, _ := strings.Cut(f.Name(), "_")
		if base, _, _ := strings.Cut(rest, "."); base == name {
			return true
		}
	}
	return false
}

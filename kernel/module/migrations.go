package module

import "io/fs"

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

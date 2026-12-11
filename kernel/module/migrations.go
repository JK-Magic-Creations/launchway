package module

import "io/fs"

// Migrations is what a module hands the kernel to register its tables: the files of its migrations, normally embedded
// with //go:embed, in a directory of plain NNNN_what_it_does.sql files. The module's name is the name of its migration
// source and of the one database schema it owns; the server's wiring turns this into the data layer's own source type,
// so a module never imports the data layer (the import rules refuse it).
type Migrations struct {
	// FS holds the files.
	FS fs.FS
	// Dir is the directory of the files in FS; empty means "migrations".
	Dir string
}

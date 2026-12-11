package migcheck

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// Check runs both halves of the check on migration sources and the database they were migrated into: the
// statements of every file (the kernel's first, as the runner orders them), then the catalogue of the database.
// The database must hold exactly these sources, migrated as the owner login.
func Check(ctx context.Context, db DBTX, rules Rules, sources ...data.Source) ([]Finding, error) {
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		return nil, err
	}
	out := CheckStatements(files, rules)
	schemas := []string{data.KernelName}
	for _, src := range sources {
		schemas = append(schemas, src.Name)
	}
	found, err := CheckCatalogue(ctx, db, rules, schemas)
	if err != nil {
		return nil, err
	}
	return append(out, found...), nil
}

// Discover finds the migration sources of the repository: the kernel's own, and the migrations/ directory of every
// module, under the module's name. A migrations/ directory anywhere else in the kernel is refused: the kernel is one
// source, with one numbering, in kernel/data/migrations.
func Discover(root string) ([]data.Source, error) {
	parts, err := fs.Glob(os.DirFS(root), "kernel/*/migrations")
	if err != nil {
		return nil, err
	}
	for _, p := range parts {
		if p != "kernel/data/migrations" {
			return nil, fmt.Errorf("%s: the kernel's migrations all live in kernel/data/migrations, in one numbering", p)
		}
	}
	dirs, err := fs.Glob(os.DirFS(root), "modules/*/migrations")
	if err != nil {
		return nil, err
	}
	sort.Strings(dirs)
	var out []data.Source
	for _, d := range dirs {
		module := filepath.Base(filepath.Dir(d))
		out = append(out, data.Source{Name: module, FS: os.DirFS(filepath.Join(root, "modules", module))})
	}
	return out, nil
}

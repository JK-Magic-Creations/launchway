package migcheck

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/tools/migcheck/internal/catq"
)

// Check runs both halves of the check on migration sources and the database they were migrated into: the
// statements of every file (the kernel's first, as the runner orders them), then the catalogue of the database.
// The database must hold exactly these sources, migrated as the owner login.
func Check(ctx context.Context, db catq.DBTX, rules Rules, sources ...data.Source) ([]Finding, error) {
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		return nil, err
	}
	out := CheckStatements(files, rules)
	out = append(out, CheckClassification(files, rules)...)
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

// CheckPool is Check on a data.Pool, in a read-only transaction: it reads the database through the same door the server does.
func CheckPool(ctx context.Context, pool *data.Pool, rules Rules, sources ...data.Source) (found []Finding, err error) {
	err = pool.InTx(ctx, data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) (err error) {
		found, err = Check(ctx, tx, rules, sources...)
		return err
	})
	return found, err
}

// migrationDirs are the migrations directories one level below the directory named; none when that is not there.
func migrationDirs(tree fs.FS, under string) ([]string, error) {
	entries, err := fs.ReadDir(tree, under)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		dir := path.Join(under, e.Name(), "migrations")
		switch _, serr := fs.Stat(tree, dir); {
		case serr == nil:
			out = append(out, dir)
		case e.IsDir() && !errors.Is(serr, fs.ErrNotExist):
			return nil, serr
		}
	}
	return out, nil
}

// Discover finds the migration sources of the repository: the kernel's own, and the migrations/ directory of every
// module, under the module's name. A migrations/ directory anywhere else in the kernel is refused: the kernel is one
// source, with one numbering, in kernel/data/migrations.
func Discover(root string) ([]data.Source, error) {
	parts, err := migrationDirs(os.DirFS(root), "kernel")
	if err != nil {
		return nil, err
	}
	for _, p := range parts {
		if p != "kernel/data/migrations" {
			return nil, fmt.Errorf("%s: the kernel's migrations all live in kernel/data/migrations, in one numbering", p)
		}
	}
	dirs, err := migrationDirs(os.DirFS(root), "modules")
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

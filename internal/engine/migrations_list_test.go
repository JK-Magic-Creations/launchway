package engine

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// The explicit list (migrations_list.go) is the one place that says which migration has which number. These tests hold it.

func fake(n int) listedMigration {
	return listedMigration{n, migration{additive, fmt.Sprint("SELECT ", n)}}
}

func TestMigrationListRefusesADuplicateAGapAndADisorder(t *testing.T) {
	first := []migration{{breaking, "a"}, {breaking, "b"}}
	for _, c := range []struct {
		name string
		list []listedMigration
		want string // "" is accepted
	}{
		{"in a row", []listedMigration{fake(3), fake(4), fake(5)}, ""},
		{"empty", nil, ""},
		{"a duplicate", []listedMigration{fake(3), fake(4), fake(4)}, "migration 4 is listed twice"},
		{"a duplicate of the first block", []listedMigration{fake(2), fake(3)}, "migration 2 is listed twice"},
		{"a gap", []listedMigration{fake(3), fake(5)}, "migration 4 is missing"},
		{"a gap at the start", []listedMigration{fake(4)}, "migration 3 is missing"},
		{"out of order", []listedMigration{fake(4), fake(3)}, "migration 3 is missing"},
		{"number zero", []listedMigration{fake(0)}, "numbered 0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := assembleMigrations(first, c.list)
			switch {
			case c.want == "" && err != nil:
				t.Fatal(err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("got %v, want an error containing %q", err, c.want)
			case c.want == "" && len(got) != len(first)+len(c.list):
				t.Fatalf("%d migrations", len(got))
			}
		})
	}
}

// The list reproduces, number for number, what the registration by init functions in file-name order produced: the same
// compatibility class and the same SQL at every number up to the last that registration made. A new migration is added to the
// list and needs no line here; a changed or moved existing one fails.
func TestMigrationListEqualsWhatTheOldRegistrationProduced(t *testing.T) {
	f, err := os.Open("testdata/migrations.golden")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var num int
		var compat, sum string
		if _, err := fmt.Sscan(sc.Text(), &num, &compat, &sum); err != nil {
			t.Fatalf("%q: %v", sc.Text(), err)
		}
		n++
		if num != n {
			t.Fatalf("the golden file is not in a row at %d", num)
		}
		if num > len(migrations) {
			t.Fatalf("migration %d, which an existing database may have recorded, is gone", num)
		}
		m := migrations[num-1]
		if got := fmt.Sprintf("%x", sha256.Sum256([]byte(m.sql))); m.compat.String() != compat || got != sum {
			t.Errorf("migration %d is not what it was: compatibility %s (was %s), SQL %s (was %s)", num, m.compat, compat, got, sum)
		}
	}
	if n != 93 {
		t.Fatalf("the golden file holds %d migrations, want the 93 there were", n)
	}
}

// Nothing registers a migration but the list: no assignment to migrations outside migrations_list.go (the old init functions
// appended to it), and every package variable of type migration is named in the list.
func TestNoMigrationIsRegisteredOutsideTheList(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	declared := map[string]string{} // package variable of type migration -> file
	named := map[string]bool{}      // identifiers the list names
	for _, pkg := range pkgs {
		for file, af := range pkg.Files {
			inList := file == "migrations_list.go"
			ast.Inspect(af, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.AssignStmt:
					for _, l := range x.Lhs {
						if id, ok := l.(*ast.Ident); ok && id.Name == "migrations" && !inList {
							t.Errorf("%s assigns to migrations: register a migration in migrations_list.go, in one place", file)
						}
					}
				case *ast.ValueSpec:
					if inList {
						return true
					}
					for i, v := range x.Values {
						if cl, ok := v.(*ast.CompositeLit); ok {
							if id, ok := cl.Type.(*ast.Ident); ok && id.Name == "migration" && i < len(x.Names) {
								declared[x.Names[i].Name] = file
							}
						}
					}
				case *ast.CompositeLit:
					if inList {
						for _, e := range x.Elts {
							if kv, ok := e.(*ast.CompositeLit); ok {
								for _, el := range kv.Elts {
									if id, ok := el.(*ast.Ident); ok {
										named[id.Name] = true
									}
								}
							}
						}
					}
				}
				return true
			})
		}
	}
	if len(declared) == 0 {
		t.Fatal("found no migration variables: the check is not looking")
	}
	for name, file := range declared {
		if !named[name] {
			t.Errorf("%s declares migration %s, which migrations_list.go does not list: it would never run", file, name)
		}
	}
}

package testdb

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fatalTB turns a Fatalf into a panic the test recovers, so that a test can see that a call fails the test it is given.
type fatalTB struct {
	testing.TB
	message string
}

type stopped struct{}

func (f *fatalTB) Helper() {}
func (f *fatalTB) Fatalf(format string, a ...any) {
	f.message = fmt.Sprintf(format, a...)
	panic(stopped{})
}

func (f *fatalTB) call(fn func()) (failed bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(stopped); !ok {
				panic(r)
			}
			failed = true
		}
	}()
	fn()
	return false
}

// Outside template mode there is no walled template: a test gets the plain database, and the engine opened for several
// Organizations builds the wall on it as the owner (plain PostgreSQL: policies too; SQLite: the keys).
func TestNewWalledOutsideTemplateModeIsThePlainDatabase(t *testing.T) {
	if Template() {
		t.Skip("template mode has the walled template")
	}
	if Postgres() {
		addr := NewWalled(t)
		if !strings.Contains(addr, "search_path=test_") {
			t.Errorf("on plain PostgreSQL NewWalled is %q, want a database of its own schema", addr)
		}
		if !WallPolicies() {
			t.Error("on plain PostgreSQL the engine builds the policies at open: WallPolicies must say so")
		}
		return
	}
	path := NewWalled(t)
	if filepath.Base(path) != "launchway.db" {
		t.Errorf("on SQLite NewWalled is %q, want a database file", path)
	}
	if WallPolicies() {
		t.Error("SQLite has no row-level security, WallPolicies says there is")
	}
}

// In template mode a process that registered no way to build the wall cannot have a walled database: the test fails.
func TestNewWalledFailsWhereNoWalledDatabaseCanBeMade(t *testing.T) {
	if !Template() {
		t.Skip("needs template mode")
	}
	wallMu.Lock()
	k, f := wallKeys, wallFull
	wallKeys, wallFull = nil, nil
	wallMu.Unlock()
	t.Cleanup(func() {
		wallMu.Lock()
		wallKeys, wallFull = k, f
		wallMu.Unlock()
	})
	ft := &fatalTB{TB: t}
	if !ft.call(func() { NewWalled(ft) }) {
		t.Fatal("NewWalled gave a database where nothing builds the wall")
	}
}

func TestTheWalledTemplateNameChangesWithTheBuildWallCode(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.test/m\n\ngo 1.22\n")
	write("internal/engine/wall_build.go", "package engine\n\nimport _ \"example.test/m/internal/store\"\n\nfunc BuildWall() {}\n")
	write("internal/store/wall_state.go", "package store\n\nfunc WallState() {}\n")
	first, err := digestAt(root)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := digestAt(root)
	if first != again {
		t.Fatal("the digest of the same sources differs")
	}
	write("internal/engine/wall_build.go", "package engine\n\nimport _ \"example.test/m/internal/store\"\n\nfunc BuildWall() { println(1) }\n")
	changed, err := digestAt(root)
	if err != nil {
		t.Fatal(err)
	}
	if changed == first {
		t.Fatal("changing BuildWall did not change the digest the walled template is named by")
	}
	write("internal/store/wall_state.go", "package store\n\nfunc WallState() { println(2) }\n")
	if again, _ := digestAt(root); again == changed {
		t.Fatal("changing what BuildWall calls did not change the digest")
	}
	// The kinds of walled template are three different databases, and none is the plain template.
	names := map[string]bool{templateName(first, ""): true, templateName(first, "wall-keys"): true, templateName(first, "wall-full"): true}
	if len(names) != 3 {
		t.Errorf("the plain, keys-only and full templates are not three names: %v", names)
	}
	if templateName(first, "wall-keys") == templateName(changed, "wall-keys") {
		t.Error("the template name does not follow the digest")
	}
}

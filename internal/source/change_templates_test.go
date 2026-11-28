package source

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/change"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/testdb"
	"github.com/jk-magic-creations/launchway/internal/testlib"
)

const goodTemplates = `templates:
  - name: image-only
    when: change.tests == "passed" && change.findings.high == 0 && service.clean_launches >= 5
    repositories: [shop*]
    description: A new image, tests green, the last five Launches clean
  - name: docs-only
    when: change.paths.all(p, begins(p, "docs/"))
`

// Standard changes are read from a library pinned to a tag: a good file loads and is stored; a file that is not CEL, a
// branch, a missing version and a directory with no files are refused with why, and a refused source leaves none.
func TestChangeTemplatesAreReadFromGit(t *testing.T) {
	dir := t.TempDir()
	repo := testlib.New(t, filepath.Join(dir, "lib"), map[string]string{"change-templates/shop.yaml": goodTemplates, "README": "x"})
	v1 := repo.Head()
	repo.Tag("v1", v1)
	bad := repo.Commit(map[string]string{"change-templates/more.yaml": "templates:\n  - name: broken\n    when: change.tests == \"passed\" and true\n"}, "bad")
	repo.Tag("v2", bad)
	repo.Branch("next", bad)
	eng, err := engine.Open(engine.Options{Database: testdb.New(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { eng.Close() })
	m, err := NewManagerWithLibraries(eng, filepath.Join(dir, "data"), nil, []Library{{Name: "org", URL: repo.Bare}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	src := change.TemplateSource{Library: "org", Version: v1}

	l := m.LoadChangeTemplates(ctx, src)
	if l.Refused != nil || l.Unreachable != nil || l.Commit != v1 || len(l.Templates) != 2 || l.Templates[0].Name != "image-only" || l.Templates[0].Repositories[0] != "shop*" {
		t.Fatalf("%+v", l)
	}
	for _, c := range []struct{ version, want string }{
		{bad, "more.yaml: the condition of the standard change \"broken\""},
		{"next", "next is a branch of org; pin standard changes to a full commit id"},
		{"v9", `the library org has no tag or commit "v9"`},
		{"v1", "v1 is a tag of org; pin standard changes to a full commit id"},
	} {
		x := src
		x.Version = c.version
		if l := m.LoadChangeTemplates(ctx, x); l.Refused == nil || !strings.Contains(l.Refused.Error(), c.want) {
			t.Fatalf("%s: %+v", c.version, l)
		}
	}
	x := src
	x.Path = "nothing"
	if l := m.LoadChangeTemplates(ctx, x); l.Refused == nil || !strings.Contains(l.Refused.Error(), "there are no standard change files (*.yaml) under nothing/") {
		t.Fatalf("%+v", l)
	}

	// The policy names the source; refreshing stores what it holds.
	if err := eng.SetChangePolicy(change.Policy{Templates: &src}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := m.RefreshChangeTemplates(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _ := eng.Changes().Templates(eng.InventoryScope()); len(list) != 2 || list[0].Version != v1 {
		t.Fatalf("stored: %+v", list)
	}
	// A source that is refused leaves no standard change: nothing is widened by a file that cannot be read.
	if err := eng.SetChangePolicy(change.Policy{Templates: &change.TemplateSource{Library: "org", Version: bad}}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := m.RefreshChangeTemplates(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _ := eng.Changes().Templates(eng.InventoryScope()); len(list) != 0 {
		t.Fatalf("a refused source left %+v", list)
	}
	// The policy may name only a tag or a full commit.
	if err := eng.SetChangePolicy(change.Policy{Templates: &change.TemplateSource{Library: "org", Version: "not a tag"}}, "admin"); err == nil {
		t.Fatal("a version that is no tag was accepted")
	}
}

package source

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/testdb"
	"github.com/jk-magic-creations/launchway/internal/testlib"
)

// The range reads the files a Launch changes, the paths, what kind of thing they are, and everyone who wrote a commit in it.
func TestChangeRangeReadsFilesPathsAndAuthors(t *testing.T) {
	dir := t.TempDir()
	repo := testlib.New(t, filepath.Join(dir, "app"), map[string]string{"main.go": "package main", "README": "x"})
	first := repo.Head()
	repo.Commit(map[string]string{"migrations/001.sql": "create table t(id int);", "main.go": "package main // 2"}, "migrate")
	testlib.Git(t, repo.Work, "commit", "-q", "--allow-empty", "-m", "by Eli", "--author=Eli <eli@example.com>")
	testlib.Git(t, repo.Work, "push", "-q", "origin", "main")
	repo.Commit(map[string]string{"infra/main.tf": "resource {}"}, "infra\n\nCo-authored-by: Fay <fay@example.com>")
	last := repo.Head()
	eng, err := engine.Open(engine.Options{Database: testdb.New(t), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { eng.Close() })
	m, err := NewManager(eng, filepath.Join(dir, "data"), []Project{{Name: "app", URL: repo.Bare}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.poll(context.Background(), m.c().projects["app"]); err != nil {
		t.Fatal(err)
	}
	r, ok := m.ChangeRange("app", last, first)
	if !ok || r.Files != 3 || len(r.Paths) != 3 || !slices.Contains(r.Paths, "migrations/001.sql") || !slices.Contains(r.Kinds, "database") || !slices.Contains(r.Kinds, "infrastructure") {
		t.Fatalf("%+v %v", r, ok)
	}
	var emails []string
	for _, a := range r.Authors {
		emails = append(emails, a.Email)
	}
	if !slices.Equal(emails, []string{"d@example.com", "eli@example.com", "fay@example.com"}) {
		t.Fatalf("authors: %v", emails)
	}
	// With no earlier Launch the history up to the commit launched is read: every file it ever changed, and all who wrote it.
	if r, ok := m.ChangeRange("app", last, ""); !ok || r.Files != 4 || r.Partial || len(r.Authors) != 3 {
		t.Fatalf("the whole history: %+v %v", r, ok)
	}
	// A history deeper than the cap is partial: it is not the whole range, and the change treats it as unknown.
	maxRangeCommits = 2
	t.Cleanup(func() { maxRangeCommits = 500 })
	if r, ok := m.ChangeRange("app", last, ""); !ok || !r.Partial || r.Note == "" {
		t.Fatalf("a long history: %+v %v", r, ok)
	}
	if r, ok := m.ChangeRange("app", last, first); !ok || !r.Partial {
		t.Fatalf("a long range: %+v %v", r, ok)
	}
	maxRangeCommits = 500
	// An earlier commit that cannot be read is not the same as none: nothing is guessed.
	if _, ok := m.ChangeRange("app", last, "0123456789abcdef0123456789abcdef01234567"); ok {
		t.Fatal("a range from a commit the mirror does not have was read")
	}
	if _, ok := m.ChangeRange("app", last, "not-a-commit"); ok {
		t.Fatal("a range from a commit that is not one was read")
	}
	// What cannot be read is said so, never guessed.
	if _, ok := m.ChangeRange("nowhere", last, first); ok {
		t.Fatal("an unknown Repository was read")
	}
	if _, ok := m.ChangeRange("app", "not-a-commit", ""); ok {
		t.Fatal("a commit that is not one was read")
	}
	if _, ok := m.ChangeRange("app", "0123456789abcdef0123456789abcdef01234567", ""); ok {
		t.Fatal("a commit the mirror does not have was read")
	}
}

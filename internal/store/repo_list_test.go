package store

import (
	"database/sql"
	"fmt"
	"testing"

	_ "modernc.org/sqlite"
)

// countingQueryer counts the statements a function sends.
type countingQueryer struct {
	db *sql.DB
	n  int
}

func (c *countingQueryer) Query(q string, args ...any) (*sql.Rows, error) {
	c.n++
	return c.db.Query(q, args...)
}

func TestRepoListExtrasAreOneStatementForAnyNumberOfRows(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, s := range []string{
		`CREATE TABLE runs (id TEXT, project TEXT, pipeline_file TEXT, event TEXT)`,
		`CREATE TABLE steps (run_id TEXT, step_id TEXT, status TEXT, finished_at INTEGER)`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	var projects, runs []string
	for i := 0; i < 40; i++ {
		p, r := fmt.Sprintf("repo-%02d", i), fmt.Sprintf("run-%02d", i)
		projects, runs = append(projects, p), append(runs, r)
		db.Exec(`INSERT INTO runs VALUES (?, ?, '', 'push')`, r, p)
		db.Exec(`INSERT INTO runs VALUES (?, ?, 'deploy', 'push')`, r+"b", p)
		db.Exec(`INSERT INTO runs VALUES (?, ?, 'x', 'draft')`, r+"c", p)
		db.Exec(`INSERT INTO steps VALUES (?, 'test', 'failed', 20)`, r)
		db.Exec(`INSERT INTO steps VALUES (?, 'build', 'failed', 10)`, r)
	}
	for _, n := range []int{1, 3, 40} {
		c := &countingQueryer{db: db}
		counts, err := RepoPipelineCounts(c, projects[:n])
		if err != nil {
			t.Fatal(err)
		}
		failed, err := FailedSteps(c, runs[:n])
		if err != nil {
			t.Fatal(err)
		}
		if c.n != 2 {
			t.Fatalf("%d rows sent %d statements, want 2 (one for each extra)", n, c.n)
		}
		if len(counts) != n || counts["repo-00"] != 2 {
			t.Fatalf("counts: %v (draft runs are not pipelines)", counts)
		}
		if len(failed) != n || failed["run-00"] != "build" {
			t.Fatalf("failed steps: %v (the first to fail)", failed)
		}
	}
	if m, _ := RepoPipelineCounts(&countingQueryer{db: db}, nil); len(m) != 0 {
		t.Fatal("no rows, no statement")
	}
}

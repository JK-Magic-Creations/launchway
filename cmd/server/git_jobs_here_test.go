package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// ordinaryServer starts a second server on the world's database: the same program with no Git transport, as an installation runs it beside
// the Git role. The two share one queue.
func (w *gitTokenWorld) ordinaryServer(t *testing.T, wr wiring, logs io.Writer, extra ...string) *running {
	t.Helper()
	s := w.r.setup
	var args []string
	for i := 0; i < len(s.args); i += 2 {
		if !strings.HasPrefix(s.args[i], "-git-") {
			args = append(args, s.args[i], s.args[i+1])
		}
	}
	s.args = append(args, extra...)
	if wr.clock == nil {
		wr.clock = gitDoorClock{}
	}
	ctx, stop := context.WithCancel(t.Context())
	r := launchLogging(ctx, t, s, wr, stop, logs)
	t.Cleanup(func() {
		r.stop()
		<-r.done
	})
	return r
}

// newRepository makes a repository through the server with the disk (the other refuses one) and returns its directory on the Git server's disk.
func (w *gitTokenWorld) newRepository(ctx context.Context, token, name string) (dir string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.base+"/v1/organizations/acme/git/repositories", strings.NewReader(fmt.Sprintf(`{"name":%q}`, name)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "repository-"+name)
	res, err := w.client.Do(ctx, req)
	if err != nil {
		return "", err
	}
	raw, rerr := io.ReadAll(res.Body)
	if err = errors.Join(rerr, res.Body.Close()); err != nil {
		return "", err
	}
	var made struct {
		ID uuid.UUID `json:"id"`
	}
	if res.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("the repository %s was answered %d: %s", name, res.StatusCode, raw)
	}
	if err = json.Unmarshal(raw, &made); err != nil {
		return "", err
	}
	id := made.ID.String()
	return filepath.Join(w.root, "repositories", w.acme.Organization().ID().String(), id[len(id)-2:], id+".git"), nil
}

// An ordinary server and a Git role share one queue, and only the role has the disk. Two hundred new repositories are each on the disk
// within about a second: no job of the disk is tried where it cannot run and sent back to wait.
func TestNoNewRepositoryWaitsForTheDiskWhenAnOrdinaryServerSharesTheQueue(t *testing.T) {
	const repositories, makers = 200, 4
	w := newGitTokenWorld(t)
	if err := w.p.cell.SetModuleSetting(t.Context(), w.acme.Organization(), gitmodule.Name, gitmodule.SettingCreatesPerMinute, "1000"); err != nil {
		t.Fatal(err)
	}
	w.ordinaryServer(t, wiring{}, io.Discard)
	var mu sync.Mutex
	var waits []time.Duration
	var tasks []*spawn.Task
	for m := range makers {
		token := w.mint(t, w.acme, access.RoleOwner).Text
		tasks = append(tasks, spawn.Go(t.Context(), "maker", func(ctx context.Context) error {
			for i := range repositories / makers {
				dir, err := w.newRepository(ctx, token, fmt.Sprintf("many-%d-%d", m, i))
				if err != nil {
					return err
				}
				waited, err := untilThere(ctx, dir)
				if err != nil {
					return err
				}
				mu.Lock()
				waits = append(waits, waited)
				mu.Unlock()
			}
			return nil
		}))
	}
	for _, task := range tasks {
		if err := task.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(waits)
	t.Logf("%d repositories: half were on the disk after %s, 99 of 100 after %s, all after %s", len(waits), waits[len(waits)/2], waits[len(waits)*99/100], waits[len(waits)-1])
	if longest := waits[len(waits)-1]; longest > 1200*time.Millisecond {
		t.Errorf("a new repository waited %s for its place on the disk", longest)
	}
}

// untilThere is how long the directory of a repository took to be there.
func untilThere(ctx context.Context, dir string) (time.Duration, error) {
	began := gitDoorClock{}.Now()
	ctx, stop := context.WithTimeout(ctx, 40*time.Second)
	defer stop()
	there := false
	err := wait.Every(ctx, 5*time.Millisecond, func(context.Context) {
		if _, serr := os.Stat(filepath.Join(dir, "HEAD")); serr == nil {
			there = true
			stop()
		}
	})
	if !there {
		return 0, fmt.Errorf("the repository was not on the disk after 40s: %w", err)
	}
	return gitDoorClock{}.Now().Sub(began), nil
}

// What jobs wait for that no running server has is told in plain words, once it lasted a minute, and again every ten minutes, not at
// every reading.
func TestTheLogSaysWhatJobsWaitForWhenNoServerHasIt(t *testing.T) {
	logs := &lockedBuffer{}
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	j := jobsLog{log: slog.New(slog.NewTextHandler(logs, nil)), missing: &missingNeeds{clock: clk}}
	lines := func() int { return strings.Count(logs.String(), "level=WARN") }
	tell := func(d time.Duration) {
		j.Counts(operate.View{Unserved: []operate.Unserved{{Need: gitmodule.NeedsRepositories, Organizations: 3, For: d}}})
	}
	tell(59 * time.Second)
	if n := lines(); n != 0 {
		t.Fatalf("told %d times before a minute", n)
	}
	for i := range 60 { // ten seconds apart, as the queue counts
		tell(time.Minute + time.Duration(i)*10*time.Second)
		clk.Advance(10 * time.Second)
	}
	if n := lines(); n != 1 {
		t.Errorf("told %d times in ten minutes, want once", n)
	}
	tell(11 * time.Minute)
	if n := lines(); n != 2 {
		t.Errorf("told %d times after ten minutes, want twice", n)
	}
	for _, want := range []string{"none that is running has them", "-git-listen", "keep all their attempts", "organizations=3"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the line does not say %q: %s", want, logs.String())
		}
	}
	clk.Advance(2 * time.Minute)
	tell(time.Minute) // it was served in between
	if n := lines(); n != 3 {
		t.Errorf("a need that is missing again was told %d times in all, want 3", n)
	}
}

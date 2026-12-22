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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// ownDirectory is where the repositories of the Organization acme are on the Git server's disk.
func (w *gitTokenWorld) ownDirectory() string {
	return filepath.Join(w.root, "repositories", w.acme.Organization().ID().String())
}

func gone(dir string) bool {
	_, err := os.Lstat(dir)
	return errors.Is(err, os.ErrNotExist)
}

func deletionState(ctx context.Context, t *testing.T, cell *admin.Cell, id uuid.UUID) tenancy.State {
	t.Helper()
	org, err := cell.GetByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return org.State()
}

// deletionComes looks every so often until yes says so, for at most a minute.
func deletionComes(t *testing.T, what string, yes func(ctx context.Context) bool) {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	done := false
	err := wait.Every(ctx, 50*time.Millisecond, func(ctx context.Context) {
		if yes(ctx) {
			done = true
			stop()
		}
	})
	if !done {
		t.Fatalf("%s: not after a minute (%v)", what, err)
	}
}

// sweepsInVain has a server with no disk win the sweep again and again: the parts before Git end their share, and then it stands still.
func sweepsInVain(t *testing.T, cell *admin.Cell, id uuid.UUID) {
	t.Helper()
	waited := 0
	for range 50 {
		res, err := cell.Sweep(t.Context(), id, admin.SweepOptions{})
		if errors.Is(err, gitmodule.ErrDiskElsewhere) {
			waited++
		} else if err != nil || res.Done || waited > 0 {
			t.Fatalf("the sweep of an ordinary server: %+v, %v; want it to wait for the server with the disk", res, err)
		}
	}
	if waited == 0 {
		t.Fatal("no sweep of the ordinary server got as far as the repositories")
	}
}

// An ordinary server that carries on the deletion of an Organization has no disk: it erases nothing of the repositories and says why, and
// their records stay, until the Git role removed the directories. Only then is the Organization reported deleted. That holds as well for
// an Organization with no record of a repository, whose directories only the Git role could see.
func TestADeletedOrganizationsRepositoriesLeaveTheDiskBeforeItIsReportedDeleted(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "one", gitmodule.Private)
	w.repository(t, "two", gitmodule.Private)
	var other parts
	w.ordinaryServer(t, wiring{composed: func(p *parts) { other = *p }}, io.Discard)
	acme, beta := w.acme.Organization().ID(), w.beta.Organization().ID()
	for _, id := range []uuid.UUID{acme, beta} {
		if _, err := w.p.cell.BeginDeletion(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		sweepsInVain(t, other.cell, id)
		if s := deletionState(t.Context(), t, w.p.cell, id); s != tenancy.Deleting {
			t.Fatalf("the Organization is %s", s)
		}
	}
	if gone(w.ownDirectory()) {
		t.Fatal("the directories are gone and no server with the disk swept")
	}
	for range 50 {
		res, err := w.p.cell.Sweep(t.Context(), acme, admin.SweepOptions{MaxBatches: 1})
		if err != nil {
			t.Fatal(err)
		}
		if s := deletionState(t.Context(), t, w.p.cell, acme); s == tenancy.Deleted && !gone(w.ownDirectory()) {
			t.Fatal("the Organization is reported deleted and its repositories are on the disk")
		}
		if res.Done {
			return
		}
	}
	t.Fatal("the server with the disk did not end the deletion")
}

// While the Git role is away a deletion waits and the log says for what; when it is back the deletion goes on by itself, on the server that
// has the disk, whichever server would have won the sweep.
func TestADeletionWaitsForTheGitRoleAndSaysWhy(t *testing.T) {
	w := gitTokenWorldSweeping(t, publicGitURL, time.Second)
	w.repository(t, "one", gitmodule.Private)
	logs := &lockedBuffer{}
	var other parts
	w.ordinaryServer(t, wiring{sweepEvery: time.Second, composed: func(p *parts) { other = *p }}, logs)
	w.r.stop()
	if code := <-w.r.done; code != 0 {
		t.Fatalf("the Git role stopped with %d", code)
	}
	w.r.done <- 0 // the world's own end waits for it once more
	id := w.acme.Organization().ID()
	if _, err := other.cell.BeginDeletion(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	deletionComes(t, "the log says what the deletion waits for", func(context.Context) bool {
		text := logs.String()
		return strings.Contains(text, id.String()) && strings.Contains(text, "-git-listen") && strings.Contains(text, "goes on by itself")
	})
	if s := deletionState(t.Context(), t, other.cell, id); s != tenancy.Deleting || gone(w.ownDirectory()) {
		t.Fatalf("with the Git role away the Organization is %s", s)
	}
	ctx, stop := context.WithCancel(t.Context())
	back := launchLogging(ctx, t, w.r.setup, wiring{gitRunner: gitRunner{clk: gitDoorClock{}}, clock: gitDoorClock{}, sweepEvery: time.Second}, stop, io.Discard)
	defer func() {
		back.stop()
		<-back.done
	}()
	deletionComes(t, "the deletion to end once the Git role is back", func(ctx context.Context) bool {
		return deletionState(ctx, t, other.cell, id) == tenancy.Deleted
	})
	if !gone(w.ownDirectory()) {
		t.Error("the Organization is deleted and its repositories are on the disk")
	}
}

// A repository purged through a server with no disk leaves the disk of the server that has it.
func TestAPurgeThroughAnOrdinaryServerRemovesTheRepositoryFromTheDisk(t *testing.T) {
	w := newGitTokenWorld(t)
	dir, err := w.newRepository(t.Context(), w.owner.Text, "leaving")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = untilThere(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	ordinary := w.ordinaryServer(t, wiring{}, io.Discard)
	ask := func(method, path, body, etag string, want int) (string, map[string]any) {
		t.Helper()
		req, rerr := http.NewRequestWithContext(t.Context(), method, ordinary.base+"/v1/organizations/acme/git"+path, strings.NewReader(body))
		if rerr != nil {
			t.Fatal(rerr)
		}
		w.session.signs(req)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if etag != "" {
			req.Header.Set("If-Match", etag)
		}
		res, rerr := ordinary.client.Do(t.Context(), req)
		if rerr != nil {
			t.Fatal(rerr)
		}
		raw, rerr := io.ReadAll(res.Body)
		if rerr = errors.Join(rerr, res.Body.Close()); rerr != nil || res.StatusCode != want {
			t.Fatalf("%s %s: %d %s (%v)", method, path, res.StatusCode, raw, rerr)
		}
		out := map[string]any{}
		if len(raw) > 0 {
			if rerr = json.Unmarshal(raw, &out); rerr != nil {
				t.Fatal(rerr)
			}
		}
		return res.Header.Get("ETag"), out
	}
	etag, made := ask(http.MethodGet, "/repositories/leaving", "", "", 200)
	etag, _ = ask(http.MethodDelete, "/repositories/leaving", "", etag, 200)
	w.session.stepUp(t, ordinary)
	ask(http.MethodPost, fmt.Sprintf("/trash/%v/purge", made["id"]), `{"confirm":"leaving"}`, etag, 204)
	deletionComes(t, "the directory to leave the disk", func(context.Context) bool { return gone(dir) })
}

// fakeListing is a disk that holds what it is told; what is in left leaves it before the second look, as a removal that waited for
// the Git role does.
type fakeListing struct {
	listed [][2]uuid.UUID
	left   map[uuid.UUID]bool
	gone   *atomic.Bool
}

func (f fakeListing) Repositories() ([][2]uuid.UUID, error) {
	return f.listed, nil
}

// Beat makes the listing the rhythm of the second look too: its one beat comes when what leaves has left.
func (f fakeListing) Beat(time.Duration) wait.Beat {
	f.gone.Store(true)
	b := make(oneBeat, 1)
	b <- time.Time{}
	return b
}

type oneBeat chan time.Time

func (b oneBeat) Ticks() <-chan time.Time { return b }
func (oneBeat) Stop()                     {}

func (f fakeListing) Exists(_, repo uuid.UUID) (bool, error) {
	return !f.left[repo] || !f.gone.Load(), nil
}

// What is on the disk and in no record is told, by name and number, and stays: a directory of a live Organization with no record, and all of
// an Organization the database does not know. One whose removal was waiting for the Git role, and that leaves
// the disk soon after its start, is not told.
func TestTheStartOfTheGitRoleTellsOfRepositoriesNoRecordNames(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "known", gitmodule.Private)
	dirs, err := filepath.Glob(filepath.Join(w.ownDirectory(), "*", "*.git"))
	if err != nil || len(dirs) != 1 {
		t.Fatalf("%v, %v", dirs, err)
	}
	known := uuid.MustParse(strings.TrimSuffix(filepath.Base(dirs[0]), ".git"))
	acme, nobody := w.acme.Organization().ID(), uuid.New()
	orphan, stranger, leaving := uuid.New(), uuid.New(), uuid.New()
	search := func(disk fakeListing) string {
		t.Helper()
		logs := &lockedBuffer{}
		disk.gone = &atomic.Bool{}
		c := gitCensus{pacer: disk, cell: w.p.cell, clock: gitDoorClock{}, log: slog.New(slog.NewTextHandler(logs, nil)), repoPage: 1}
		if serr := c.leftovers(t.Context(), disk); serr != nil {
			t.Fatal(serr)
		}
		return logs.String()
	}
	text := search(fakeListing{listed: [][2]uuid.UUID{{acme, known}, {acme, orphan}, {acme, leaving}, {nobody, stranger}}, left: map[uuid.UUID]bool{leaving: true}})
	for _, want := range []string{"level=WARN", "count=2", acme.String() + "/" + orphan.String(), nobody.String() + "/" + stranger.String(), "nothing removes them by itself", "waiting for the Git role"} {
		if !strings.Contains(text, want) {
			t.Errorf("the log does not say %q: %s", want, text)
		}
	}
	for _, id := range []uuid.UUID{known, leaving} {
		if strings.Contains(text, id.String()) {
			t.Errorf("the log names %s: %s", id, text)
		}
	}
	if text = search(fakeListing{listed: [][2]uuid.UUID{{acme, known}}}); strings.Contains(text, "WARN") {
		t.Errorf("told of a repository that has a record: %s", text)
	}
	if gone(dirs[0]) {
		t.Error("the search removed a repository")
	}
}

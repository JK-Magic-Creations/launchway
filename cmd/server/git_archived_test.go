package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

func (w *gitDoorWorld) archive(parent context.Context, r gitmodule.Repository) error {
	units := worktest.Units{Module: gitmodule.Name, Recorder: w.rec, Checker: w.units}
	return units.Do(actortest.User(parent, uuid.New(), uuid.New()), w.scope, false, func(ctx context.Context, u *work.Unit) error {
		yes := true
		_, err := w.hosting.Update(ctx, u, r.ID, r.Version, gitmodule.Change{Archived: &yes})
		return err
	})
}

func pushOverHTTP(t *testing.T, h http.Handler, repo string) (int, string) {
	t.Helper()
	return transportRequest(t, h, http.MethodPost, host+"/acme/"+repo+"/git-receive-pack", pushBody("refs/heads/topic"),
		map[string]string{"Content-Type": "application/x-git-receive-pack-request", "Authorization": "test-only-not-a-secret"})
}

// An archived repository takes no push, and says it is archived; Git is not run.
func TestAPushToAnArchivedRepositoryIsRefused(t *testing.T) {
	w := newGitDoorWorld(t)
	made := w.create(t, "old", gitmodule.Private)
	if err := w.archive(t.Context(), made); err != nil {
		t.Fatal(err)
	}
	status, body := pushOverHTTP(t, w.server(t, gitDoorAuthn{}, pushPermission{}, allowPush), "old")
	if !strings.Contains(body, "archived") || w.runner.runs.Load() != 0 {
		t.Fatalf("the push answered %d %q after %d runs", status, body, w.runner.runs.Load())
	}
}

// A push that is running when its repository is archived is stopped, and says why.
func TestAPushRunningWhenItsRepositoryIsArchivedIsStopped(t *testing.T) {
	w := newGitDoorWorld(t)
	made := w.create(t, "busy", gitmodule.Private)
	var archiveErr error
	w.runner.set(false, func(ctx context.Context, p role.Process) error {
		archiveErr = w.archive(ctx, made)
		ended, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		<-ended.Done()
		if ctx.Err() == nil {
			_, err := io.WriteString(p.Stdout, packet("unpack ok\n")+packet("ok refs/heads/topic\n")+"0000")
			return err
		}
		return ctx.Err()
	})
	status, body := pushOverHTTP(t, w.server(t, gitDoorAuthn{}, pushPermission{}, allowPush), "busy")
	if archiveErr != nil {
		t.Fatal(archiveErr)
	}
	if !strings.Contains(body, "archived") {
		t.Fatalf("the push answered %d %q", status, body)
	}
	if entries := pushEntries(w.rec.Entries()); len(entries) != 0 {
		t.Errorf("a stopped push left %d entries", len(entries))
	}
}

// Over SSH, with a real client, the push to an archived repository is refused with the same sentence and nothing moves.
func TestOverSSHAPushToAnArchivedRepositoryIsRefused(t *testing.T) {
	w := startSSHWorld(t)
	w.waitRepository()
	dir := filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init"}, {"commit", "--allow-empty", "-m", "first"}, {"push", w.url("acme/payments.git"), "HEAD:refs/heads/main"}, {"commit", "--allow-empty", "-m", "second"}} {
		if out, err := w.git(dir, w.keyFile, args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	before, err := w.git(dir, w.keyFile, "ls-remote", w.url("acme/payments.git"))
	if err != nil {
		t.Fatal(err)
	}
	status, body := w.call(http.MethodPatch, "/v1/organizations/acme/git/repositories/payments", map[string]any{"archived": true}, "If-Match", "*")
	if status != http.StatusOK {
		t.Fatalf("archive: %d %s", status, body)
	}
	out, err := w.git(dir, w.keyFile, "push", w.url("acme/payments.git"), "HEAD:refs/heads/main")
	if err == nil || !strings.Contains(out, "archived") {
		t.Errorf("the push to an archived repository: %v %s", errors.Unwrap(err), out)
	}
	if after, lerr := w.git(dir, w.keyFile, "ls-remote", w.url("acme/payments.git")); lerr != nil || after != before {
		t.Errorf("the refs changed: %v %q, were %q", lerr, after, before)
	}
}

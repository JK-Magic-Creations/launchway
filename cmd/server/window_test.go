package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// heldBack migrates the database of url as the run before a rollout does (data.MigrateConfig.HoldRemoving), with the whole build's
// files, and returns what it held back: a database made before a removing migration holds it back and applies nothing.
func heldBack(t *testing.T, url string, files []data.Migration) data.Applied {
	t.Helper()
	res, err := data.ApplyFiles(t.Context(), data.MigrateConfig{URL: testlib.OwnerURL(t, url), Logins: testlib.Logins(), Clock: clock.NewFake(time.Unix(0, 0)), HoldRemoving: true}, files)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// followedByExpanding says whether, after the first of the files, one of its source that is not a removing one follows.
func followedByExpanding(files []data.Migration) bool {
	return slices.ContainsFunc(files[1:], func(later data.Migration) bool { return later.Source == files[0].Source && !later.Removing() })
}

// The rule for every removing migration of the build, the kernel's and the modules': the build starts with it held, as a new build
// does while the older ones still serve, because the run that applies it needs those stopped. The tests of the migrations apply every
// one, so the window between the rollout and that run is where a check of the start-up that asks for what a removing migration adds
// would refuse the new build, and nothing else would see it. A removing migration followed by a migration that is not one in its
// source is refused as behind the build (data.ErrBehind), by design: such a build needs the removing run first.
func TestTheBuildStartsWhileEachRemovingMigrationIsHeld(t *testing.T) {
	sources := moduleSources(t)
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		t.Fatal(err)
	}
	removing := 0
	for i, m := range files {
		if !m.Removing() {
			continue
		}
		removing++
		t.Run(m.Source+"/"+m.File(), func(t *testing.T) {
			url := testlib.DatabaseURLBefore(t, m.Source, m.Version, sources...)
			if res := heldBack(t, url, files); len(res.Done) != 0 || len(res.Held) == 0 || res.Held[0].Version != m.Version || res.Held[0].Source != m.Source {
				t.Fatalf("the run before the rollout applied %d files and held back %d, the first of them %+v", len(res.Done), len(res.Held), res.Held)
			}
			out, err := startWith(t, setupOn(t, url), "-check")
			switch {
			case followedByExpanding(files[i:]) && !errors.Is(err, data.ErrBehind):
				t.Errorf("a build whose removing migration is followed by an expanding one: %v\n%s", err, out)
			case !followedByExpanding(files[i:]) && err != nil:
				t.Errorf("the check of a build whose removing migration is held: %v\n%s", err, out)
			}
		})
	}
	// No module the server serves has a removing migration yet, so the files held at once are those of one source. When one does,
	// a case that holds a removing migration of two sources together belongs here.
	if removing == 0 {
		t.Error("the build has no removing migration: the rule is not tried")
	}
}

// The server itself, not the check alone, starts and serves on the database a rollout leaves before the kernel's removing migration
// that adds the trigger of the module settings, answers its readiness check, says in its log that the migration waits, and stops cleanly.
func TestTheServerServesWhileTheSettingsTriggerIsHeld(t *testing.T) {
	const held = "kernel/0036_contract_module_settings_recorded"
	s := setupOn(t, testlib.DatabaseURLBeforeKernel(t, "contract_module_settings_recorded", moduleSources(t)...))
	logs := &logLines{told: make(chan struct{}, 1)}
	ctx, stop := context.WithCancel(t.Context())
	r := launchLogging(ctx, t, s, wiring{}, stop, logs)
	if status, body, _ := r.call(http.MethodGet, "/v1/ready", "", ""); status != http.StatusOK {
		t.Errorf("the readiness check of a server whose removing migration is held: %d %s", status, body)
	}
	r.stop()
	if code := <-r.done; code != 0 {
		t.Errorf("the server stopped with %d", code)
	}
	if n := logs.warned("schema", "removing migrations waiting for the job after the rollout: "+held); n != 1 {
		t.Errorf("%d warnings name the removing migration that waits, want 1: %v", n, logs.lines)
	}
}

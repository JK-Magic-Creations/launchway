package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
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
	t.Parallel()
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
			t.Parallel() // a database of its own for every file: they were most of the minutes of this package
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
	if removing == 0 {
		t.Error("the build has no removing migration: the rule is not tried")
	}
}

// The removing migrations at the end of every source are held together, as the run before a rollout of a release with several does.
func TestTheBuildStartsWhileTheLastRemovingMigrationsOfEverySourceAreHeld(t *testing.T) {
	sources := moduleSources(t)
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		t.Fatal(err)
	}
	url := testlib.DatabaseURLBetweenBuilds(t, sources...)
	// None is held when an expanding file is the last of every source, as in a release that only adds.
	want := 0
	for i, m := range files {
		if m.Removing() && !followedByExpanding(files[i:]) {
			want++
		}
	}
	if res := heldBack(t, url, files); len(res.Done) != 0 || len(res.Held) != want {
		t.Errorf("the run before the rollout applied %d files and held back %d, want none and %d", len(res.Done), len(res.Held), want)
	}
	if out, err := startWith(t, setupOn(t, url), "-check"); err != nil {
		t.Errorf("the check of a build whose last removing migrations are all held: %v\n%s", err, out)
	}
}

// lastRemovingFollowed is, for each source, the first file of its last group of removing ones that an expanding one follows.
func lastRemovingFollowed(files []data.Migration) map[string]data.Migration {
	first := map[string]data.Migration{}
	for i, m := range files {
		starts := i == 0 || files[i-1].Source != m.Source || !files[i-1].Removing()
		if m.Removing() && starts && followedByExpanding(files[i:]) {
			first[m.Source] = m
		}
	}
	return first
}

// This build adds what trying a step again needs behind the removing migrations of the release that brought running a Flight again. On a
// database where that release was not finished it does not start, and names both.
func TestTheServerRefusesToStartBeforeTheReleaseThatRepeatsFlightsIsFinished(t *testing.T) {
	s := setupOn(t, testlib.DatabaseURLBeforeNamed(t, "pipelines", "contract_reruns", moduleSources(t)...))
	out, err := startWith(t, s, "-check")
	var unfinished *data.UnfinishedReleaseError
	if !errors.As(err, &unfinished) || !errors.Is(err, data.ErrBehind) {
		t.Fatalf("a start on the release before, whose removing migrations have not run: %v\n%s", err, out)
	}
	if unfinished.Migration != "pipelines/0026_retry" || !slices.Equal(unfinished.Held, []string{"pipelines/0024_contract_reruns", "pipelines/0025_contract_validate_reruns"}) {
		t.Errorf("the refusal names %+v", unfinished)
	}
}

// An upgrade that skips a release meets, in one source, the removing files of the release left out with expanding ones of the new build
// behind them. The run before the rollout applies neither, so the older build serves on; the new one refuses to start and says what to do;
// and the one removing run it names, with every older server stopped, applies all that is left and lets it start. It is tried for each
// source from before the last removing files that anything follows.
func TestAnUpgradeThatSkipsAReleaseNeedsOneRemovingRun(t *testing.T) {
	sources := moduleSources(t)
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		t.Fatal(err)
	}
	first := lastRemovingFollowed(files)
	if len(first) == 0 {
		t.Fatal("no source has an expanding migration behind a removing one: the rule is not tried")
	}
	for source, m := range first {
		t.Run(source+"/"+m.File(), func(t *testing.T) {
			url := testlib.DatabaseURLBefore(t, m.Source, m.Version, sources...)
			held := heldBack(t, url, files).Held
			if out, err := startWith(t, setupOn(t, url), "-check"); !errors.Is(err, data.ErrBehind) {
				t.Errorf("the new build before the removing run: %v, want that it is behind\n%s", err, out)
			}
			res, err := data.ApplyFiles(t.Context(), data.MigrateConfig{URL: testlib.OwnerURL(t, url), Logins: testlib.Logins(), Clock: clock.NewFake(time.Unix(0, 0))}, files)
			if err != nil || len(res.Done) != len(held) || len(res.Held) != 0 {
				t.Fatalf("the removing run applied %d files of the %d held and left %d: %v", len(res.Done), len(held), len(res.Held), err)
			}
			if out, err := startWith(t, setupOn(t, url), "-check"); err != nil {
				t.Errorf("the new build after the removing run: %v\n%s", err, out)
			}
		})
	}
}

// The server itself, not the check alone, starts and serves on the database a rollout leaves before the kernel's removing migration
// that adds the trigger of the module settings, answers its readiness check, says in its log that the migration waits, and stops cleanly.
//
// While that migration is the last of the kernel's the server serves. A kernel migration that adds something after it makes the build
// behind by the rule above, however the others are: the server then refuses to start, and says the schema is behind, until the run
// that applies the removing migration has been made. The test holds to whichever of the two the build is.
func TestTheServerServesWhileTheSettingsTriggerIsHeld(t *testing.T) {
	const held = "kernel/0036_contract_module_settings_recorded"
	sources := moduleSources(t)
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(files, func(m data.Migration) bool { return strings.HasPrefix(m.Source+"/"+m.File(), held) }); i >= 0 && followedByExpanding(files[i:]) {
		behind := setupOn(t, testlib.DatabaseURLBeforeKernel(t, "contract_module_settings_recorded", sources...))
		var out, errOut bytes.Buffer
		if code := run(t.Context(), t.Context(), behind.args, &out, &errOut, wiring{}); code == 0 || !strings.Contains(errOut.String(), "behind") {
			t.Errorf("a build with a migration after the removing one, on a database that lacks it: exit %d, %s", code, errOut.String())
		}
		return
	}
	s := setupOn(t, testlib.DatabaseURLBeforeKernel(t, "contract_module_settings_recorded", sources...))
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

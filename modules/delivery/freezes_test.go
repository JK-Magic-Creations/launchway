package delivery_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
)

func (w *world) freeze(t *testing.T, env string, in delivery.NewFreeze) (delivery.Freeze, error) {
	t.Helper()
	var f delivery.Freeze
	err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		in.Environment = env
		if in.StartsAt.IsZero() {
			in.StartsAt = u.Now().Add(-time.Hour)
		}
		if in.EndsAt.IsZero() {
			in.EndsAt = u.Now().Add(24 * time.Hour)
		}
		if in.Reason == "" {
			in.Reason = "release freeze"
		}
		f, _, err = w.r.CreateFreeze(ctx, u, in)
		return err
	})
	return f, err
}

// freezeFor sets a freeze that has held for an hour and ends in the given number of hours.
func (w *world) freezeFor(t *testing.T, env, reason string, hours int) (delivery.Freeze, error) {
	t.Helper()
	var f delivery.Freeze
	err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		f, _, err = w.r.CreateFreeze(ctx, u, delivery.NewFreeze{Environment: env, Reason: reason, StartsAt: u.Now().Add(-time.Hour), EndsAt: u.Now().Add(time.Duration(hours) * time.Hour)})
		return err
	})
	return f, err
}

func (w *world) check(t *testing.T, name string, purpose delivery.Purpose, after time.Duration) delivery.Admission {
	t.Helper()
	var adm delivery.Admission
	err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		var at time.Time
		if after != 0 {
			at = u.Now().Add(after)
		}
		_, _, adm, err = w.r.Check(ctx, u, name, at, purpose)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return adm
}

func TestAFreezeHoldsLaunchesToItsEnvironmentAndNeverARollback(t *testing.T) {
	w := newWorld(t)
	w.mustCreate(t, w.a, "prod")
	w.mustCreate(t, w.a, "dev")
	if got := w.check(t, "prod", delivery.LaunchPurpose(), 0); got.State != delivery.StateOpen {
		t.Fatalf("before any freeze: %+v", got)
	}
	f, err := w.freeze(t, "prod", delivery.NewFreeze{Reason: "year-end"})
	if err != nil {
		t.Fatal(err)
	}
	if got := w.check(t, "prod", delivery.LaunchPurpose(), 0); got.State != delivery.StateRefused || got.Reason != delivery.ReasonFrozen || got.Freeze == nil || got.Freeze.ID != f.ID {
		t.Errorf("in the freeze: %+v", got)
	}
	if got := w.check(t, "dev", delivery.LaunchPurpose(), 0); got.State != delivery.StateOpen {
		t.Errorf("another environment: %+v", got)
	}
	if got := w.check(t, "prod", delivery.PurposeOfRun(delivery.RunFacts{EarlierRelease: true}), 0); got.State != delivery.StateOpen || !got.Exempt {
		t.Errorf("a rollback in the freeze: %+v", got)
	}
	if got := w.check(t, "prod", delivery.LaunchPurpose(), 25*time.Hour); got.State != delivery.StateOpen {
		t.Errorf("after the freeze: %+v", got)
	}
	// Another Organization is not frozen by it.
	w.mustCreate(t, w.b, "prod")
	if err = w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		_, _, adm, cerr := w.r.Check(ctx, u, "prod", time.Time{}, delivery.LaunchPurpose())
		if adm.State != delivery.StateOpen {
			t.Errorf("another Organization: %+v", adm)
		}
		return cerr
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAFreezeOfNoEnvironmentHoldsEveryEnvironment(t *testing.T) {
	w := newWorld(t)
	w.mustCreate(t, w.a, "prod")
	w.mustCreate(t, w.a, "dev")
	f, err := w.freeze(t, "", delivery.NewFreeze{Reason: "data center move"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"prod", "dev"} {
		if got := w.check(t, name, delivery.LaunchPurpose(), 0); got.State != delivery.StateRefused || got.Freeze == nil || got.Freeze.ID != f.ID {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Lifting it opens them again; lifting twice, or lifting what is over, is refused.
	lift := func() error {
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			_, lerr := w.r.LiftFreeze(ctx, u, f.ID)
			return lerr
		})
	}
	if err = lift(); err != nil {
		t.Fatal(err)
	}
	if got := w.check(t, "prod", delivery.LaunchPurpose(), 0); got.State != delivery.StateOpen {
		t.Errorf("after the lift: %+v", got)
	}
	if err = lift(); !errors.Is(err, delivery.ErrOver) {
		t.Errorf("lifted twice: %v", err)
	}
	if err = w.do(t, w.b, false, func(ctx context.Context, u *work.Unit) error {
		_, lerr := w.r.LiftFreeze(ctx, u, f.ID)
		return lerr
	}); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("another Organization's freeze: %v", err)
	}
}

func TestFreezeValuesAreChecked(t *testing.T) {
	w := newWorld(t)
	w.mustCreate(t, w.a, "prod")
	hours := func(n float64) time.Duration { return time.Duration(n * float64(time.Hour)) }
	cases := []struct {
		name          string
		reason        string
		start, finish time.Duration // from the unit's now
	}{
		{"no reason", "", hours(1), hours(2)},
		{"a blank reason", "   ", hours(1), hours(2)},
		{"a long reason", strings.Repeat("r", 301), hours(1), hours(2)},
		{"ends before it starts", "r", hours(48), hours(24)},
		{"ends as it starts", "r", hours(24), hours(24)},
		{"over a year", "r", hours(24), hours(24) + delivery.MaxFreezeSpan + time.Second},
		{"already over", "r", -hours(48), -hours(1)},
	}
	for _, c := range cases {
		err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			_, _, cerr := w.r.CreateFreeze(ctx, u, delivery.NewFreeze{Environment: "prod", Reason: c.reason, StartsAt: u.Now().Add(c.start), EndsAt: u.Now().Add(c.finish)})
			return cerr
		})
		if !errors.Is(err, delivery.ErrInvalid) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if _, err := w.freeze(t, "nope", delivery.NewFreeze{}); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("an environment that does not exist: %v", err)
	}
	// A freeze of exactly the longest span, made now, is allowed.
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, _, cerr := w.r.CreateFreeze(ctx, u, delivery.NewFreeze{Reason: "long", StartsAt: u.Now(), EndsAt: u.Now().Add(delivery.MaxFreezeSpan)})
		return cerr
	}); err != nil {
		t.Errorf("a freeze of the longest span: %v", err)
	}
}

func TestTheLimitOfOpenFreezesIsHeldAndALiftedOneFreesAPlace(t *testing.T) {
	w := newWorld(t)
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), delivery.Name, delivery.SettingMaxFreezes, "2"); err != nil {
		t.Fatal(err)
	}
	first, err := w.freeze(t, "", delivery.NewFreeze{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.freeze(t, "", delivery.NewFreeze{}); err != nil {
		t.Fatal(err)
	}
	if _, err = w.freeze(t, "", delivery.NewFreeze{}); !errors.Is(err, delivery.ErrLimit) {
		t.Fatalf("a third: %v", err)
	}
	if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, lerr := w.r.LiftFreeze(ctx, u, first.ID)
		return lerr
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = w.freeze(t, "", delivery.NewFreeze{}); err != nil {
		t.Errorf("after a lift: %v", err)
	}
}

func TestFreezesAreListedNewestEndFirstAndFilteredByState(t *testing.T) {
	w := newWorld(t)
	w.mustCreate(t, w.a, "prod")
	w.mustCreate(t, w.a, "dev")
	_, err := w.freezeFor(t, "prod", "short", 2)
	if err != nil {
		t.Fatal(err)
	}
	long, err := w.freezeFor(t, "", "long", 6)
	if err != nil {
		t.Fatal(err)
	}
	other, err := w.freezeFor(t, "dev", "dev only", 4)
	if err != nil {
		t.Fatal(err)
	}
	list := func(env string, current bool, after delivery.FreezeCursor, size int32) []delivery.Freeze {
		var out []delivery.Freeze
		if lerr := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
			out, err = w.r.ListFreezes(ctx, u, env, current, after, size)
			return err
		}); lerr != nil {
			t.Fatal(lerr)
		}
		return out
	}
	all := list("", false, delivery.FirstFreezePage(), 10)
	if len(all) != 3 || all[0].ID != long.ID || all[1].ID != other.ID {
		t.Fatalf("all: %+v", all)
	}
	if onlyProd := list("prod", false, delivery.FirstFreezePage(), 10); len(onlyProd) != 2 || onlyProd[0].ID != long.ID {
		t.Errorf("prod's own and the Organization-wide ones: %+v", onlyProd)
	}
	page := list("", false, delivery.FirstFreezePage(), 2)
	rest := list("", false, delivery.FreezeCursor{End: page[1].EndsAt, ID: page[1].ID}, 2)
	if len(page) != 2 || len(rest) != 1 || rest[0].Reason != "short" {
		t.Errorf("paging: %+v %+v", page, rest)
	}
	if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, lerr := w.r.LiftFreeze(ctx, u, other.ID)
		return lerr
	}); err != nil {
		t.Fatal(err)
	}
	if current := list("", true, delivery.FirstFreezePage(), 10); len(current) != 2 {
		t.Errorf("current: %+v", current)
	}
}

func TestFreezesOfAnEnvironmentThatIsNotThereAreNotListed(t *testing.T) {
	w := newWorld(t)
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, lerr := w.r.ListFreezes(ctx, u, "nope", false, delivery.FirstFreezePage(), 10)
		return lerr
	}); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("an environment that does not exist: %v", err)
	}
}

func TestCheckingAnUnknownEnvironmentOrOneInAWindow(t *testing.T) {
	w := newWorld(t)
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, _, _, err := w.r.Check(ctx, u, "nope", time.Time{}, delivery.LaunchPurpose())
		return err
	}); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
	e := w.mustCreate(t, w.a, "prod")
	if _, err := w.protect(t, w.a, e.ID, e.Version, delivery.ProtectionChange{Window: ptr(&delivery.Window{Days: []string{"sat"}, From: "00:00", To: "01:00", Outside: "refuse"})}); err != nil {
		t.Fatal(err)
	}
	sunday := time.Date(2026, 1, 4, 12, 0, 0, 0, time.UTC)
	var adm delivery.Admission
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		_, _, adm, err = w.r.Check(ctx, u, "prod", sunday, delivery.LaunchPurpose())
		return err
	}); err != nil || adm.State != delivery.StateRefused || adm.Reason != delivery.ReasonWindowClosed {
		t.Errorf("a refusing window: %+v %v", adm, err)
	}
}

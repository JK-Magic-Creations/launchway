package devices_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices"
)

func created[T any](t *testing.T, w *world, scope tenancy.Scope, what string, fn func(ctx context.Context, u *work.Unit) (T, error)) T {
	t.Helper()
	var out T
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = fn(ctx, u)
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	return out
}

func (w *world) profile(t *testing.T, scope tenancy.Scope, name string) devices.Profile {
	t.Helper()
	return created(t, w, scope, "profile "+name, func(ctx context.Context, u *work.Unit) (devices.Profile, error) {
		return w.r.CreateProfile(ctx, u, devices.NewProfile{Name: name, Description: "d"})
	})
}

func (w *world) version(t *testing.T, scope tenancy.Scope, p devices.Profile, content string) (devices.ProfileVersion, error) {
	t.Helper()
	var v devices.ProfileVersion
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		v, err = w.r.CreateVersion(ctx, u, p.ID, devices.NewVersion{Content: []byte(content), Note: "n"})
		return err
	})
	return v, err
}

func (w *world) mustVersion(t *testing.T, scope tenancy.Scope, p devices.Profile, content string) devices.ProfileVersion {
	t.Helper()
	v, err := w.version(t, scope, p, content)
	return must(t, v, err)
}

func (w *world) target(t *testing.T, scope tenancy.Scope, name string) devices.Target {
	t.Helper()
	return created(t, w, scope, "target "+name, func(ctx context.Context, u *work.Unit) (devices.Target, error) {
		return w.r.CreateTarget(ctx, u, devices.NewTarget{Name: name, Expression: "device.form == 'laptop'"})
	})
}

func (w *world) assign(t *testing.T, scope tenancy.Scope, tg devices.Target, p devices.Profile, number int) (devices.Assignment, error) {
	t.Helper()
	var a devices.Assignment
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		a, err = w.r.CreateAssignment(ctx, u, devices.NewAssignment{Target: tg.ID, Profile: p.ID, Number: number})
		return err
	})
	return a, err
}

func (w *world) getProfile(t *testing.T, scope tenancy.Scope, id uuid.UUID) devices.Profile {
	t.Helper()
	var p devices.Profile
	err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		p, err = w.r.GetProfile(ctx, u, id)
		return err
	})
	return must(t, p, err)
}

// run runs fn in a unit of the first Organization, as a person, and returns its error.
func (w *world) run(t *testing.T, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	return w.do(t, w.a, false, fn)
}

// A version is numbered by its profile, never changes, and carries the checksum of its content with the keys in order: the same
// settings written in another order or with other spaces are the same checksum, and anything else is another.
func TestAVersionIsNumberedAndBoundToItsChecksum(t *testing.T) {
	w := newWorld(t)
	p := w.profile(t, w.a, "laptop-baseline")
	one := w.mustVersion(t, w.a, p, `{"screen_lock_minutes": 5, "disk_encryption": {"required": true}}`)
	two := w.mustVersion(t, w.a, p, `{"disk_encryption":{"required":true},"screen_lock_minutes":5}`)
	three := w.mustVersion(t, w.a, p, `{"disk_encryption":{"required":true},"screen_lock_minutes":6}`)
	if one.Number != 1 || two.Number != 2 || three.Number != 3 {
		t.Errorf("numbers %d %d %d", one.Number, two.Number, three.Number)
	}
	canonical := `{"disk_encryption":{"required":true},"screen_lock_minutes":5}`
	sum := sha256.Sum256([]byte(canonical))
	if one.Checksum != hex.EncodeToString(sum[:]) || two.Checksum != one.Checksum || three.Checksum == one.Checksum {
		t.Errorf("checksums: %s %s %s", one.Checksum, two.Checksum, three.Checksum)
	}
	if got := sha256.Sum256(one.Content); hex.EncodeToString(got[:]) != one.Checksum {
		t.Errorf("the content shown is not what the checksum is of: %s", one.Content)
	}
	if string(one.Content) != canonical || one.Origin != devices.OriginPlatform || one.OriginRef != "" {
		t.Errorf("the version: %s %s %q", one.Content, one.Origin, one.OriginRef)
	}
	if got := w.getProfile(t, w.a, p.ID); got.LatestNumber != 3 {
		t.Errorf("the profile's latest version: %d", got.LatestNumber)
	}
}

// Changing the profile changes no version, and retiring a version changes only the time it was retired.
func TestAVersionIsNeverChangedByItsProfileOrItsRetirement(t *testing.T) {
	w := newWorld(t)
	p := w.profile(t, w.a, "laptop-baseline")
	one := w.mustVersion(t, w.a, p, `{"a":1}`)
	w.mustVersion(t, w.a, p, `{"a":2}`)
	w.mustVersion(t, w.a, p, `{"a":3}`)
	var retired devices.ProfileVersion
	err := w.run(t, func(ctx context.Context, u *work.Unit) error {
		cur, err := w.r.GetProfile(ctx, u, p.ID)
		if err != nil {
			return err
		}
		name := "renamed"
		if _, err = w.r.UpdateProfile(ctx, u, p.ID, cur.Version, devices.ProfileChange{Name: &name}); err != nil {
			return err
		}
		retired, err = w.r.RetireVersion(ctx, u, p.ID, 1)
		return err
	})
	if err != nil || retired.RetiredAt == nil || string(retired.Content) != string(one.Content) || retired.Checksum != one.Checksum || retired.ID != one.ID {
		t.Fatalf("the retired version: %+v, %v", retired, err)
	}
	again := w.run(t, func(ctx context.Context, u *work.Unit) error { _, e := w.r.RetireVersion(ctx, u, p.ID, 1); return e })
	wantErr(t, "retiring a version twice", again, devices.ErrRetired)
	err = w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		page, lerr := w.r.ListVersions(ctx, u, p.ID, 1, 10)
		if lerr == nil && (len(page) != 2 || page[0].Number != 2 || page[1].Number != 3) {
			lerr = fmt.Errorf("the versions after the first: %+v", page)
		}
		return lerr
	})
	if err != nil {
		t.Error(err)
	}
}

func TestAVersionIsAnObjectOfBoundedSize(t *testing.T) {
	w := newWorld(t)
	p := w.profile(t, w.a, "laptop-baseline")
	for name, content := range map[string]string{
		"empty": "", "not json": "{", "an array": "[1]", "a text": `"x"`, "null": "null", "two objects": `{}{}`,
		"too large": `{"k":"` + strings.Repeat("x", 70000) + `"}`,
	} {
		_, err := w.version(t, w.a, p, content)
		wantErr(t, "a version that is "+name, err, devices.ErrInvalid)
	}
	if got := w.getProfile(t, w.a, p.ID); got.LatestNumber != 0 {
		t.Errorf("a refusal numbered a version: %d", got.LatestNumber)
	}
}

func TestAVersionFromARepositoryNamesWhereItWasRead(t *testing.T) {
	w := newWorld(t)
	p := w.profile(t, w.a, "laptop-baseline")
	build := func(in devices.NewVersion) error {
		return w.run(t, func(ctx context.Context, u *work.Unit) error {
			_, err := w.r.CreateVersion(ctx, u, p.ID, in)
			return err
		})
	}
	for name, in := range map[string]devices.NewVersion{
		"a repository version with no reference": {Content: []byte(`{}`), Origin: devices.OriginRepository},
		"a platform version with a reference":    {Content: []byte(`{}`), OriginRef: "abc:profiles/x.json"},
		"another origin":                         {Content: []byte(`{}`), Origin: "dream"},
		"a long reference":                       {Content: []byte(`{}`), Origin: devices.OriginRepository, OriginRef: strings.Repeat("r", 201)},
	} {
		wantErr(t, name, build(in), devices.ErrInvalid)
	}
	if err := build(devices.NewVersion{Content: []byte(`{"a":1.50}`), Origin: devices.OriginRepository, OriginRef: "3f2a9c1:profiles/baseline.json"}); err != nil {
		t.Fatalf("a repository version: %v", err)
	}
	var v devices.ProfileVersion
	err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		v, err = w.r.GetVersion(ctx, u, p.ID, 1)
		return err
	})
	if err != nil || v.OriginRef != "3f2a9c1:profiles/baseline.json" || string(v.Content) != `{"a":1.50}` {
		t.Errorf("the repository version: %+v, %v", v, err)
	}
	other := w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		_, e := w.r.GetVersion(ctx, u, p.ID, 1)
		return e
	})
	wantErr(t, "a version read by another Organization", other, devices.ErrNotFound)
}

// A name is unique among the live profiles and targets of an Organization in any case, and free again once the record is
// retired; another Organization may use it.
func TestANameIsHeldByOneLiveProfileOrTargetInAnyCase(t *testing.T) {
	w := newWorld(t)
	p := w.profile(t, w.a, "Baseline")
	tg := w.target(t, w.a, "Clinic")
	w.profile(t, w.b, "Baseline")
	err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, perr := w.r.CreateProfile(ctx, u, devices.NewProfile{Name: "baseline"})
		return perr
	})
	if !errors.Is(err, devices.ErrTaken) {
		t.Errorf("a profile under a taken name: %v", err)
	}
	err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, terr := w.r.CreateTarget(ctx, u, devices.NewTarget{Name: "CLINIC", Expression: "true"})
		return terr
	})
	if !errors.Is(err, devices.ErrTaken) {
		t.Errorf("a target under a taken name: %v", err)
	}
	if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		if _, rerr := w.r.RetireProfile(ctx, u, p.ID, p.Version); rerr != nil {
			return rerr
		}
		if _, rerr := w.r.RetireTarget(ctx, u, tg.ID, tg.Version); rerr != nil {
			return rerr
		}
		if _, rerr := w.r.CreateProfile(ctx, u, devices.NewProfile{Name: "BASELINE"}); rerr != nil {
			return rerr
		}
		_, rerr := w.r.CreateTarget(ctx, u, devices.NewTarget{Name: "clinic", Expression: "true"})
		return rerr
	}); err != nil {
		t.Errorf("the names of retired records: %v", err)
	}
}

// assigned is a profile with two versions, a target, and the assignment of the first version to it.
func (w *world) assigned(t *testing.T) (devices.Profile, devices.Target, devices.Assignment) {
	t.Helper()
	p := w.profile(t, w.a, "baseline")
	w.mustVersion(t, w.a, p, `{"a":1}`)
	w.mustVersion(t, w.a, p, `{"a":2}`)
	tg := w.target(t, w.a, "clinic")
	a, err := w.assign(t, w.a, tg, p, 1)
	return p, tg, must(t, a, err)
}

// An assignment gives a target one version of a profile, of its own Organization, that exists, once.
func TestAnAssignmentNamesOneVersionOfOneProfileOnce(t *testing.T) {
	w := newWorld(t)
	p, tg, a := w.assigned(t)
	if !a.Live || a.VersionNumber != 1 {
		t.Errorf("the assignment: %+v", a)
	}
	other := w.profile(t, w.b, "baseline")
	w.mustVersion(t, w.b, other, `{"a":1}`)
	_, err := w.assign(t, w.a, tg, p, 3)
	wantErr(t, "a version that does not exist", err, devices.ErrNotFound)
	_, err = w.assign(t, w.a, tg, other, 1)
	wantErr(t, "another Organization's profile", err, devices.ErrNotFound)
	_, err = w.assign(t, w.a, tg, p, 2)
	wantErr(t, "a second assignment of the profile", err, devices.ErrTaken)
}

// Nothing that a live assignment names is retired.
func TestNothingALiveAssignmentNamesIsRetired(t *testing.T) {
	w := newWorld(t)
	p, tg, _ := w.assigned(t)
	profile := w.run(t, func(ctx context.Context, u *work.Unit) error {
		cur, err := w.r.GetProfile(ctx, u, p.ID)
		if err != nil {
			return err
		}
		_, err = w.r.RetireProfile(ctx, u, p.ID, cur.Version)
		return err
	})
	wantErr(t, "retiring an assigned profile", profile, devices.ErrInUse)
	version := w.run(t, func(ctx context.Context, u *work.Unit) error { _, e := w.r.RetireVersion(ctx, u, p.ID, 1); return e })
	wantErr(t, "retiring an assigned version", version, devices.ErrInUse)
	target := w.run(t, func(ctx context.Context, u *work.Unit) error {
		_, e := w.r.RetireTarget(ctx, u, tg.ID, tg.Version)
		return e
	})
	wantErr(t, "retiring a target with an assignment", target, devices.ErrInUse)
}

// An assignment moves to another version of its profile, not to a retired one, and ends as a row that stays.
func TestAnAssignmentMovesAndEnds(t *testing.T) {
	w := newWorld(t)
	p, tg, a := w.assigned(t)
	var moved devices.Assignment
	err := w.run(t, func(ctx context.Context, u *work.Unit) (err error) {
		moved, err = w.r.MoveAssignment(ctx, u, a.ID, a.Version, 2)
		return err
	})
	if err != nil || moved.VersionNumber != 2 || moved.Version != a.Version+1 {
		t.Fatalf("move: %+v, %v", moved, err)
	}
	stale := w.run(t, func(ctx context.Context, u *work.Unit) error {
		_, e := w.r.MoveAssignment(ctx, u, a.ID, a.Version, 1)
		return e
	})
	wantErr(t, "a move at the old version", stale, devices.ErrVersion)
	if err = w.run(t, func(ctx context.Context, u *work.Unit) error { _, e := w.r.RetireVersion(ctx, u, p.ID, 1); return e }); err != nil {
		t.Errorf("retiring the version no assignment names: %v", err)
	}
	back := w.run(t, func(ctx context.Context, u *work.Unit) error {
		_, e := w.r.MoveAssignment(ctx, u, a.ID, moved.Version, 1)
		return e
	})
	wantErr(t, "a move to a retired version", back, devices.ErrRetired)
	var ended devices.Assignment
	err = w.run(t, func(ctx context.Context, u *work.Unit) (err error) {
		ended, err = w.r.RetireAssignment(ctx, u, a.ID, moved.Version)
		return err
	})
	if err != nil || ended.Live || ended.RetiredAt == nil || ended.VersionNumber != 2 {
		t.Fatalf("end: %+v, %v", ended, err)
	}
	twice := w.run(t, func(ctx context.Context, u *work.Unit) error {
		_, e := w.r.RetireAssignment(ctx, u, a.ID, ended.Version)
		return e
	})
	wantErr(t, "ending an assignment twice", twice, devices.ErrRetired)
	// What nothing live names can be retired, and then takes nothing new.
	err = w.run(t, func(ctx context.Context, u *work.Unit) error {
		cur, gerr := w.r.GetProfile(ctx, u, p.ID)
		if gerr != nil {
			return gerr
		}
		if _, gerr = w.r.RetireProfile(ctx, u, p.ID, cur.Version); gerr != nil {
			return gerr
		}
		_, gerr = w.r.RetireTarget(ctx, u, tg.ID, tg.Version)
		return gerr
	})
	if err != nil {
		t.Fatalf("retiring what nothing live names: %v", err)
	}
	_, err = w.version(t, w.a, p, `{}`)
	wantErr(t, "a version of a retired profile", err, devices.ErrRetired)
	_, err = w.assign(t, w.a, tg, p, 2)
	wantErr(t, "an assignment to a retired target", err, devices.ErrRetired)
}

// A target keeps its rule as written and says nothing of members.
func TestATargetKeepsItsRuleAsWrittenAndEachChangeIsAnEntry(t *testing.T) {
	w := newWorld(t)
	tg := w.target(t, w.a, "clinic")
	for name, in := range map[string]devices.NewTarget{
		"no rule": {Name: "x"}, "a blank rule": {Name: "x", Expression: "  "}, "a long rule": {Name: "x", Expression: strings.Repeat("a", 1001)},
		"a rule with a control character": {Name: "x", Expression: "a\x00b"}, "no name": {Expression: "true"},
	} {
		err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { _, e := w.r.CreateTarget(ctx, u, in); return e })
		if !errors.Is(err, devices.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	rule, desc := "device.site == 'clinic-1'", "Clinic one."
	var changed devices.Target
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		changed, err = w.r.UpdateTarget(ctx, u, tg.ID, tg.Version, devices.TargetChange{Expression: &rule, Description: &desc})
		return err
	}); err != nil || changed.Expression != rule || changed.Version != tg.Version+1 {
		t.Fatalf("change: %+v, %v", changed, err)
	}
	var entries []map[string]any
	for _, e := range w.rec.Entries() {
		if e.Kind == devices.KindTargetChanged {
			entries = append(entries, factsOf(t, e))
		}
	}
	if len(entries) != 2 || entries[1]["field"] != "expression" || entries[1]["from_checksum"] == entries[1]["to_checksum"] || entries[1]["from_checksum"] == "" {
		t.Errorf("the entries of the change: %v", entries)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, e := w.r.UpdateTarget(ctx, u, tg.ID, tg.Version, devices.TargetChange{Description: &desc})
		return e
	}); !errors.Is(err, devices.ErrVersion) {
		t.Errorf("a change at the old version: %v", err)
	}
}

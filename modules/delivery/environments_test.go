package delivery_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
)

// A new Organization holds nothing and everything works: the built-in tiers answer, and the first thing that names an environment makes it.
func TestAnOrganizationStartsWithNoEnvironmentsAndAnyOneMayBeMadeOnDemand(t *testing.T) {
	w := newWorld(t)
	if got := w.names(t, w.a); len(got) != 0 {
		t.Fatalf("a new Organization holds %v", got)
	}
	if _, err := w.find(t, w.a, "production"); !errors.Is(err, delivery.ErrNotFound) {
		t.Fatalf("find in an empty Organization: %v", err)
	}
	var made, again delivery.Environment
	var created, createdAgain bool
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		if made, created, err = w.r.Ensure(ctx, u, "prod-eu", ""); err != nil {
			return err
		}
		again, createdAgain, err = w.r.Ensure(ctx, u, "PROD-EU", "staging")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !created || createdAgain || made.ID != again.ID || made.Stage != delivery.StageProduction {
		t.Errorf("ensure: made %+v (%v), again %+v (%v)", made, created, again, createdAgain)
	}
	if got := w.kinds(); !slices.Equal(got, []string{"delivery.environment_created"}) {
		t.Errorf("entries: %v", got)
	}
	// Ensure of a name that is not allowed makes nothing.
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, _, err := w.r.Ensure(ctx, u, "bad name", "")
		return err
	}); !errors.Is(err, delivery.ErrInvalid) {
		t.Errorf("ensure with a bad name: %v", err)
	}
}

func TestEnvironmentsAreMadeInOrderWithTheirStageReadFromTheName(t *testing.T) {
	w := newWorld(t)
	for _, n := range []string{"dev", "qa-1", "stg", "prod"} {
		w.mustCreate(t, w.a, n)
	}
	want := map[string]string{"dev": "dev", "qa-1": "test", "stg": "staging", "prod": "production"}
	var places []int
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		all, err := w.r.List(ctx, u, -1, nil, 100)
		for _, e := range all {
			places = append(places, e.Place)
			if e.Stage != want[e.Name] || e.MinApprovals != 1 || e.SelfApproval != delivery.Inherit || e.EmergencyRollback != delivery.Inherit || e.Version != 1 {
				t.Errorf("%+v", e)
			}
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(places, []int{0, 1, 2, 3}) {
		t.Errorf("places %v", places)
	}
	if got := w.names(t, w.a); !slices.Equal(got, []string{"dev", "qa-1", "stg", "prod"}) {
		t.Errorf("order %v", got)
	}
	// The other Organization holds none of them, and may take the same names.
	if got := w.names(t, w.b); len(got) != 0 {
		t.Errorf("the other Organization holds %v", got)
	}
	w.mustCreate(t, w.b, "prod")
}

// A page is cut at its size and resumed after its last environment.
func TestAPageOfEnvironmentsIsCutAndResumed(t *testing.T) {
	w := newWorld(t)
	for _, n := range []string{"dev", "qa-1", "stg", "prod"} {
		w.mustCreate(t, w.a, n)
	}
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		first, err := w.r.List(ctx, u, -1, nil, 2)
		if err != nil || len(first) != 2 {
			t.Fatalf("first page %v %v", first, err)
		}
		rest, err := w.r.List(ctx, u, int32(min(max(first[1].Place, 0), 1<<30)), []byte(strings.ToLower(first[1].Name)), 10)
		if len(rest) != 2 || rest[0].Name != "stg" {
			t.Errorf("second page %v", rest)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestEnvironmentValuesAreChecked(t *testing.T) {
	w := newWorld(t)
	w.mustCreate(t, w.a, "Production")
	bad := map[string]delivery.NewEnvironment{
		"a name in another case":     {Name: "PRODUCTION"},
		"no name":                    {},
		"a name too long":            {Name: strings.Repeat("a", 65)},
		"a space in the name":        {Name: "my env"},
		"a name that starts a dash":  {Name: "-env"},
		"a reserved name":            {Name: "ensure"},
		"another reserved name":      {Name: "order"},
		"a description too long":     {Name: "e1", Description: strings.Repeat("d", 501)},
		"a tier that is not defined": {Name: "e2", Stage: "uat"},
		"a bad tier key":             {Name: "e3", Stage: "Not A Key"},
		"a bad change setting":       {Name: "e4", ChangeMode: "always"},
		"approvals past the limit":   {Name: "e5", MinApprovals: delivery.MaxApprovals + 1},
		"negative approvals":         {Name: "e5b", MinApprovals: -1},
		"a bad self-approval":        {Name: "e6", SelfApproval: "maybe"},
		"a bad emergency rollback":   {Name: "e7", EmergencyRollback: "never"},
		"a bad window":               {Name: "e8", Window: &delivery.Window{Days: []string{"someday"}}},
	}
	for name, in := range bad {
		_, err := w.create(t, w.a, in)
		want := delivery.ErrInvalid
		if name == "a name in another case" {
			want = delivery.ErrTaken
		}
		if !errors.Is(err, want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := w.names(t, w.a); !slices.Equal(got, []string{"Production"}) {
		t.Errorf("a refused environment was kept: %v", got)
	}
	if _, err := w.create(t, w.a, delivery.NewEnvironment{Name: "ok", MinApprovals: delivery.MaxApprovals}); err != nil {
		t.Errorf("approvals at the limit: %v", err)
	}
}

func TestTheLimitOfEnvironmentsIsHeldArchivedOnesIncluded(t *testing.T) {
	w := newWorld(t)
	w.holds.set(delivery.PermissionProtect, true) // the names here read as production, which only an owner archives
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), delivery.Name, delivery.SettingMaxEnvironments, "2"); err != nil {
		t.Fatal(err)
	}
	w.mustCreate(t, w.a, "one")
	second := w.mustCreate(t, w.a, "two")
	if _, err := w.create(t, w.a, delivery.NewEnvironment{Name: "three"}); !errors.Is(err, delivery.ErrLimit) {
		t.Fatalf("past the limit: %v", err)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.Update(ctx, u, second.ID, second.Version, delivery.Change{Archived: ptr(true)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.create(t, w.a, delivery.NewEnvironment{Name: "three"}); !errors.Is(err, delivery.ErrLimit) {
		t.Errorf("an archived environment does not count: %v", err)
	}
	// Another Organization has its own limit.
	w.mustCreate(t, w.b, "one")
	w.mustCreate(t, w.b, "two")
	w.mustCreate(t, w.b, "three")
}

func TestUpdatingArchivingAndTheVersion(t *testing.T) {
	w := newWorld(t)
	e := w.mustCreate(t, w.a, "staging")
	update := func(version int64, c delivery.Change) (delivery.Environment, error) {
		var out delivery.Environment
		err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
			out, err = w.r.Update(ctx, u, e.ID, version, c)
			return err
		})
		return out, err
	}
	changed, err := update(e.Version, delivery.Change{Description: ptr("pre-production checks")})
	if err != nil || changed.Description != "pre-production checks" || changed.Version != 2 {
		t.Fatalf("description: %+v %v", changed, err)
	}
	if _, err = update(e.Version, delivery.Change{Description: ptr("again")}); !errors.Is(err, delivery.ErrVersion) {
		t.Errorf("a stale version: %v", err)
	}
	same, err := update(changed.Version, delivery.Change{Description: ptr("pre-production checks")})
	if err != nil || same.Version != changed.Version {
		t.Errorf("a change to the values it has changes nothing: %+v %v", same, err)
	}
	if _, err = update(changed.Version, delivery.Change{Description: ptr(strings.Repeat("d", 501))}); !errors.Is(err, delivery.ErrInvalid) {
		t.Errorf("a long description: %v", err)
	}
	archived, err := update(changed.Version, delivery.Change{Archived: ptr(true)})
	if err != nil || !archived.Archived {
		t.Fatalf("archive: %+v %v", archived, err)
	}
	if _, err = update(archived.Version, delivery.Change{Archived: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	want := []string{"delivery.environment_created", "delivery.environment_changed", "delivery.environment_archived", "delivery.environment_unarchived"}
	if got := w.kinds(); !slices.Equal(got, want) {
		t.Errorf("entries %v", got)
	}
	if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, uerr := w.r.Update(ctx, u, uuid.New(), 1, delivery.Change{})
		return uerr
	}); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("an unknown id: %v", err)
	}
	// Another Organization cannot change it.
	if err = w.do(t, w.b, false, func(ctx context.Context, u *work.Unit) error {
		_, uerr := w.r.Update(ctx, u, e.ID, 1, delivery.Change{Archived: ptr(true)})
		return uerr
	}); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("another Organization's environment: %v", err)
	}
}

func TestTheOrderIsSetWholeOrNotAtAll(t *testing.T) {
	w := newWorld(t)
	for _, n := range []string{"a", "b", "c"} {
		w.mustCreate(t, w.a, n)
	}
	order := func(names ...string) error {
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.Order(ctx, u, names) })
	}
	if err := order("c", "A", "b"); err != nil {
		t.Fatal(err)
	}
	if got := w.names(t, w.a); !slices.Equal(got, []string{"c", "a", "b"}) {
		t.Errorf("order %v", got)
	}
	for name, names := range map[string][]string{"one left out": {"a", "b"}, "one twice": {"a", "a", "b"}, "an unknown name": {"a", "b", "z"}, "one too many": {"a", "b", "c", "d"}, "none": nil} {
		if err := order(names...); !errors.Is(err, delivery.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := w.names(t, w.a); !slices.Equal(got, []string{"c", "a", "b"}) {
		t.Errorf("a refused order changed it: %v", got)
	}
	if got := w.kinds(); got[len(got)-1] != "delivery.environments_ordered" || strings.Count(strings.Join(got, ","), "ordered") != 1 {
		t.Errorf("entries %v", got)
	}
	// A new environment goes to the end of the order.
	w.mustCreate(t, w.a, "d")
	if got := w.names(t, w.a); !slices.Equal(got, []string{"c", "a", "b", "d"}) {
		t.Errorf("order %v", got)
	}
}

func TestOnlyAnArchivedEnvironmentIsRemovedWhenItsNameIsTyped(t *testing.T) {
	w := newWorld(t)
	e := w.mustCreate(t, w.a, "old-qa")
	remove := func(version int64, confirm string) error {
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.Delete(ctx, u, e.ID, version, confirm) })
	}
	if err := remove(e.Version, "old-qa"); !errors.Is(err, delivery.ErrInUse) {
		t.Errorf("not archived: %v", err)
	}
	var archived delivery.Environment
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		archived, err = w.r.Update(ctx, u, e.ID, e.Version, delivery.Change{Archived: ptr(true)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := remove(archived.Version, "OLD-QA"); !errors.Is(err, delivery.ErrConfirm) {
		t.Errorf("the name typed in another case: %v", err)
	}
	if err := remove(e.Version, "old-qa"); !errors.Is(err, delivery.ErrVersion) {
		t.Errorf("a stale version: %v", err)
	}
	// A freeze of the environment goes with it.
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, _, err := w.r.CreateFreeze(ctx, u, delivery.NewFreeze{Environment: "old-qa", Reason: "r", StartsAt: u.Now(), EndsAt: u.Now().Add(7200e9)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := remove(archived.Version, "old-qa"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.find(t, w.a, "old-qa"); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("after the removal: %v", err)
	}
	w.mustCreate(t, w.a, "old-qa") // the name is free again
}

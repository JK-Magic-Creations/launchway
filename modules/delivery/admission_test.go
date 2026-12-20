package delivery_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
)

func env(w *delivery.Window) delivery.Environment {
	return delivery.Environment{ID: uuid.New(), Name: "production", Stage: "production", Window: w}
}

func freeze(from, to time.Time, reason string) delivery.Freeze {
	return delivery.Freeze{ID: uuid.New(), Reason: reason, StartsAt: from, EndsAt: to}
}

// at builds a time on the days of the week of 2026-01-05 (a Monday) in UTC.
func at(day, hour, minute int) time.Time {
	return time.Date(2026, 1, 5+day, hour, minute, 0, 0, time.UTC)
}

func TestAdmitWindows(t *testing.T) {
	weekdays := &delivery.Window{Days: []string{"mon", "tue", "wed", "thu", "fri"}, From: "09:00", To: "16:00"}
	cases := []struct {
		name   string
		w      *delivery.Window
		when   time.Time
		state  string
		reason string
		next   time.Time
	}{
		{"no window is always open", nil, at(6, 3, 0), delivery.StateOpen, "", time.Time{}},
		{"inside the window", weekdays, at(2, 10, 30), delivery.StateOpen, "", time.Time{}},
		{"the minute it opens", weekdays, at(2, 9, 0), delivery.StateOpen, "", time.Time{}},
		{"the minute it closes", weekdays, at(2, 16, 0), delivery.StateWaiting, delivery.ReasonWindowClosed, at(3, 9, 0)},
		{"before it opens waits for today", weekdays, at(2, 8, 59), delivery.StateWaiting, delivery.ReasonWindowClosed, at(2, 9, 0)},
		{"a Friday evening waits for Monday", weekdays, at(4, 17, 0), delivery.StateWaiting, delivery.ReasonWindowClosed, at(7, 9, 0)},
		{"a Saturday waits for Monday", weekdays, at(5, 12, 0), delivery.StateWaiting, delivery.ReasonWindowClosed, at(7, 9, 0)},
		{"outside refuse refuses", &delivery.Window{From: "09:00", To: "16:00", Outside: "refuse"}, at(2, 20, 0), delivery.StateRefused, delivery.ReasonWindowClosed, time.Time{}},
		{"over midnight, the evening part", &delivery.Window{From: "22:00", To: "04:00"}, at(2, 23, 0), delivery.StateOpen, "", time.Time{}},
		{"over midnight, the morning part", &delivery.Window{From: "22:00", To: "04:00"}, at(3, 3, 59), delivery.StateOpen, "", time.Time{}},
		{"over midnight, after it closes", &delivery.Window{From: "22:00", To: "04:00"}, at(3, 4, 0), delivery.StateWaiting, delivery.ReasonWindowClosed, at(3, 22, 0)},
		{"over midnight on a Friday night runs into Saturday", &delivery.Window{Days: []string{"fri"}, From: "22:00", To: "04:00"}, at(5, 2, 0), delivery.StateOpen, "", time.Time{}},
		{"over midnight on a Friday night does not start on Saturday", &delivery.Window{Days: []string{"fri"}, From: "22:00", To: "04:00"}, at(5, 23, 0), delivery.StateWaiting, delivery.ReasonWindowClosed, at(11, 22, 0)},
		{"a zone moves the hours", &delivery.Window{From: "09:00", To: "16:00", Zone: "America/New_York"}, at(2, 15, 0), delivery.StateOpen, "", time.Time{}},
		{"a zone moves the hours: closed", &delivery.Window{From: "09:00", To: "16:00", Zone: "America/New_York"}, at(2, 12, 0), delivery.StateWaiting, delivery.ReasonWindowClosed, at(2, 14, 0)},
		{"a window whose from and to are the same fails closed", &delivery.Window{From: "09:00", To: "09:00"}, at(2, 12, 0), delivery.StateRefused, delivery.ReasonWindowClosed, time.Time{}},
		{"a window that cannot be read fails closed", &delivery.Window{From: "9am"}, at(2, 12, 0), delivery.StateRefused, delivery.ReasonWindowClosed, time.Time{}},
	}
	for _, c := range cases {
		got := delivery.Admit(env(c.w), nil, c.when, delivery.LaunchPurpose())
		if got.State != c.state || got.Reason != c.reason || !got.NextOpen.Equal(c.next) {
			t.Errorf("%s: %s %s next %v; want %s %s next %v (%s)", c.name, got.State, got.Reason, got.NextOpen, c.state, c.reason, c.next, got.Detail)
		}
	}
}

func TestAdmitFreezesArchiveAndRollback(t *testing.T) {
	closed := &delivery.Window{From: "09:00", To: "16:00", Outside: "refuse"}
	f := freeze(at(0, 0, 0), at(9, 0, 0), "Year-end")
	got := delivery.Admit(env(nil), []delivery.Freeze{f}, at(2, 12, 0), delivery.LaunchPurpose())
	if got.State != delivery.StateRefused || got.Reason != delivery.ReasonFrozen || got.Freeze == nil || got.Freeze.Reason != "Year-end" {
		t.Errorf("in a freeze: %+v", got)
	}
	if got := delivery.Admit(env(nil), []delivery.Freeze{f}, at(10, 12, 0), delivery.LaunchPurpose()); got.State != delivery.StateOpen {
		t.Errorf("after the freeze: %+v", got)
	}
	if got := delivery.Admit(env(nil), []delivery.Freeze{f}, at(0, 0, 0).Add(-time.Second), delivery.LaunchPurpose()); got.State != delivery.StateOpen {
		t.Errorf("before the freeze starts: %+v", got)
	}
	lifted := f
	lifted.LiftedAt = ptr(at(1, 0, 0))
	if got := delivery.Admit(env(nil), []delivery.Freeze{lifted}, at(2, 12, 0), delivery.LaunchPurpose()); got.State != delivery.StateOpen {
		t.Errorf("a lifted freeze holds nothing: %+v", got)
	}
	// A rollback is never held by a freeze or a window, so that a bad change can always be taken back.
	if got := delivery.Admit(env(closed), []delivery.Freeze{f}, at(2, 3, 0), delivery.PurposeOfRun(delivery.RunFacts{EarlierRelease: true})); got.State != delivery.StateOpen || !got.Exempt {
		t.Errorf("a rollback in a freeze and outside a refusing window: %+v", got)
	}
	archived := env(nil)
	archived.Archived = true
	for _, purpose := range []delivery.Purpose{delivery.LaunchPurpose(), delivery.PurposeOfRun(delivery.RunFacts{EarlierRelease: true})} {
		if got := delivery.Admit(archived, nil, at(2, 12, 0), purpose); got.State != delivery.StateRefused || got.Reason != delivery.ReasonArchived {
			t.Errorf("an archived environment takes no %s: %+v", purpose, got)
		}
	}
}

func TestEffectiveSettingsFollowTheStageUnlessSet(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name      string
		e         delivery.Environment
		prodLike  bool
		change    string
		protected bool
		orgChange string
	}{
		{"production-like follows: record and protected", delivery.Environment{}, true, delivery.ModeRecord, true, ""},
		{"other tiers follow: none and open", delivery.Environment{}, false, delivery.ModeNone, false, ""},
		{"set record in production", delivery.Environment{ChangeMode: delivery.ModeRecord}, true, delivery.ModeRecord, true, ""},
		{"set open in production", delivery.Environment{Protected: &no}, true, delivery.ModeRecord, false, ""},
		{"set protected in dev", delivery.Environment{Protected: &yes, ChangeMode: delivery.ModeRequired}, false, delivery.ModeRequired, true, ""},
		{"the Organization's default is record", delivery.Environment{}, true, delivery.ModeRecord, true, delivery.ModeRecord},
		{"the Organization's default is required", delivery.Environment{}, true, delivery.ModeRequired, true, delivery.ModeRequired},
		{"the Organization's default does not touch other tiers", delivery.Environment{}, false, delivery.ModeNone, false, delivery.ModeRequired},
		{"the environment's own setting wins over the default", delivery.Environment{ChangeMode: delivery.ModeNone}, true, delivery.ModeNone, true, delivery.ModeRequired},
	}
	for _, c := range cases {
		got := delivery.EffectiveOf(c.e, c.prodLike, delivery.Defaults{ChangeMode: c.orgChange})
		if got.ChangeMode != c.change || got.Protected != c.protected || got.ProductionLike != c.prodLike ||
			got.ChangeInherited != (c.e.ChangeMode == "") || got.ProtectedInherited != (c.e.Protected == nil) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestStageOfReadsTheName(t *testing.T) {
	for name, want := range map[string]string{
		"production": "production", "prod": "production", "live": "production", "eu-prod": "production", "prod-eu": "production", "eu-prod-1": "production",
		"prod_eu": "production", "prod.eu": "production", "eu.production": "production", "prod2": "production", "prd": "production", "production2": "production",
		"PROD_EU3": "production", "eu_live.2": "production",
		"staging": "staging", "stg": "staging", "uat": "staging", "preprod": "staging", "Stage": "staging", "stage_1": "staging",
		"test": "test", "qa": "test", "testing": "test", "team-qa": "test", "qa.eu": "test",
		"dev": "dev", "sandbox": "dev", "dev-prod": "production", "dev2": "dev", "test-prodeu": "production", "dev-prod1a": "production", "liveeu": "production",
		// A name that reads as nothing is production, until a person sets its tier.
		"reproduce": "production", "": "production", "protest": "production", "nonprod": "production", "alice": "production", "123": "production",
	} {
		if got := delivery.StageOf(name); got != want {
			t.Errorf("StageOf(%q) = %s, want %s", name, got, want)
		}
	}
	for name, known := range map[string]bool{"prod-eu": true, "test-prodeu": true, "dev": true, "qa.1": true, "alice": false, "": false, "reproduce": false} {
		if _, got := delivery.StageGuess(name); got != known {
			t.Errorf("StageGuess(%q) known = %v, want %v", name, got, known)
		}
	}
}

func TestWindowChecks(t *testing.T) {
	good := []*delivery.Window{nil, {}, {Days: []string{"Monday", "tue"}, From: "00:00", To: "23:59", Zone: "UTC", Outside: "wait"}, {Zone: "Europe/Berlin"}}
	for _, w := range good {
		if err := w.Check(); err != nil {
			t.Errorf("%+v: %v", w, err)
		}
	}
	bad := []*delivery.Window{{Days: []string{"funday"}}, {From: "25:00"}, {To: "noon"}, {Zone: "Mars/Base"}, {Outside: "later"},
		{Days: make([]string, 15)}, {Zone: "Europe/Berlin" + string(make([]byte, 80))}}
	for _, w := range bad {
		if err := w.Check(); err == nil {
			t.Errorf("%+v was accepted", w)
		}
	}
	if got := (*delivery.Window)(nil).Describe(); got != "always open" {
		t.Error(got)
	}
	if got := (&delivery.Window{Days: []string{"mon"}, From: "09:00", To: "16:00", Zone: "UTC"}).Describe(); got != "mon, 09:00 to 16:00 UTC" {
		t.Error(got)
	}
	if got := (&delivery.Window{}).Describe(); got != "every day, 00:00 to 24:00 UTC" {
		t.Error(got)
	}
}

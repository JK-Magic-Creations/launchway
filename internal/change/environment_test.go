package change

import (
	"testing"
	"time"
)

func TestTierOfReadsTheName(t *testing.T) {
	for name, want := range map[string]string{
		"production": TierProduction, "prod": TierProduction, "eu-prod": TierProduction, "prod-eu": TierProduction,
		"staging": TierStaging, "preprod": TierStaging, "test": TierTest, "qa": TierTest,
		"dev": TierDev, "sandbox": TierDev, "product-demo": TierDev, "reproduce": TierDev,
	} {
		if got := TierOf(name); got != want {
			t.Errorf("TierOf(%q) = %s, want %s", name, got, want)
		}
	}
}

func TestModeForDefaultsAndPCI(t *testing.T) {
	cases := []struct {
		tier, setting string
		pci           bool
		want          string
	}{
		{TierProduction, "", false, ModeRequired},
		{TierStaging, "", false, ModeNone},
		{TierDev, ModeRequired, false, ModeRequired},
		{TierProduction, ModeNone, false, ModeNone},
		{TierProduction, ModeNone, true, ModeRequired}, // card-data scope: always
		{TierProduction, "", true, ModeRequired},
		{TierStaging, "", true, ModeNone}, // only production is forced
	}
	for _, c := range cases {
		if got := ModeFor(c.tier, c.setting, c.pci); got != c.want {
			t.Errorf("ModeFor(%s, %q, pci=%v) = %s, want %s", c.tier, c.setting, c.pci, got, c.want)
		}
	}
}

func TestWindow(t *testing.T) {
	w := &Window{Days: []string{"mon", "tue", "wed", "thu", "fri"}, From: "09:00", To: "16:00", Zone: "America/Chicago"}
	if err := w.Check(); err != nil {
		t.Fatal(err)
	}
	chi, _ := time.LoadLocation("America/Chicago")
	mon10 := time.Date(2026, 11, 30, 10, 0, 0, 0, chi) // a Monday
	sat10 := time.Date(2026, 11, 28, 10, 0, 0, 0, chi)
	mon17 := time.Date(2026, 11, 30, 17, 0, 0, 0, chi)
	if !w.Open(mon10) || w.Open(sat10) || w.Open(mon17) {
		t.Errorf("open: mon10=%v sat10=%v mon17=%v", w.Open(mon10), w.Open(sat10), w.Open(mon17))
	}
	if next := w.NextOpen(sat10).In(chi); next.Weekday() != time.Monday || next.Hour() != 9 {
		t.Errorf("next open from Saturday = %v", next)
	}
	if (*Window)(nil).Open(sat10) != true {
		t.Error("no window is always open")
	}
	night := &Window{From: "22:00", To: "04:00"}
	if !night.Open(time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC)) || !night.Open(time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)) || night.Open(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)) {
		t.Error("a window over midnight is wrong")
	}
}

func TestWindowCheckRefusesNonsense(t *testing.T) {
	for _, w := range []Window{{Days: []string{"someday"}}, {From: "9am"}, {Zone: "Mars/Base"}, {Outside: "sulk"}} {
		if err := w.Check(); err == nil {
			t.Errorf("%+v was accepted", w)
		}
	}
}

func TestTierKnownSaysWhetherTheNameSaysIt(t *testing.T) {
	for name, want := range map[string]bool{"prod": true, "eu-staging": true, "qa": true, "dev": true, "blue": false, "green-1": false, "payments": false} {
		if TierKnown(name) != want {
			t.Errorf("TierKnown(%q) = %v", name, !want)
		}
	}
}

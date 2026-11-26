package config

import (
	"testing"

	"github.com/jk-magic-creations/launchway/internal/auth"
)

func TestWorkloadAccessDefaultsOff(t *testing.T) {
	var c Config
	p, err := c.WorkloadPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if d := p.Allow("a", []string{"g"}, "p", "dev", false, auth.AccessShell); d.Allowed {
		t.Fatal("a shell is allowed with no configuration")
	}
	if !p.Limits.Record {
		t.Fatal("recording is on unless switched off")
	}
}

func TestWorkloadAccessConfig(t *testing.T) {
	off := false
	c := Config{WorkloadAccess: WorkloadAccessConfig{Record: &off, IdleTimeout: "5m", MaxDuration: "20m",
		Grants: []WorkloadGrantConfig{{Group: "devs", Permissions: []string{"access.shell"}, Airfields: []string{"dev"}}}}}
	p, err := c.WorkloadPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if p.Limits.Record || p.Limits.Max.Minutes() != 20 || !p.Allow("a", []string{"devs"}, "p", "dev", false, auth.AccessShell).Allowed {
		t.Fatalf("%+v", p.Limits)
	}
	c.WorkloadAccess.IdleTimeout = "soon"
	if _, err := c.WorkloadPolicy(); err == nil {
		t.Fatal("a bad duration was accepted")
	}
}

package config

import (
	"fmt"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
)

// WorkloadAccessConfig is the setting for access to running workloads:
// logs, events, describe, port-forward, shell and debug containers. All of
// it is off until a grant turns it on (docs/guide/access-to-workloads.md).
type WorkloadAccessConfig struct {
	// Grants give permissions on Airfields to a group or a user.
	Grants []WorkloadGrantConfig `yaml:"grants"`
	// Record keeps the terminal stream of shells and debug containers in the
	// blob store. On unless set to false.
	Record *bool `yaml:"record"`
	// IdleTimeout ends a session nobody types in (default 10m); MaxDuration
	// is the longest one lasts (default 1h, at most 8h).
	IdleTimeout string `yaml:"idle_timeout"`
	MaxDuration string `yaml:"max_duration"`
	// SessionsPerUser bounds open sessions per person (default 3).
	SessionsPerUser int `yaml:"sessions_per_user"`
	// ForwardBytes bounds what one port-forward carries (default 64 MiB).
	ForwardBytes int64 `yaml:"forward_bytes"`
}

// WorkloadGrantConfig is one grant.
type WorkloadGrantConfig struct {
	Group       string   `yaml:"group"`
	User        string   `yaml:"user"`
	Permissions []string `yaml:"permissions"`
	Airfields   []string `yaml:"airfields"`
	Projects    []string `yaml:"projects"`
	ReadOnly    bool     `yaml:"read_only"`
}

// WorkloadPolicy returns the grants and limits, checked.
func (c *Config) WorkloadPolicy() (*auth.WorkloadPolicy, error) {
	w := c.WorkloadAccess
	var gs []auth.WorkloadGrant
	for _, g := range w.Grants {
		gs = append(gs, auth.WorkloadGrant{Group: g.Group, User: g.User, Permissions: g.Permissions, Airfields: g.Airfields, Projects: g.Projects, ReadOnly: g.ReadOnly})
	}
	l := auth.WorkloadLimits{Record: w.Record == nil || *w.Record, SessionsPerUser: w.SessionsPerUser, ForwardBytes: w.ForwardBytes}
	for _, d := range []struct {
		name, text string
		into       *time.Duration
	}{{"idle_timeout", w.IdleTimeout, &l.Idle}, {"max_duration", w.MaxDuration, &l.Max}} {
		if d.text == "" {
			continue
		}
		v, err := time.ParseDuration(d.text)
		if err != nil || v < time.Minute {
			return nil, fmt.Errorf("workload_access.%s %q must be a duration of at least 1m, such as 30m", d.name, d.text)
		}
		*d.into = v
	}
	return auth.NewWorkloadPolicy(gs, l)
}

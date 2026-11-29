package api

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"

	"github.com/jk-magic-creations/launchway/internal/auth"
)

// setupRows are the rows of Needs you that are not a Flight: an application that is unhealthy or differs from Git, and
// a Runner that does not answer. They are worked out here, from the same state, so that the viewing filters them like
// everything else. An application belongs to a Repository (the one that Launched it) and follows the filter; a Runner
// is the installation's, so it is for those who manage Runners and only under Everything and My Projects as an
// administrator's; under Mine only an administrator is told, as before.
func (s *Server) setupRows(id *identity, f rowFilter) []homeSetup {
	out := []homeSetup{}
	admin := s.authorize(id, auth.Administer, "")
	if f.Mine && !admin {
		return out
	}
	envs, err := s.Engine.EnvironmentStates(func(p string) bool { return s.authorize(id, auth.Read, p) && f.Keeps(p) })
	if err != nil {
		return out
	}
	type app struct {
		name, health, sync, msg string
		at                      int64
	}
	apps := map[string]app{}
	for _, e := range envs {
		for _, u := range e.Services {
			d := u.Last
			if d == nil || d.Application == "" {
				continue
			}
			snap, at := d.Snapshot, d.ObservedAt
			if u.Live != nil && u.Live.ObservedAt > d.ObservedAt && len(u.Live.Snapshot) > 0 {
				snap, at = u.Live.Snapshot, u.Live.ObservedAt
			}
			var v struct {
				App *struct {
					Found         bool   `json:"found"`
					Sync          string `json:"sync"`
					Health        string `json:"health"`
					HealthMessage string `json:"health_message"`
				} `json:"app"`
			}
			_ = json.Unmarshal(snap, &v)
			a := app{name: d.Application, sync: "Unknown", health: "Unknown", at: at}
			if v.App != nil {
				a.sync, a.health, a.msg = nzs(v.App.Sync, "Unknown"), nzs(v.App.Health, "Unknown"), v.App.HealthMessage
				if !v.App.Found {
					a.sync, a.health = "Unknown", "Missing"
				}
			}
			if had, ok := apps[a.name]; !ok || a.at > had.at {
				apps[a.name] = a
			}
		}
	}
	names := make([]string, 0, len(apps))
	for n := range apps {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		a := apps[n]
		href := "/deployments/applications/" + url.PathEscape(n)
		switch {
		case a.health == "Degraded" || a.health == "Missing":
			out = append(out, homeSetup{Key: "app:" + n, Tone: "bad", Title: n + " is unhealthy", Detail: nzs(a.msg, "Argo CD says the application is not healthy."), Href: href, Button: "Look into it"})
		case a.sync == "OutOfSync":
			out = append(out, homeSetup{Key: "drift:" + n, Tone: "warn", Title: n + " differs from Git", Detail: "The cluster is not what Git says it should be.", Href: href, Button: "See the difference"})
		}
	}
	if s.authorize(id, auth.ReadAny, "") && f.Context.Unit == "" && f.Context.Repository == "" && f.Context.Application == "" && f.Context.Environment == "" {
		if rs, err := s.Engine.Runners(); err == nil {
			for _, r := range rs {
				if !r.Online {
					out = append(out, homeSetup{Key: "runner:" + r.ID, Tone: "warn", Title: fmt.Sprintf("%s is not answering", r.Name), Detail: "Steps sent to it will wait until it is back, or another Runner takes them.", Href: "/settings/runners", Button: "Open Runners"})
				}
			}
		}
	}
	return out
}

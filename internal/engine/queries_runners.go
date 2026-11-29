package engine

import (
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/accept"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// RunnerView is a runner as last seen.
type RunnerView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Executor string `json:"executor"`
	Version  string `json:"version"`
	LastSeen int64  `json:"last_seen"`
	Online   bool   `json:"online"` // seen within RunnerOffline
	// Pool and Targets, for a deploy runner: its runner pool, and the
	// targets it said it serves.
	Pool    string   `json:"pool,omitempty"`
	Targets []string `json:"targets,omitempty"`
	// Images says the runner builds images (it has image builders).
	Images bool `json:"images,omitempty"`

	// Schema 20 and 21. Kind is build or deploy. Auth is how it
	// authenticated: identity (an enrolled runner), shared (the shared
	// runner token, which says nothing about which runner it is) or pool (a
	// deploy pool's token). Pool is "default" for build runners of the
	// default pool.
	Kind   string         `json:"kind,omitempty"`
	Auth   string         `json:"auth,omitempty"`
	Labels []string       `json:"labels,omitempty"`
	OS     string         `json:"os,omitempty"`
	Arch   string         `json:"arch,omitempty"`
	Accept *accept.Config `json:"accept,omitempty"`
	// Identity is the enrolled runner, for one that is.
	Identity *RunnerIdentity `json:"identity,omitempty"`
	// Work is what it holds now.
	Work []RunnerWork `json:"work"`
}

// RunnerWork is a step a runner holds.
type RunnerWork struct {
	Run     string `json:"run"`
	Project string `json:"project"`
	Number  int    `json:"number"`
	Step    string `json:"step"`
}

// Runners lists runners, most recently seen first. Runners not seen for a
// day are forgotten and not listed.
func (e *Engine) Runners() ([]RunnerView, error) { return e.RunnersOf(e.scope0()) }

// RunnersOf lists the runners of one Organization, most recently seen first. Another Organization's runners are not in it.
func (e *Engine) RunnersOf(sc store.Scope) ([]RunnerView, error) {
	if e.knows(schemaIdentity) {
		return e.runnersWithIdentity(sc)
	}
	list, err := e.wall.roster.List(sc, false)
	if err != nil {
		return nil, err
	}
	online := e.now().Add(-RunnerOffline).UnixMilli()
	out := []RunnerView{}
	for _, x := range list {
		r := RunnerView{ID: x.ID, Name: x.Name, Executor: x.Executor, Version: x.Version, LastSeen: x.LastSeen, Pool: x.Pool}
		r.Images = slices.Contains(strings.Fields(x.Features), FeatureImages)
		if x.Targets != "" {
			r.Targets = strings.Split(x.Targets, ",")
		}
		r.Online = r.LastSeen >= online
		out = append(out, r)
	}
	return out, nil
}

// runnersWithIdentity lists runners with what schema 20 records: enrolled runners
// that have not asked for work yet (or were forgotten) included.
func (e *Engine) runnersWithIdentity(sc store.Scope) ([]RunnerView, error) {
	list, err := e.wall.roster.List(sc, true)
	if err != nil {
		return nil, err
	}
	online := e.now().Add(-RunnerOffline).UnixMilli()
	out := []RunnerView{}
	at := map[string]int{}
	for _, x := range list {
		r := RunnerView{ID: x.ID, Name: x.Name, Executor: x.Executor, Version: x.Version, LastSeen: x.LastSeen, Pool: x.Pool, Kind: x.Kind, Auth: x.Auth, OS: x.OS, Arch: x.Arch}
		targets, features, labels, acc := x.Targets, x.Features, x.Labels, x.Accept
		r.Images = slices.Contains(strings.Fields(features), FeatureImages)
		if targets != "" {
			r.Targets = strings.Split(targets, ",")
		}
		if r.Kind == "" { // written by an older server
			r.Kind = PoolBuild
			if r.Pool != "" {
				r.Kind, r.Auth = PoolDeploy, AuthPoolToken
			}
		}
		if r.Auth == "" {
			r.Auth = AuthShared
		}
		if r.Kind == PoolBuild && r.Pool == "" {
			r.Pool = DefaultPool
		}
		r.Labels, r.Accept = splitLabels(labels), decodeAccept(acc)
		r.Online = r.LastSeen >= online
		r.Work = []RunnerWork{}
		at[r.ID] = len(out)
		out = append(out, r)
	}
	idents, err := e.RunnerAuthorityOf(sc).RunnerIdentities()
	if err != nil {
		return nil, err
	}
	for _, id := range idents {
		i, ok := at[id.ID]
		if !ok {
			// Enrolled, but not asking for work: it has not started, it
			// was revoked, or it has been gone for a day.
			i = len(out)
			at[id.ID] = i
			out = append(out, RunnerView{ID: id.ID, Name: id.Name, Executor: id.Executor, Version: id.Version, LastSeen: id.LastSeen,
				Pool: id.Pool, Kind: id.Kind, Auth: AuthIdentity, Labels: id.Labels, OS: id.OS, Arch: id.Arch, Work: []RunnerWork{},
				Online: id.RevokedAt == 0 && id.LastSeen >= online})
		}
		out[i].Identity = id
		if out[i].Pool == "" {
			out[i].Pool = id.Pool
		}
	}
	if sc != e.scope0() {
		// The leases and Flights are the default Organization's until the Flight engine moves (stage S2): no other
		// Organization's runner holds any, whatever its id.
		return out, nil
	}
	work, err := e.db.Query(`SELECT l.runner, l.run_id, runs.project, runs.number, l.step_id FROM leases l JOIN runs ON runs.id = l.run_id
		ORDER BY l.run_id, l.step_id`)
	if err != nil {
		return nil, err
	}
	defer work.Close()
	for work.Next() {
		var runner string
		var w RunnerWork
		if err := work.Scan(&runner, &w.Run, &w.Project, &w.Number, &w.Step); err != nil {
			return nil, err
		}
		if i, ok := at[runner]; ok {
			out[i].Work = append(out[i].Work, w)
		}
	}
	return out, work.Err()
}

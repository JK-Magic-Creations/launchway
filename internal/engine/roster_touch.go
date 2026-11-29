package engine

import (
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// touchRunner records that a runner is alive and what it says it is (the roster of the Organization the server runs on,
// and for an enrolled runner its identity's own last-seen, in the same transaction).
func (e *Engine) touchRunner(r RunnerInfo) {
	if r.ID == "" {
		return
	}
	runnerPools.Store(r.ID, r.Pool)
	row := store.RosterRow{ID: r.ID, Name: r.Name, Executor: r.Executor, Version: r.Version, LastSeen: e.now().UnixMilli(),
		Targets: strings.Join(r.Targets, ","), Pool: r.Pool, Features: r.Features}
	level, identity := store.RosterBasic, false
	switch {
	case e.knows(schemaIdentity):
		if r.Auth == AuthIdentity && e.identityUsable(r.ID) != nil {
			return // revoked a moment ago: it must not look alive again
		}
		level, identity = store.RosterIdentity, r.Auth == AuthIdentity
		row.Name, row.Executor, row.Version = clipText(r.Name, 200), clipText(r.Executor, 50), clipText(r.Version, 100)
		row.Kind, row.Auth, row.Labels, row.Accept = nonEmpty(r.Kind, PoolBuild), r.Auth, labelText(validLabels(r.Labels)), encodeAccept(r)
		row.OS, row.Arch = clipText(r.OS, 50), clipText(r.Arch, 50)
	case e.knows(schemaImages):
		level = store.RosterImages
	case e.knows(schemaDeploy):
		level = store.RosterDeploy
	}
	// An idle poll writes nothing when the roster was told the same facts less than seenEvery ago: liveness is judged in
	// minutes (RunnerOffline, RunnerTimeout), so a runner that polls every second need not rewrite its row every second.
	// A change of any fact, or an interval gone by, writes as before.
	note := rosterNote{facts: fmt.Sprint(row.Name, row.Executor, row.Version, row.Targets, row.Pool, row.Features, row.Kind, row.Auth, row.Labels, row.Accept, row.OS, row.Arch, level, identity), at: row.LastSeen}
	if v, ok := e.rosterSeen.Load(r.ID); ok {
		if p := v.(rosterNote); p.facts == note.facts && note.at-p.at < seenEvery.Milliseconds() && note.at >= p.at {
			return
		}
	}
	if err := e.wall.roster.Touch(e.scope0(), level, row, identity); err != nil {
		e.log.Error("recording runner", "err", err)
		return
	}
	e.rosterSeen.Store(r.ID, note)
}

// rosterNote is what the roster was last told about a runner.
type rosterNote struct {
	facts string
	at    int64
}

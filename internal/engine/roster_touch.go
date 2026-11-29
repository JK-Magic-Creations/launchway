package engine

import (
	"strings"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// touchRunner records that a runner is alive and what it says it is (the roster of the Organization the server runs on,
// and for an enrolled runner its identity's own last-seen). It writes only when a fact changed or the interval has gone by
// (roster_gate.go); an idle poll of an unchanged runner reads nothing and writes nothing here.
func (e *Engine) touchRunner(r RunnerInfo) { e.touchRunnerChecked(r, false) }

// touchRunnerChecked is touchRunner for a caller that has just checked that the runner's identity is usable (Lease does, once
// per poll), so that the check is not read a second time.
func (e *Engine) touchRunnerChecked(r RunnerInfo, identityChecked bool) {
	if r.ID == "" {
		return
	}
	runnerPools.Store(r.ID, r.Pool)
	row := store.RosterRow{ID: r.ID, Name: r.Name, Executor: r.Executor, Version: r.Version, LastSeen: e.now().UnixMilli(),
		Targets: strings.Join(r.Targets, ","), Pool: r.Pool, Features: r.Features}
	level, identity := store.RosterBasic, false
	switch {
	case e.knows(schemaIdentity):
		if r.Auth == AuthIdentity && !identityChecked && e.identityUsable(r.ID) != nil {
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
	facts := rosterFacts{row: row, level: level, identity: identity}
	facts.row.LastSeen = 0
	k, iv := e.rosterKey(e.scope0(), r.ID), e.rosterInterval()
	if !e.roster.due(k, &facts, row.LastSeen, iv) {
		return
	}
	if err := e.wall.roster.Touch(e.scope0(), level, row, identity); err != nil {
		e.log.Error("recording runner", "err", err)
		return
	}
	e.roster.record(k, &facts, row.LastSeen, iv)
}

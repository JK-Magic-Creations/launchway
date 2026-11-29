package engine

import (
	"strings"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// rosterErrorHook sees a failed roster write and says whether to try it again (tests set it: see wall_fixture_test.go).
var rosterErrorHook = func(*Engine, error) bool { return false }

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
	facts := hashFacts(row, level, identity)
	k, iv := e.rosterKey(e.scope0(), r.ID), e.rosterInterval()
	if !e.roster.due(k, &facts, row.LastSeen, iv) {
		return
	}
	err := e.wall.roster.Touch(e.scope0(), level, row, identity)
	if err != nil && rosterErrorHook(e, err) {
		err = e.wall.roster.Touch(e.scope0(), level, row, identity)
	}
	if err != nil {
		e.log.Error("recording runner", "err", err)
		return
	}
	e.roster.record(k, &facts, row.LastSeen, iv)
}

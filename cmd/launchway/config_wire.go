package main

import (
	"context"

	"github.com/jk-magic-creations/launchway/internal/configstore"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/toggles"
	"github.com/jk-magic-creations/launchway/internal/togglestore"
)

// snapshotSource gives the configuration service the toggle ruleset of a
// Repository's environment from the toggles' own in-memory snapshots.
type snapshotSource struct{ svc *togglestore.Service }

func (s snapshotSource) Build(ctx context.Context, project, env string) (*toggles.Ruleset, error) {
	sn, err := s.svc.Current(ctx, project, env)
	if err != nil {
		return nil, err
	}
	return sn.Ruleset, nil
}

// newConfig builds the application configuration service of a server: the
// engine's store, its environments for what is protected and who may approve,
// and the toggles for the OpenFeature side. The change records hook is left
// nil: no change record is made for a configuration change until the change
// records of Environments are wired to configstore.Deps.Recorder.
func newConfig(eng *engine.Engine, tg *togglestore.Service) *configstore.Service {
	if !eng.HasAppConfig() {
		return nil
	}
	d := configstore.Deps{
		Store: eng.AppConfigStore(), Scope: eng.ConfigScope,
		SelfApproval: eng.SelfApprovalAllowed,
		Environments: func() []string {
			var out []string
			for _, e := range eng.Environments() {
				out = append(out, e.Name)
			}
			return out
		},
		Environment: func(name string) configstore.Env {
			for _, e := range eng.Environments() {
				if e.Name != name {
					continue
				}
				out := configstore.Env{Known: true, Protected: e.Protected, MinApprovals: e.MinApprovals, Target: e.Target}
				if e.Reviewers.Restricts() {
					rv := e.Reviewers
					out.MayApprove = rv.Allows
				}
				return out
			}
			return configstore.Env{}
		},
	}
	if tg != nil {
		d.Toggles = snapshotSource{tg}
	}
	return configstore.New(d)
}

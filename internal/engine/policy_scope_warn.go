package engine

import (
	"path"

	"github.com/jk-magic-creations/launchway/internal/policy"
)

// warnUnknownScopeEnvironments warns, for each policy of a source, about each entry of its scope's environments that matches no
// configured environment: the policy then governs nothing there, and a misspelled name is the usual cause. It is a warning and
// not a refusal, because the environments of a server and the policies of a Git source are changed apart.
func (e *Engine) warnUnknownScopeEnvironments(source string, ps []policy.Policy) {
	envs := e.live().envs
	for _, p := range ps {
		for _, pat := range p.Scope.Environments {
			matched := false
			for name := range envs {
				if ok, _ := path.Match(pat, name); ok {
					matched = true
					break
				}
			}
			if !matched {
				e.log.Warn("a policy's scope names an environment that is not configured on this server, so it governs nothing there",
					"source", source, "policy", p.Name, "environment", pat)
			}
		}
	}
}

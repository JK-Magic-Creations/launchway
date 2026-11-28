package engine

import (
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/change"
)

// The change settings of an Environment (docs/guide/changes.md): its tier, whether a Launch to it makes a change
// record and waits, and when Launches are allowed.

// tier is the Environment's tier: the one the configuration names, else read from its name.
func (env Environment) tier() string {
	if env.Tier != "" {
		return env.Tier
	}
	return change.TierOf(env.Name)
}

// changeSetting is the Environment's own change setting with the default filled in (record for the production tier,
// none below it). A Project in the scope of card-data rules can only make it stricter; see changeMode.
func (env Environment) changeSetting() string { return change.ModeFor(env.tier(), env.Change, false) }

// changeMode is what applies to a Launch of a Project here.
func (env Environment) changeMode(pciScope bool) string {
	tier := env.tier()
	if pciScope && (env.Protected || (env.Tier == "" && !change.TierKnown(env.Name))) {
		tier = change.TierProduction // for card data an Environment that is protected, or that says nothing of what it is, is production
	}
	return change.ModeFor(tier, env.Change, pciScope)
}

// checkEnvironmentChange checks an Environment's tier, change setting and window.
func checkEnvironmentChange(env Environment) error {
	if env.Tier != "" && !change.ValidTier(env.Tier) {
		return fmt.Errorf("environment %s: tier %q: write dev, test, staging or production", env.Name, env.Tier)
	}
	if env.Change != "" && !change.ValidMode(env.Change) {
		return fmt.Errorf("environment %s: change %q: write none, record or required", env.Name, env.Change)
	}
	if err := env.Window.Check(); err != nil {
		return fmt.Errorf("environment %s: %w", env.Name, err)
	}
	return nil
}

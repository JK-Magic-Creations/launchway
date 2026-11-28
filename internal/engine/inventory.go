package engine

import (
	"github.com/jk-magic-creations/launchway/internal/store"
)

// The inventory of Projects, as the engine hosts it (internal/store holds the tables, internal/inventory the rules).

// Inventory is the store of Projects, components, the CMDB connection, changes and incidents. Its methods take the
// scope InventoryScope gives.
func (e *Engine) Inventory() *store.Inventory { return e.wall.inventory }

// InventoryScope is the Base the single-Base paths of the server act in.
func (e *Engine) InventoryScope() store.Scope { return e.scope0() }

// inventoryRefusal says why a deploy step of the Repository to the environment is not allowed by the inventory's
// allowed-to-deploy rules, or "". With no rules (every small installation) it is one count and says nothing. A
// database error never stops a Launch: the rules are a guard on top of the environment's own check.
func (e *Engine) inventoryRefusal(flight, environment string) string {
	why, err := e.wall.inventory.DeployRefusal(e.scope0(), flight, environment)
	if err != nil {
		e.log.Warn("the inventory's deploy rules could not be read; the Launch goes on under the environment's own rules", "err", err)
		return ""
	}
	return why
}

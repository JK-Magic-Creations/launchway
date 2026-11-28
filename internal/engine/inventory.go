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

// inventoryRefusal says why a Launch of the Flight to the environment is not allowed by the inventory's allowed-to-launch
// rules, or "". With no rules (every small installation) it is one count and says nothing. It fails closed: when the
// rules cannot be read, the Launch is refused with that said, because a guard that lets everything through when it
// breaks is no guard. A database that does not have the inventory yet (an older schema) has no rules to apply.
func (e *Engine) inventoryRefusal(flight, environment string) string {
	if !e.knows(schemaInventory) {
		return ""
	}
	why, err := e.wall.inventory.DeployRefusal(e.scope0(), flight, environment)
	if err != nil {
		e.log.Warn("the inventory's allowed-to-launch rules could not be read; the Launch is refused", "err", err)
		return "the places this repository may launch to could not be read just now, so the Launch is held back; try again in a moment"
	}
	return why
}

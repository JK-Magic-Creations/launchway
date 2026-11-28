package api

import (
	"context"
	"time"
)

// How often the inventory is kept in step: the built-in refresh needs only what Launchway already knows, and a CMDB is
// read less often than that, so a busy CMDB is not asked more than a person would ask.
const (
	inventoryRefreshEvery = 10 * time.Minute
	inventorySyncEvery    = 30 * time.Minute
)

// StartInventorySync keeps the inventory current until ctx ends: it refreshes the built-in inventory at start and every
// few minutes, and reads the CMDB in charge on a slower schedule. A failure is logged and tried again next time; the
// last outcome is kept with the connection and shown on the Projects page.
func (s *Server) StartInventorySync(ctx context.Context) {
	if s.Engine == nil {
		return
	}
	go func() {
		var lastSync time.Time
		tick := time.NewTicker(inventoryRefreshEvery)
		defer tick.Stop()
		for {
			s.syncOnce(ctx, &lastSync)
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
}

func (s *Server) syncOnce(ctx context.Context, lastSync *time.Time) {
	ctx, cancel := context.WithTimeout(ctx, syncBudget)
	defer cancel()
	m := s.inventoryManager(nil)
	conn, err := m.Store.Connection(m.Scope)
	if err != nil {
		s.Log.Warn("the inventory's connection could not be read", "err", err)
		return
	}
	if conn.Provider != "" && conn.Provider != "builtin" && time.Since(*lastSync) >= inventorySyncEvery {
		*lastSync = time.Now()
		if _, err := m.Sync(ctx); err != nil {
			s.Log.Warn("the CMDB sync failed", "err", err)
		}
		lastRefreshes.Store(s.Engine, time.Now())
		return
	}
	if _, err := m.Refresh(ctx); err != nil {
		s.Log.Warn("the inventory could not be refreshed", "err", err)
	}
	lastRefreshes.Store(s.Engine, time.Now())
}

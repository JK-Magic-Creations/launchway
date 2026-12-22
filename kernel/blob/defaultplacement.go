package blob

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// defaultPlacement is where a kind goes for an Organization that has placed it nowhere: the installation's default store, hosted
// sealing, no retention of its own. ok is false with no default store.
func (s *Service) defaultPlacement(kind string) (Placement, bool) {
	if s.cfg.DefaultStore == "" {
		return Placement{}, false
	}
	return Placement{Kind: kind, Store: s.cfg.DefaultStore, AllowedStores: []string{s.cfg.DefaultStore}, AllowedRegions: []string{}, SealMode: SealHosted, Generation: 1}, true
}

// settlePlacement makes the placement of the default store, in the transaction of the first write of a kind, for an Organization that
// has none for it, and records it as a placement that was set. A placement that is there is left as it is.
func (s *Service) settlePlacement(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx, scope tenancy.Scope, kind string) error {
	p, ok := s.defaultPlacement(kind)
	if !ok {
		return nil
	}
	id, err := newID()
	if err != nil {
		return err
	}
	n, err := q.InsertPlacementIfNone(ctx, blobdb.InsertPlacementIfNoneParams{OrgID: scope.Organization().ID(), ID: id, KindName: kind, Store: p.Store,
		AllowedStores: p.AllowedStores, AllowedRegions: p.AllowedRegions, SealMode: p.SealMode, Now: s.now()})
	if err != nil || n == 0 {
		return err
	}
	return s.record(ctx, tx, scope, event{kind: KindPlacementSet, blobKind: kind, store: p.Store, seal: p.SealMode, generation: p.Generation})
}

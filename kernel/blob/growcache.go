package blob

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// growFacts is what an append needs to know of its object before it writes a byte, and what does not change while the object grows:
// its kind, its store, how it is sealed, the key family of its parts, and the generation of the placement the store was checked
// against (the append's statement refuses a part when the placement has another generation now).
type growFacts struct {
	kind, store, seal string
	family            crypt.ObjectKeyFamily
	generation        int64
}

type growEntry struct {
	facts growFacts
	until time.Time
}

// growCache keeps the facts of growing objects on this server for GrowConfig.CacheTTL, so an append on a server that has its object
// warm writes its bytes and then runs one transaction. It holds at most GrowConfig.CacheEntries, and one Organization at most
// GrowConfig.CacheEntriesPerOrg of them. An Organization at its share makes room among its own entries; when the whole is full, room
// is made in the Organization that holds the most. So an Organization that starts many objects churns its own entries, never those of
// one that holds fewer. Room is made by dropping an entry whose time is up, or else any one.
type growCache struct {
	mu       sync.Mutex
	byOrg    map[uuid.UUID]map[uuid.UUID]growEntry
	total    int
	ttl      time.Duration
	max      int
	perOrg   int
	inflight map[growKey]struct{}
}

type growKey struct{ org, id uuid.UUID }

func newGrowCache(ttl time.Duration, maxEntries, perOrg int) *growCache {
	return &growCache{byOrg: map[uuid.UUID]map[uuid.UUID]growEntry{}, ttl: ttl, max: maxEntries, perOrg: perOrg, inflight: map[growKey]struct{}{}}
}

func (c *growCache) get(org, id uuid.UUID, now time.Time) (growFacts, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.byOrg[org][id]
	if !ok || !now.Before(e.until) {
		return growFacts{}, false
	}
	return e.facts, true
}

// put keeps the facts read at from: their life is counted from before the read, so no entry outlives CacheTTL after what it says
// was true.
func (c *growCache) put(org, id uuid.UUID, f growFacts, from time.Time) {
	if c.ttl <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	mine := c.byOrg[org]
	if _, ok := mine[id]; !ok {
		switch {
		case len(mine) >= c.perOrg:
			c.evict(org, from)
		case c.total >= c.max:
			c.evict(c.largest(), from)
		}
		mine = c.byOrg[org]
		if mine == nil {
			mine = map[uuid.UUID]growEntry{}
			c.byOrg[org] = mine
		}
		c.total++
	}
	mine[id] = growEntry{facts: f, until: from.Add(c.ttl)}
}

// largest is the Organization that holds the most entries.
func (c *growCache) largest() uuid.UUID {
	var most uuid.UUID
	n := -1
	for org, m := range c.byOrg {
		if len(m) > n {
			most, n = org, len(m)
		}
	}
	return most
}

// evict drops one entry of the Organization: the first whose time is up, else the first the map gives.
func (c *growCache) evict(org uuid.UUID, now time.Time) {
	m := c.byOrg[org]
	var first uuid.UUID
	found := false
	for id, e := range m {
		if !now.Before(e.until) {
			first, found = id, true
			break
		}
		if !found {
			first, found = id, true
		}
	}
	if found {
		c.drop(org, first)
	}
}

func (c *growCache) drop(org, id uuid.UUID) {
	m := c.byOrg[org]
	if _, ok := m[id]; !ok {
		return
	}
	delete(m, id)
	c.total--
	if len(m) == 0 {
		delete(c.byOrg, org)
	}
}

func (c *growCache) forget(org, id uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.drop(org, id)
}

// begin marks an append to the object as under way on this server, and says false when one already is: the bytes a part has at
// the store before its statement runs are not yet counted in the quota, and this keeps them to one part per object.
func (c *growCache) begin(org, id uuid.UUID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := growKey{org, id}
	if _, busy := c.inflight[k]; busy {
		return false
	}
	c.inflight[k] = struct{}{}
	return true
}

func (c *growCache) end(org, id uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.inflight, growKey{org, id})
}

// growFactsFor gives the facts of a growing object for an append. On a server that has them warm it asks nothing. Otherwise it reads
// the object in a transaction that only reads (through the door, which refuses an Organization that is being deleted), checks the
// placement still allows its store, derives the key family of its parts, and answers there what it can without writing a byte: a
// part the object already holds, a writer that is not the holder, a part that does not start where the object ends.
func (s *Service) growFactsFor(ctx context.Context, scope tenancy.Scope, id uuid.UUID, token, offset, size int64, sha256hex string) (growFacts, *Appended, error) {
	org := scope.Organization().ID()
	from := s.now()
	if f, ok := s.grow.get(org, id, from); ok {
		return f, nil, nil
	}
	var f growFacts
	var early *Appended
	var stale *blobdb.KernelBlobGrowing
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		g, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: org, ID: id})
		if err != nil {
			return notFound(err)
		}
		if offset != g.PlainSize || g.State != GrowingOpen || g.LeaseToken != token {
			d, derr := s.notAtEnd(ctx, q, tx, scope, g, token, segmentRow{offset: offset, plain: size, plainHex: sha256hex})
			if d != nil {
				early = &Appended{Received: d.Received}
			}
			return derr
		}
		if err = s.gate(ctx, q, org); err != nil {
			return err
		}
		f, err = s.factsOf(ctx, q, tx, scope, g)
		if err == nil && f.generation != g.PlacementGeneration {
			stale = &g
		}
		return err
	})
	if err != nil || early != nil {
		return growFacts{}, early, err
	}
	if stale != nil {
		if err = s.moveGeneration(ctx, scope, *stale, f.generation); err != nil {
			return growFacts{}, nil, err
		}
	}
	s.grow.put(org, id, f, from)
	return f, nil, nil
}

// refreshFacts learns a growing object again after its placement changed, and tells the row the generation it now holds.
func (s *Service) refreshFacts(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (growFacts, error) {
	from := s.now()
	var f growFacts
	var row blobdb.KernelBlobGrowing
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		g, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: scope.Organization().ID(), ID: id})
		if err != nil {
			return notFound(err)
		}
		row = g
		f, err = s.factsOf(ctx, q, tx, scope, g)
		return err
	})
	if err != nil {
		return growFacts{}, err
	}
	if f.generation != row.PlacementGeneration {
		if err = s.moveGeneration(ctx, scope, row, f.generation); err != nil {
			return growFacts{}, err
		}
	}
	s.grow.put(scope.Organization().ID(), id, f, from)
	return f, nil
}

// factsOf checks the placement of a growing object against its store and derives the key family of its parts.
func (s *Service) factsOf(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx, scope tenancy.Scope, g blobdb.KernelBlobGrowing) (growFacts, error) {
	pl, err := placementIn(ctx, q, scope, g.KindName)
	if err != nil {
		return growFacts{}, err
	}
	spec, ok := s.cfg.Stores.get(g.Store)
	if !ok {
		return growFacts{}, fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, g.Store)
	}
	if err = pl.allows(spec); err != nil {
		return growFacts{}, err
	}
	if err = spec.usableBy(scope.Organization().ID()); err != nil {
		return growFacts{}, err
	}
	f := growFacts{kind: g.KindName, store: g.Store, seal: g.SealMode, generation: pl.Generation}
	if g.SealMode == sealHosted {
		f.family, err = s.familyOf(ctx, tx, scope, g)
	}
	return f, err
}

// familyOf derives the key family of the parts of a growing object from the version of the data key it names.
func (s *Service) familyOf(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, g blobdb.KernelBlobGrowing) (crypt.ObjectKeyFamily, error) {
	if s.cfg.Keys == nil {
		return crypt.ObjectKeyFamily{}, ErrNoKeys
	}
	if g.KeyVersion == nil {
		return crypt.ObjectKeyFamily{}, fmt.Errorf("%w: a sealed growing object names no key version", errBadState)
	}
	b := Binding{Org: scope.Organization().ID(), Object: g.ID, Kind: g.KindName}
	f, err := s.cfg.Keys.ObjectKeyFamilyOfVersion(ctx, tx, scope, uint32(max(*g.KeyVersion, 0)), segmentFamilyBinding(b))
	if err != nil {
		return crypt.ObjectKeyFamily{}, fmt.Errorf("deriving the keys of the parts: %w", err)
	}
	return f, nil
}

// moveGeneration tells the row of a growing object the generation of the placement that was checked against its store.
func (s *Service) moveGeneration(ctx context.Context, scope tenancy.Scope, g blobdb.KernelBlobGrowing, generation int64) error {
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		_, err := q.SetGrowingGeneration(ctx, blobdb.SetGrowingGenerationParams{OrgID: scope.Organization().ID(), ID: g.ID, Generation: generation, Was: g.PlacementGeneration})
		return err
	})
}

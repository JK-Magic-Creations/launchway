package blob

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The ways a placement says an object is sealed.
const (
	// SealHosted: the control plane seals the bytes as they pass through it.
	SealHosted = "hosted"
	// SealClient: the uploader seals, with a key of the object that it manages; the control plane never sees plaintext.
	SealClient = "client"
)

// Placement says where the content of a kind of an Organization goes and what policy it is held to.
type Placement struct {
	Kind string
	// Store is where new content of the kind is written.
	Store string
	// AllowedStores is the policy: the stores the Organization allows for the kind. Empty means just Store.
	AllowedStores []string
	// AllowedRegions limits the stores to those in these regions; empty means any.
	AllowedRegions []string
	// RetentionDays is the least time a committed object is kept; zero means none.
	RetentionDays int
	// LifetimeDays is how long an object of the kind lives before it is deleted by itself for this Organization; nil means the default
	// of the kind (KindDecl.LifetimeDays), zero means until it is deleted.
	LifetimeDays *int
	// Undo is how long a deleted object of the kind can be taken back for this Organization; nil means the default of the kind.
	Undo *time.Duration
	// SealMode is SealHosted or SealClient (one way for a kind, never both, so a placement that says hosted can never hold bytes the uploader sealed, and the other way round); empty means SealHosted.
	SealMode string
	// Generation grows with every change. A change that names a generation (not zero) is refused unless it is the current one.
	Generation int64
	UpdatedAt  time.Time
}

func placementOf(r blobdb.GetPlacementRow) Placement {
	p := Placement{Kind: r.KindName, Store: r.Store, AllowedStores: r.AllowedStores, AllowedRegions: r.AllowedRegions,
		RetentionDays: int(r.RetentionDays), SealMode: r.SealMode, Generation: r.Generation, UpdatedAt: r.UpdatedAt}
	if r.LifetimeDays != nil {
		d := int(*r.LifetimeDays)
		p.LifetimeDays = &d
	}
	if r.UndoMs != nil {
		u := time.Duration(*r.UndoMs) * time.Millisecond
		p.Undo = &u
	}
	return p
}

// lifetimeColumn and undoColumn are the nullable columns of the numbers a placement may leave to the kind.
func (p Placement) lifetimeColumn() *int32 {
	if p.LifetimeDays == nil {
		return nil
	}
	d := clamp32(*p.LifetimeDays)
	return &d
}

func (p Placement) undoColumn() *int64 {
	if p.Undo == nil {
		return nil
	}
	u := p.Undo.Milliseconds()
	return &u
}

// allows says whether the policy lets content of the kind be written to the store.
func (p Placement) allows(spec StoreSpec) error {
	if !slices.Contains(p.AllowedStores, spec.ID) {
		return fmt.Errorf("%w: %q is not among the stores allowed for %q", ErrForbiddenStore, spec.ID, p.Kind)
	}
	if len(p.AllowedRegions) > 0 && !slices.Contains(p.AllowedRegions, spec.Region) {
		return fmt.Errorf("%w: %q is in the region %q, which is not allowed for %q", ErrForbiddenStore, spec.ID, spec.Region, p.Kind)
	}
	return nil
}

// normalise fills what is left empty and checks the placement against the registered stores.
func (s *Service) normalise(p Placement) (Placement, error) {
	if _, err := s.kinds.get(p.Kind); err != nil {
		return p, err
	}
	if p.SealMode == "" {
		p.SealMode = SealHosted
	}
	if p.SealMode != SealHosted && p.SealMode != SealClient {
		return p, fmt.Errorf("%w: the seal mode %q is not hosted or client", ErrInvalid, p.SealMode)
	}
	if err := p.checkNumbers(); err != nil {
		return p, err
	}
	if len(p.AllowedStores) == 0 {
		p.AllowedStores = []string{p.Store}
	}
	p.AllowedStores = slices.Compact(slices.Sorted(slices.Values(p.AllowedStores)))
	p.AllowedRegions = append([]string{}, slices.Compact(slices.Sorted(slices.Values(p.AllowedRegions)))...)
	for _, id := range p.AllowedStores {
		if _, ok := s.cfg.Stores.get(id); !ok {
			return p, fmt.Errorf("%w: the store %q is not registered", ErrInvalid, id)
		}
	}
	spec, ok := s.cfg.Stores.get(p.Store)
	if !ok {
		return p, fmt.Errorf("%w: the store %q is not registered", ErrInvalid, p.Store)
	}
	return p, p.allows(spec)
}

// SetPlacement decides where the content of a kind goes for the Organization of the scope, and returns what it decided. A
// store that holds live objects of the kind cannot stop being allowed: that is a move, which needs a migration (RequestMove).
func (s *Service) SetPlacement(ctx context.Context, scope tenancy.Scope, p Placement) (Placement, error) {
	p, err := s.normalise(p)
	if err != nil {
		return Placement{}, err
	}
	var out Placement
	err = s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		org := scope.Organization().ID()
		if gerr := s.gate(ctx, q, org); gerr != nil {
			return gerr
		}
		for _, id := range p.AllowedStores {
			sp, _ := s.cfg.Stores.get(id)
			if gerr := sp.usableBy(org); gerr != nil {
				return gerr
			}
		}
		cur, gerr := q.GetPlacement(ctx, blobdb.GetPlacementParams{OrgID: org, KindName: p.Kind})
		switch {
		case gerr == nil:
			if p.Generation != 0 && p.Generation != cur.Generation {
				return fmt.Errorf("%w: the placement changed since it was read", ErrBusy)
			}
			if uerr := s.checkLeaving(ctx, q, org, cur, p); uerr != nil {
				return uerr
			}
			p.Generation = cur.Generation
			n, uerr := q.UpdatePlacement(ctx, blobdb.UpdatePlacementParams{OrgID: org, KindName: p.Kind, Generation: cur.Generation, Store: p.Store,
				AllowedStores: p.AllowedStores, AllowedRegions: p.AllowedRegions, RetentionDays: clamp32(p.RetentionDays), LifetimeDays: p.lifetimeColumn(), UndoMs: p.undoColumn(), SealMode: p.SealMode, Now: s.now()})
			if uerr != nil || n != 1 {
				return fmt.Errorf("%w: the placement changed at the same time (%w)", ErrBusy, uerr)
			}
			p.Generation++
		case tenancy.IsNoRows(gerr):
			id, ierr := newID()
			if ierr != nil {
				return ierr
			}
			if ierr = q.InsertPlacement(ctx, blobdb.InsertPlacementParams{OrgID: org, ID: id, KindName: p.Kind, Store: p.Store, AllowedStores: p.AllowedStores,
				AllowedRegions: p.AllowedRegions, RetentionDays: clamp32(p.RetentionDays), LifetimeDays: p.lifetimeColumn(), UndoMs: p.undoColumn(), SealMode: p.SealMode, Now: s.now()}); ierr != nil {
				return ierr
			}
			p.Generation = 1
		default:
			return gerr
		}
		p.UpdatedAt = s.now()
		out = p
		return s.audit(ctx, tx, scope.Organization().ID(), AuditEvent{Action: ActionPlacementDecided, Kind: p.Kind, Store: p.Store,
			Detail: fmt.Sprintf("generation %d, allowed %v, regions %v, retention %d days, seal %s", p.Generation, p.AllowedStores, p.AllowedRegions, p.RetentionDays, p.SealMode)})
	})
	return out, err
}

// checkLeaving refuses a change that takes away a store that still holds live objects of the kind, or uploads of it in progress.
func (*Service) checkLeaving(ctx context.Context, q *blobdb.Queries, org uuid.UUID, cur blobdb.GetPlacementRow, next Placement) error {
	for _, id := range append([]string{cur.Store}, cur.AllowedStores...) {
		if slices.Contains(next.AllowedStores, id) && (id != cur.Store || next.Store == id) {
			continue
		}
		holds, err := q.StoreHoldsLiveObjects(ctx, blobdb.StoreHoldsLiveObjectsParams{OrgID: org, KindName: next.Kind, Store: id})
		if err != nil {
			return err
		}
		if holds {
			return fmt.Errorf("%w: %q holds live objects of %q", ErrPlacementInUse, id, next.Kind)
		}
		open, oerr := q.StoreHoldsOpenSessions(ctx, blobdb.StoreHoldsOpenSessionsParams{OrgID: org, KindName: next.Kind, Store: id})
		if oerr != nil {
			return oerr
		}
		if open {
			return fmt.Errorf("%w: %q has uploads of %q in progress; wait for them to end or abort them", ErrPlacementInUse, id, next.Kind)
		}
	}
	return nil
}

// Placement reads the placement of a kind. ErrNoPlacement says there is none.
func (s *Service) Placement(ctx context.Context, scope tenancy.Scope, kind string) (Placement, error) {
	if _, err := s.kinds.get(kind); err != nil {
		return Placement{}, err
	}
	var out Placement
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		p, gerr := placementIn(ctx, q, scope, kind)
		out = p
		return gerr
	})
	return out, err
}

func placementIn(ctx context.Context, q *blobdb.Queries, scope tenancy.Scope, kind string) (Placement, error) {
	r, err := q.GetPlacement(ctx, blobdb.GetPlacementParams{OrgID: scope.Organization().ID(), KindName: kind})
	if tenancy.IsNoRows(err) {
		return Placement{}, fmt.Errorf("%w: %q", ErrNoPlacement, kind)
	}
	if err != nil {
		return Placement{}, err
	}
	return placementOf(r), nil
}

// Placements lists the placements of the Organization (there is at most one for each kind).
func (s *Service) Placements(ctx context.Context, scope tenancy.Scope) ([]Placement, error) {
	var out []Placement
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		rows, lerr := q.ListPlacements(ctx, scope.Organization().ID())
		for _, r := range rows {
			out = append(out, placementOf(blobdb.GetPlacementRow(r)))
		}
		return lerr
	})
	return out, err
}

// RequestMove asks for the content of a kind to move to another store. Moving is a background migration (a job per object that
// copies, verifies, flips the object's store and removes the old bytes) that is not built; this checks that the move would be
// allowed and refuses it, so a caller learns of the policy and of the gap in one answer, and nothing is written.
func (s *Service) RequestMove(ctx context.Context, scope tenancy.Scope, kind, to string) error {
	p, err := s.Placement(ctx, scope, kind)
	if err != nil {
		return err
	}
	spec, ok := s.cfg.Stores.get(to)
	if !ok {
		return fmt.Errorf("%w: the store %q is not registered", ErrInvalid, to)
	}
	if aerr := p.allows(spec); aerr != nil {
		return aerr
	}
	return ErrNotImplemented
}

// checkNumbers refuses a retention, lifetime or undo window outside what the part can honour.
func (p Placement) checkNumbers() error {
	if p.RetentionDays < 0 || p.RetentionDays > 36500 {
		return fmt.Errorf("%w: the retention of %d days is outside 0..36500", ErrInvalid, p.RetentionDays)
	}
	if p.LifetimeDays != nil && (*p.LifetimeDays < 0 || *p.LifetimeDays > maxLifetimeDays) {
		return fmt.Errorf("%w: a lifetime of %d days is outside 0..%d", ErrInvalid, *p.LifetimeDays, maxLifetimeDays)
	}
	if p.Undo != nil && (*p.Undo < minUndoSeconds*time.Second || *p.Undo > maxUndoSeconds*time.Second || *p.Undo%time.Second != 0) {
		return fmt.Errorf("%w: an undo window of %v is outside 1 minute .. 1 year, in whole seconds", ErrInvalid, *p.Undo)
	}
	return nil
}

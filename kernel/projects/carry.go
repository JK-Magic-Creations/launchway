package projects

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// publicCarriedMark is the mark (project_hook_marks) that says the upgrade has decided, once, whether this Organization allows
// public resources. No module has this name.
const publicCarriedMark = "public_carried"

// Listing is what the register holds of a placed resource, beside its Project.
type Listing struct {
	// Visibility is who may read it beyond its grants, as stored: public is read as organization where the Organization does not
	// allow public resources (AllowsPublic).
	Visibility string
	// Hidden says its module leaves it out of its own lists, so a Project's list does too.
	Hidden bool
}

// Listings is what the register holds of each of the ids that is placed.
func (s *Service) Listings(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, ids []uuid.UUID) (map[uuid.UUID]Listing, error) {
	rows, err := projectsdb.New(tx).PlacedResources(ctx, projectsdb.PlacedResourcesParams{OrgID: scope.Organization().ID(), Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Listing, len(rows))
	for _, r := range rows {
		out[r.ID] = Listing{Visibility: r.Visibility, Hidden: r.IsHidden}
	}
	return out, nil
}

// AllowsPublic says whether the Organization lets its resources be read by anyone.
func (s *Service) AllowsPublic(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (bool, error) {
	st, err := s.settings(ctx, projectsdb.New(tx), scope.Organization().ID())
	return st.AllowPublic, err
}

// Carry sets who may read a resource of the module and whether lists leave it out, as the module holds them: what was true of it
// is written whatever the Organization's settings say now, which still decide who reads it. A resource with no place is left alone.
func (s *Service) Carry(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, module, kind string, id uuid.UUID, is Listing) error {
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	if !validVisibility(is.Visibility) {
		is.Visibility = VisibilityPrivate
	}
	rows, err := q.PlacedResources(ctx, projectsdb.PlacedResourcesParams{OrgID: org, Ids: []uuid.UUID{id}})
	if err != nil || len(rows) == 0 || rows[0].Visibility == is.Visibility && rows[0].IsHidden == is.Hidden {
		return err
	}
	full := FullKind(module, kind)
	if err = q.CarryResource(ctx, projectsdb.CarryResourceParams{OrgID: org, ID: id, KindName: full, Visibility: is.Visibility, IsHidden: is.Hidden, Now: s.now()}); err != nil {
		return err
	}
	if rows[0].Visibility == is.Visibility {
		return nil
	}
	return s.record(ctx, tx, scope, KindVisibilityChanged, entry.Ref{Kind: full, ID: id}, map[string]any{"visibility": is.Visibility, "from_visibility": rows[0].Visibility})
}

// CarryPublic is the upgrade's one decision for an Organization: one that had public repositories before this setting held them
// keeps them public, so the setting is turned on for it, and the ledger says the upgrade did so and how many there were. It decides
// once: a person who turns the setting off later is not undone, whatever is found public then.
func (s *Service) CarryPublic(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, public int64) error {
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	marks, err := q.ListHookMarks(ctx, projectsdb.ListHookMarksParams{OrgID: org, RowLimit: maxHookMarks})
	if err != nil || markOf(marks, publicCarriedMark).Module != "" {
		return err
	}
	st, err := s.settings(ctx, q, org)
	if err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if public > 0 && !st.AllowPublic {
		settingsID, nerr := uuid.NewV7()
		if nerr != nil {
			return nerr
		}
		n, uerr := q.UpsertSettings(ctx, projectsdb.UpsertSettingsParams{OrgID: org, ID: settingsID, MaxDepth: clamp16(st.MaxDepth), AllowPublic: true, Now: s.now(), Version: st.Version})
		if uerr != nil {
			return uerr
		}
		if n == 0 {
			return ErrVersion
		}
		if err = s.record(ctx, tx, scope, KindPublicCarried, entry.Ref{Kind: "projects.settings", ID: org}, map[string]any{"public_resources": public}); err != nil {
			return err
		}
	}
	return q.UpsertHookMark(ctx, projectsdb.UpsertHookMarkParams{OrgID: org, ID: id, Module: publicCarriedMark, AfterID: uuid.Nil, IsDone: true, IsSettled: true, Now: s.now()})
}

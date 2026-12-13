package api

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/door"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// Organizations finds the Organization a route is for. It is the one place the request path names an Organization, and it is
// given to the server by its wiring: a handler never has it.
type Organizations interface {
	// Organization returns the Organization with the slug. It returns an error that wraps tenancy.ErrNotFound when there is
	// none and tenancy.ErrNotHere when it lives in another cell.
	Organization(ctx context.Context, slug string) (tenancy.Organization, error)
	// Scope makes the Scope a handler of the Organization is given.
	Scope(org tenancy.Organization) tenancy.Scope
}

type cellOrganizations struct{ cell *admin.Cell }

// Platform opens the transaction for the work of a global route that changes something. The work and the entry of the
// installation's trail that records it are in the one transaction.
type Platform interface {
	// Work runs fn in a transaction bound to no Organization, through the tenancy part's recorded door: the entry of the kind given
	// is written in the same transaction. The caller and the call are in the context of fn.
	Work(ctx context.Context, kind string, who *PlatformCaller, fn func(ctx context.Context, tx tenancy.Tx) error) error
}

// PlatformCaller says who asked for the work, and through which operation and request.
type PlatformCaller = door.Caller

type cellPlatform struct{ cell *admin.Cell }

func (c cellPlatform) Work(ctx context.Context, kind string, who *PlatformCaller, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	return door.Global(ctx, c.cell, kind, *who, fn)
}

// CellPlatform makes the Platform of a server from the Cell it serves.
func CellPlatform(cell *admin.Cell) Platform { return cellPlatform{cell: cell} }

// CellOrganizations resolves Organizations in a cell. The cell is built by the server's wiring.
func CellOrganizations(cell *admin.Cell) Organizations { return cellOrganizations{cell: cell} }

func (c cellOrganizations) Organization(ctx context.Context, slug string) (tenancy.Organization, error) {
	return c.cell.GetBySlug(ctx, slug)
}

func (cellOrganizations) Scope(org tenancy.Organization) tenancy.Scope { return admin.OrgScope(org) }

package tenancy

import (
	"time"

	"github.com/google/uuid"
)

// Organization is a verified Organization of one cell: the thing every piece of work for a customer is done for. The only
// ways to get one are a lookup in the cell's table (Cell.GetByID, Cell.GetBySlug, Cell.Create and the lifecycle calls) and
// the identity seam (Cell.ForPrincipal), which does the same lookup for the Organization a verified principal belongs to.
// Its fields are not exported, so no other package can make one from an id it was handed: an id is not an Organization.
//
// An Organization is a snapshot. Its state is the state when it was looked up; the state a transaction acts on is read
// inside the transaction (see InOrg).
type Organization struct {
	cell      *Cell
	id        uuid.UUID
	slug      string
	name      string
	state     State
	createdAt time.Time
}

// ID is the Organization's id (a UUIDv7). It is the value rows carry in their org_id column.
func (o Organization) ID() uuid.UUID { return o.id }

// Slug is the Organization's URL-safe name. It does not change.
func (o Organization) Slug() string { return o.slug }

// Name is the display name when the Organization was looked up.
func (o Organization) Name() string { return o.name }

// State is the state when the Organization was looked up.
func (o Organization) State() State { return o.state }

// CreatedAt is when the Organization was made.
func (o Organization) CreatedAt() time.Time { return o.createdAt }

// IsZero says whether this is the zero value, not an Organization.
func (o Organization) IsZero() bool { return o.cell == nil }

// Scope is what a piece of work is allowed to act on, and the one thing the door (InOrg) asks for. Today a Scope is an
// Organization. A function that works for an Organization takes a Scope as a parameter, always explicitly: authorisation
// never reads a Scope out of the context (the context carries the Organization's id for logs and audit only, and no
// function turns an id back into a Scope).
//
// A narrower scope, a project say, is added without breaking a caller: Scope is a struct whose fields are not exported,
// so a field for the project can be added beside the Organization, with a constructor (ProjectScope(Organization,
// project id)) that checks the project belongs to the Organization, and the accessor Organization() keeps working on
// every Scope. InOrg binds the Organization in either case, because the wall is per Organization; the narrower part of a
// scope is for the functions that take it (they filter by it, and a test of the wall is where leaks across it show up).
// Nothing builds the narrower scope yet.
type Scope struct{ org Organization }

// OrgScope is the Scope of a whole Organization.
func OrgScope(o Organization) Scope { return Scope{org: o} }

// Organization is the Organization the scope belongs to.
func (s Scope) Organization() Organization { return s.org }

// IsZero says whether the Scope was made from nothing: such a Scope is refused by InOrg (ErrNoScope).
func (s Scope) IsZero() bool { return s.org.IsZero() }

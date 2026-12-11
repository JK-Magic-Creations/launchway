package tenancy

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// The reasons recorded for global work. Each is one constant.
const (
	reasonCreate        = "organization.create"
	reasonList          = "organization.list"
	reasonRename        = "organization.rename"
	reasonSuspend       = "organization.suspend"
	reasonResume        = "organization.resume"
	reasonBeginDeletion = "organization.begin_deletion"
	reasonEndDeletion   = "organization.end_deletion"
)

// Principal is what the identity part gives the tenancy part once it has verified a caller: the Organization the caller
// belongs to. The tenancy part trusts that the principal was verified (signature, session, token), and still checks that
// the Organization exists, is in this cell and is not deleted.
type Principal interface {
	OrganizationID() uuid.UUID
}

// CreateParams says what Create makes.
type CreateParams struct {
	// Slug is the URL-safe name (ValidateSlug). It cannot be changed afterwards.
	Slug string
	// Name is the display name (ValidateName).
	Name string
	// Key, when not empty, is the idempotency key: a retry of the same create, with the same slug and name, returns the
	// Organization the first one made. The same key with a different slug or name is a conflict.
	Key string
}

// Create makes an Organization in this cell, in the active state. The slug and name are checked here and again by the
// table. With a Key a retry is safe: it returns the first Organization instead of making a second.
// Errors: ErrInvalidSlug, ErrReservedSlug, ErrInvalidName, ErrInvalidKey, ErrConflict.
func (c *Cell) Create(ctx context.Context, p CreateParams) (Organization, error) {
	if err := ValidateSlug(p.Slug); err != nil {
		return Organization{}, err
	}
	if err := ValidateName(p.Name); err != nil {
		return Organization{}, err
	}
	var key *string
	if p.Key != "" {
		if err := validateKey(p.Key); err != nil {
			return Organization{}, err
		}
		key = &p.Key
	}
	// A second create with the same key can win the race between the look and the insert: then the look is repeated once,
	// and finds it.
	for attempt := 0; ; attempt++ {
		org, raced, err := c.createOnce(ctx, p, key)
		if !raced || attempt > 0 {
			if raced && err == nil {
				err = fmt.Errorf("%w: the idempotency key is in use", ErrConflict)
			}
			return org, err
		}
	}
}

// createOnce makes the Organization or finds the one this key made. raced is true when the key was taken between the look
// and the insert.
func (c *Cell) createOnce(ctx context.Context, p CreateParams, key *string) (org Organization, raced bool, err error) {
	id, err := newOrganizationID()
	if err != nil {
		return Organization{}, false, err
	}
	err = c.global(ctx, reasonCreate, id, false, func(ctx context.Context, tx data.DBTX) error {
		q := tenancydb.New(tx)
		if key != nil {
			row, gerr := q.GetOrganizationByCreateKey(ctx, key)
			switch {
			case gerr == nil:
				if row.Slug != p.Slug || row.Name != p.Name {
					return fmt.Errorf("%w: the idempotency key was used for another Organization", ErrConflict)
				}
				org, gerr = c.organizationFrom(row)
				return gerr
			case !data.IsNoRows(gerr):
				return gerr
			}
		}
		row, ierr := q.InsertOrganization(ctx, tenancydb.InsertOrganizationParams{ID: id, Slug: p.Slug, Name: p.Name, HomeCell: c.name, CreateKey: key})
		if kind, constraint, ok := data.Violation(ierr); ok && kind == data.UniqueViolation {
			if constraint == "organizations_create_key_key" {
				raced = true
				return ierr
			}
			return fmt.Errorf("%w: the slug %q is taken", ErrConflict, p.Slug)
		}
		if ierr != nil {
			return ierr
		}
		org, ierr = c.organizationFrom(row)
		return ierr
	})
	if raced {
		return Organization{}, true, nil
	}
	return org, false, err
}

// GetByID looks an Organization up by its id. Errors: ErrNotFound, ErrNotHere.
func (c *Cell) GetByID(ctx context.Context, id uuid.UUID) (Organization, error) {
	return c.get(ctx, func(ctx context.Context, q *tenancydb.Queries) (tenancydb.KernelOrganization, error) {
		return q.GetOrganizationByID(ctx, id)
	})
}

// GetBySlug looks an Organization up by its slug. Errors: ErrNotFound, ErrNotHere.
func (c *Cell) GetBySlug(ctx context.Context, slug string) (Organization, error) {
	return c.get(ctx, func(ctx context.Context, q *tenancydb.Queries) (tenancydb.KernelOrganization, error) {
		return q.GetOrganizationBySlug(ctx, slug)
	})
}

func (c *Cell) get(ctx context.Context, find func(ctx context.Context, q *tenancydb.Queries) (tenancydb.KernelOrganization, error)) (Organization, error) {
	var row tenancydb.KernelOrganization
	err := c.unbound(ctx, true, func(ctx context.Context, q *tenancydb.Queries) (err error) {
		row, err = find(ctx, q)
		return err
	})
	if data.IsNoRows(err) {
		return Organization{}, ErrNotFound
	}
	if err != nil {
		return Organization{}, err
	}
	return c.organizationFrom(row)
}

// ForPrincipal is the identity seam: the Organization a verified principal belongs to. Errors: ErrNotFound, ErrNotHere.
func (c *Cell) ForPrincipal(ctx context.Context, p Principal) (Organization, error) {
	return c.GetByID(ctx, p.OrganizationID())
}

// Page sizes of List.
const (
	DefaultPageSize int32 = 100
	MaxPageSize     int32 = 1000
)

// ListParams says which page of Organizations List returns.
type ListParams struct {
	// After is the cursor: the id of the last Organization of the previous page, or the zero id for the first page.
	After uuid.UUID
	// State, when set, lists only Organizations in that state.
	State *State
	// PageSize is how many to return: DefaultPageSize when not above zero, at most MaxPageSize.
	PageSize int32
}

// Page is one page of Organizations.
type Page struct {
	// Items are the Organizations, in id order (the order they were made in).
	Items []Organization
	// Next is the cursor for the page after this one: pass it as After. It is the zero id when there is no more.
	Next uuid.UUID
}

// List returns a page of this cell's Organizations for an operator, in the order they were made, by keyset: the cost of a
// page does not depend on how far into the list it is, and no count is taken. It is global work and is recorded.
func (c *Cell) List(ctx context.Context, p ListParams) (Page, error) {
	size := p.PageSize
	if size <= 0 {
		size = DefaultPageSize
	}
	size = min(size, MaxPageSize)
	var state *string
	if p.State != nil {
		s := string(*p.State)
		state = &s
	}
	var rows []tenancydb.KernelOrganization
	err := c.global(ctx, reasonList, uuid.Nil, true, func(ctx context.Context, tx data.DBTX) (err error) {
		// One more than the page, to know whether there is a next page without counting.
		rows, err = tenancydb.New(tx).ListOrganizations(ctx, tenancydb.ListOrganizationsParams{AfterID: p.After, HomeCell: c.name, State: state, PageSize: size + 1})
		return err
	})
	if err != nil {
		return Page{}, err
	}
	more := len(rows) > int(size)
	rows = rows[:min(len(rows), int(size))]
	page := Page{Items: make([]Organization, 0, len(rows))}
	for _, row := range rows {
		o, oerr := c.organizationFrom(row)
		if oerr != nil {
			return Page{}, oerr
		}
		page.Items = append(page.Items, o)
	}
	if more {
		page.Next = rows[len(rows)-1].ID
	}
	return page, nil
}

// Rename changes the display name (the slug never changes). Errors: ErrInvalidName, ErrNotFound, ErrInvalidState (the
// Organization is being deleted or is deleted).
func (c *Cell) Rename(ctx context.Context, id uuid.UUID, name string) (Organization, error) {
	if err := ValidateName(name); err != nil {
		return Organization{}, err
	}
	return c.change(ctx, reasonRename, id, func(ctx context.Context, q *tenancydb.Queries) (tenancydb.KernelOrganization, error) {
		return q.RenameOrganization(ctx, tenancydb.RenameOrganizationParams{ID: id, HomeCell: c.name, Name: name})
	}, func(Organization) bool { return false })
}

// Suspend stops writes to an Organization: it can still be read. Suspending a suspended Organization is not an error.
// Errors: ErrNotFound, ErrInvalidState.
func (c *Cell) Suspend(ctx context.Context, id uuid.UUID) (Organization, error) {
	return c.step(ctx, reasonSuspend, id, Suspended)
}

// Resume makes a suspended Organization active again. Resuming an active one is not an error.
// Errors: ErrNotFound, ErrInvalidState.
func (c *Cell) Resume(ctx context.Context, id uuid.UUID) (Organization, error) {
	return c.step(ctx, reasonResume, id, Active)
}

// BeginDeletion starts the deletion of an Organization: it stops being served at once (ErrGone), and the sweep then removes
// its rows (see Sweep). It waits for the writes already running to finish, so the sweep starts on a quiet Organization.
// Beginning the deletion of one that is already being deleted is not an error. Errors: ErrNotFound, ErrInvalidState.
func (c *Cell) BeginDeletion(ctx context.Context, id uuid.UUID) (Organization, error) {
	return c.step(ctx, reasonBeginDeletion, id, Deleting)
}

// finishDeletion is the last step of the sweep: the Organization's own row goes to deleted, after every row of every walled
// table is gone.
func (c *Cell) finishDeletion(ctx context.Context, id uuid.UUID) (Organization, error) {
	return c.step(ctx, reasonEndDeletion, id, Deleted)
}

// step moves an Organization one step along the line of states.
func (c *Cell) step(ctx context.Context, reason string, id uuid.UUID, to State) (Organization, error) {
	return c.change(ctx, reason, id, func(ctx context.Context, q *tenancydb.Queries) (tenancydb.KernelOrganization, error) {
		return q.TransitionOrganization(ctx, tenancydb.TransitionOrganizationParams{ID: id, HomeCell: c.name, ToState: string(to), FromStates: to.before()})
	}, func(o Organization) bool { return o.state == to })
}

// change runs one update of the Organization's row as global work. When the update found no row, a look says why: no such
// Organization, or one in a state that does not allow it, or (when already says so) one that is already as asked.
func (c *Cell) change(ctx context.Context, reason string, id uuid.UUID, update func(ctx context.Context, q *tenancydb.Queries) (tenancydb.KernelOrganization, error), already func(Organization) bool) (Organization, error) {
	var out Organization
	err := c.global(ctx, reason, id, false, func(ctx context.Context, tx data.DBTX) error {
		q := tenancydb.New(tx)
		row, err := update(ctx, q)
		if data.IsNoRows(err) {
			row, err = q.GetOrganizationByID(ctx, id)
			if data.IsNoRows(err) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			o, oerr := c.organizationFrom(row)
			if oerr != nil {
				return oerr
			}
			if !already(o) {
				return fmt.Errorf("%w: the Organization is %s", ErrInvalidState, o.state)
			}
			out = o
			return nil
		}
		if err != nil {
			return err
		}
		out, err = c.organizationFrom(row)
		return err
	})
	if err != nil {
		return Organization{}, err
	}
	return out, nil
}

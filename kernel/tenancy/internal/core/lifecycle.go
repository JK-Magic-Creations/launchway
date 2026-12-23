package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// The reasons recorded for global work. Each is one constant.
const (
	reasonCreate        = "organization.create"
	reasonList          = "organization.list"
	reasonSuspend       = "organization.suspend"
	reasonResume        = "organization.resume"
	reasonBeginDeletion = "organization.begin_deletion"
	reasonEndDeletion   = "organization.end_deletion"
	reasonReserveSlugs  = "organization.reserve_slugs"
	reasonSetLimit      = "organization.set_limit"
	// reasonSetModuleSetting and reasonClearModuleSetting are the operator giving an Organization its own value for a setting of
	// a module, and taking it away.
	reasonSetModuleSetting   = "organization.set_module_setting"
	reasonClearModuleSetting = "organization.clear_module_setting"
)

// CreateKeyTTL is how long an idempotency key is remembered: a retry of the same create within a day returns the first
// Organization. After that the key is free again (ClearExpiredCreateKeys removes the rows; a lookup ignores an expired one
// even before then).
const CreateKeyTTL = 24 * time.Hour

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
	// Key, when not empty, is the idempotency key: a retry of the same create by the same principal, with the same slug,
	// within CreateKeyTTL returns the Organization the first one made. The same key with a different slug is
	// a conflict. A key belongs to the principal that made it: another principal's request with the same key is a request
	// of its own and never returns the first principal's Organization.
	Key string
	// By is the verified principal that asks, as the identifier the identity part gives it: a reference, never a name or an
	// address. It is required with a Key.
	By uuid.UUID
	// Also, when not nil, runs in the transaction that makes the Organization, after it is made; not on a retry that finds it.
	Also Also
}

// Also is work in the transaction of a step of an Organization's life, after the step: what must hold exactly when the step does,
// such as a notice for the Organization's ledger or a word to the other servers. It is handed the Organization as it is after the
// step; its error rolls the step back. It does not run when the step finds the Organization already as asked.
type Also func(ctx context.Context, tx Tx, org Organization) error

// Create makes an Organization in this cell, in the active state, and writes an entry to the installation's trail in the same
// transaction. The slug is checked here and again by the table. The display name is not the tenancy part's: it is the customer's content, and is set sealed under the Organization's own key (package profile). With a Key a retry is safe: it returns the first
// Organization instead of making a second.
// Errors: ErrInvalidSlug, ErrReservedSlug, ErrInvalidKey, ErrConflict.
func (c *Cell) Create(ctx context.Context, p CreateParams) (Organization, error) {
	if err := ValidateSlug(p.Slug); err != nil {
		return Organization{}, err
	}
	if p.Key != "" {
		if err := validateKey(p.Key); err != nil {
			return Organization{}, err
		}
		if p.By == uuid.Nil {
			return Organization{}, fmt.Errorf("%w: a key needs the principal that made the request", ErrInvalidKey)
		}
	}
	if err := c.ensureReserved(ctx); err != nil {
		return Organization{}, err
	}
	// A second create with the same key can win the race between the look and the insert: then the look is repeated once,
	// and finds it.
	for attempt := 0; ; attempt++ {
		org, raced, err := c.createOnce(ctx, p)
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
func (c *Cell) createOnce(ctx context.Context, p CreateParams) (org Organization, raced bool, err error) {
	id, err := newOrganizationID()
	if err != nil {
		return Organization{}, false, err
	}
	err = c.global(ctx, reasonCreate, id, func(ctx context.Context, tx data.DBTX) error {
		q := tenancydb.New(tx)
		now := c.clock.Now()
		if p.Key != "" {
			found, replay, ferr := c.replayOf(ctx, q, p, now)
			if ferr != nil || replay {
				org = found
				return ferr
			}
		}
		row, ierr := q.InsertOrganization(ctx, tenancydb.InsertOrganizationParams{ID: id, Slug: p.Slug, HomeCell: c.name})
		if ierr != nil {
			return insertFailure(ierr, p.Slug)
		}
		if p.Key != "" {
			keyID, kerr := uuid.NewV7()
			if kerr != nil {
				return kerr
			}
			kerr = q.InsertCreateKey(ctx, tenancydb.InsertCreateKeyParams{ID: keyID, PrincipalRef: &p.By, IdemKey: p.Key, OrganizationID: id, Slug: p.Slug, ExpiresAt: now.Add(CreateKeyTTL)})
			if kind, _, ok := data.Violation(kerr); ok && kind == data.UniqueViolation {
				raced = true
				return kerr
			}
			if kerr != nil {
				return kerr
			}
		}
		if org, ierr = c.organizationFrom(row); ierr != nil || p.Also == nil {
			return ierr
		}
		return p.Also(ctx, tx, org)
	})
	if raced {
		return Organization{}, true, nil
	}
	return org, false, err
}

// insertFailure says what a refused insert of an Organization means: a taken slug, a reserved word, or something else.
func insertFailure(err error, slug string) error {
	kind, constraint, ok := data.Violation(err)
	switch {
	case ok && kind == data.UniqueViolation:
		return fmt.Errorf("%w: the slug %q is taken", ErrConflict, slug)
	case ok && kind == data.CheckViolation && constraint == "organizations_slug_reserved":
		return fmt.Errorf("%w: %q", ErrReservedSlug, slug)
	}
	return err
}

// replayOf looks for the unexpired key of this principal: when there is one, it returns the Organization it made (replay is
// true) or ErrConflict when the parameters differ. An expired key of the same name is removed so the request can use it again.
func (c *Cell) replayOf(ctx context.Context, q *tenancydb.Queries, p CreateParams, now time.Time) (org Organization, replay bool, err error) {
	keys, err := q.FindCreateKey(ctx, tenancydb.FindCreateKeyParams{PrincipalRef: &p.By, IdemKey: p.Key, Now: now})
	if err != nil {
		return Organization{}, false, err
	}
	if len(keys) == 0 {
		return Organization{}, false, q.DeleteExpiredCreateKey(ctx, tenancydb.DeleteExpiredCreateKeyParams{PrincipalRef: &p.By, IdemKey: p.Key, Now: now})
	}
	if keys[0].Slug != p.Slug {
		return Organization{}, true, fmt.Errorf("%w: the idempotency key was used for another Organization", ErrConflict)
	}
	row, err := q.GetOrganizationByID(ctx, keys[0].OrganizationID)
	if err != nil {
		return Organization{}, true, err
	}
	org, err = c.organizationFrom(row)
	return org, true, err
}

// ClearExpiredCreateKeys removes one batch of expired idempotency keys and says how many it removed: the entry point the jobs
// part will schedule, repeated until it returns less than batch. It is bookkeeping and records nothing: a key that expired
// changes nothing an Organization or an auditor sees.
func (c *Cell) ClearExpiredCreateKeys(ctx context.Context, batch int32) (int64, error) {
	batch = min(max(batch, 1), MaxPageSize)
	var removed int64
	err := c.housekeep(ctx, false, func(ctx context.Context, tx data.DBTX) (err error) {
		removed, err = tenancydb.New(tx).ClearExpiredCreateKeys(ctx, tenancydb.ClearExpiredCreateKeysParams{Now: c.clock.Now(), BatchSize: batch})
		return err
	})
	return removed, err
}

// ReserveSlug adds a word to the list of slugs no Organization may take. It blocks new Organizations from taking the word and
// does not rename the ones that already hold it.
func (c *Cell) ReserveSlug(ctx context.Context, word, reason string) error {
	if err := ValidateSlug(word); err != nil && !errors.Is(err, ErrInvalidSlug) {
		return err
	}
	if !wordsPattern.MatchString(word) || len(word) > maxSlug || reason == "" || len(reason) > 200 {
		return fmt.Errorf("%w: a reserved word is lower-case words joined by hyphens, with a reason", ErrInvalidSlug)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return c.global(ctx, reasonReserveSlugs, uuid.Nil, func(ctx context.Context, tx data.DBTX) error {
		return tenancydb.New(tx).ReserveSlug(ctx, tenancydb.ReserveSlugParams{ID: id, Word: word, Reason: reason})
	})
}

// ensureReserved puts the kernel's own reserved words into the table once per Cell, before the first Organization is made.
func (c *Cell) ensureReserved(ctx context.Context) error {
	c.reserved.Lock()
	defer c.reserved.Unlock()
	if c.reservedDone {
		return nil
	}
	err := c.global(ctx, reasonReserveSlugs, uuid.Nil, func(ctx context.Context, tx data.DBTX) error {
		q := tenancydb.New(tx)
		for _, w := range reservedSlugs() {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if err = q.ReserveSlug(ctx, tenancydb.ReserveSlugParams{ID: id, Word: w, Reason: "kept for the product's own addresses and words"}); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		c.reservedDone = true
	}
	return err
}

// Migrated says whether the cell's database has had the kernel's migration of the name, for a part whose work waits for a removing one
// (data.Pool.Migrated).
func (c *Cell) Migrated(ctx context.Context, name string) (bool, error) {
	return c.pool.Migrated(ctx, data.KernelName, name)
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
	row, err := c.getRow(ctx, find)
	if err != nil {
		return Organization{}, err
	}
	return c.organizationFrom(row)
}

// getRow is the Organization's row as the table holds it. Errors: ErrNotFound.
func (c *Cell) getRow(ctx context.Context, find func(ctx context.Context, q *tenancydb.Queries) (tenancydb.KernelOrganization, error)) (tenancydb.KernelOrganization, error) {
	var row tenancydb.KernelOrganization
	err := c.unbound(ctx, true, func(ctx context.Context, q *tenancydb.Queries) (err error) {
		row, err = find(ctx, q)
		return err
	})
	if data.IsNoRows(err) {
		return tenancydb.KernelOrganization{}, ErrNotFound
	}
	return row, err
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
	return c.list(ctx, p, func(ctx context.Context, fn func(ctx context.Context, tx data.DBTX) error) error {
		return c.global(ctx, reasonList, uuid.Nil, fn)
	})
}

// Deleting returns a page of this cell's Organizations that are being deleted, for the sweep that finishes them, and records
// nothing: the sweep looks every period, and what it then deletes is recorded when the deletion ends.
func (c *Cell) Deleting(ctx context.Context, after uuid.UUID) (Page, error) {
	deleting := Deleting
	return c.list(ctx, ListParams{After: after, State: &deleting}, func(ctx context.Context, fn func(ctx context.Context, tx data.DBTX) error) error {
		return c.housekeep(ctx, true, fn)
	})
}

// Walk returns a page of this cell's Organizations in the order they were made, in every state, by keyset after the id given, and
// records nothing. It is for a reader that must go through every Organization of the cell, as a check at the server's start does,
// and would otherwise add a recorded entry to the installation's trail for every page of every start. The Organizations come with
// their states: one that is being deleted is refused by the door that opens it (ErrGone), and the reader skips it. The size is
// bounded as List's is.
func (c *Cell) Walk(ctx context.Context, after uuid.UUID, size int32) (Page, error) {
	return c.list(ctx, ListParams{After: after, PageSize: size}, func(ctx context.Context, fn func(ctx context.Context, tx data.DBTX) error) error {
		return c.housekeep(ctx, true, fn)
	})
}

// HomeCells names every cell that an Organization of the database lives in.
func (c *Cell) HomeCells(ctx context.Context) (names []string, err error) {
	err = c.housekeep(ctx, true, func(ctx context.Context, tx data.DBTX) (err error) {
		names, err = tenancydb.New(tx).ListHomeCells(ctx)
		return err
	})
	return names, err
}

// list is List in the door it is given.
func (c *Cell) list(ctx context.Context, p ListParams, door func(ctx context.Context, fn func(ctx context.Context, tx data.DBTX) error) error) (Page, error) {
	size := p.PageSize
	if size <= 0 {
		size = DefaultPageSize
	}
	size = min(size, MaxPageSize)
	var rows []tenancydb.KernelOrganization
	err := door(ctx, func(ctx context.Context, tx data.DBTX) (err error) {
		// One more than the page, to know whether there is a next page without counting.
		q := tenancydb.New(tx)
		if p.State == nil {
			rows, err = q.ListOrganizations(ctx, tenancydb.ListOrganizationsParams{AfterID: p.After, HomeCell: c.name, PageSize: size + 1})
			return err
		}
		rows, err = listInState(ctx, q, *p.State, p.After, c.name, size+1)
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

// listInState runs the list query of one state: each state has a query of its own (see queries/organizations.sql).
func listInState(ctx context.Context, q *tenancydb.Queries, state State, after uuid.UUID, cell string, n int32) ([]tenancydb.KernelOrganization, error) {
	switch state {
	case Active:
		return q.ListActiveOrganizations(ctx, tenancydb.ListActiveOrganizationsParams{AfterID: after, HomeCell: cell, PageSize: n})
	case Suspended:
		return q.ListSuspendedOrganizations(ctx, tenancydb.ListSuspendedOrganizationsParams{AfterID: after, HomeCell: cell, PageSize: n})
	case Deleting:
		return q.ListDeletingOrganizations(ctx, tenancydb.ListDeletingOrganizationsParams{AfterID: after, HomeCell: cell, PageSize: n})
	case Deleted:
		return q.ListDeletedOrganizations(ctx, tenancydb.ListDeletedOrganizationsParams{AfterID: after, HomeCell: cell, PageSize: n})
	}
	return nil, fmt.Errorf("%w: there is no state %q", ErrInvalidState, state)
}

// Suspend stops writes to an Organization: it can still be read. Suspending a suspended Organization is not an error.
// Errors: ErrNotFound, ErrInvalidState.
func (c *Cell) Suspend(ctx context.Context, id uuid.UUID) (Organization, error) {
	return c.SuspendAlso(ctx, id, nil)
}

// SuspendAlso is Suspend with more work in its transaction (see Also).
func (c *Cell) SuspendAlso(ctx context.Context, id uuid.UUID, also Also) (Organization, error) {
	return c.stepWith(ctx, reasonSuspend, id, Suspended, nil, nil, also)
}

// Resume makes a suspended Organization active again. Resuming an active one is not an error.
// Errors: ErrNotFound, ErrInvalidState.
func (c *Cell) Resume(ctx context.Context, id uuid.UUID) (Organization, error) {
	return c.ResumeAlso(ctx, id, nil)
}

// ResumeAlso is Resume with more work in its transaction (see Also).
func (c *Cell) ResumeAlso(ctx context.Context, id uuid.UUID, also Also) (Organization, error) {
	return c.stepWith(ctx, reasonResume, id, Active, nil, nil, also)
}

// BeginDeletion starts the deletion of an Organization: it stops being served at once (ErrGone), and the sweep then removes
// what its participants keep and its rows (see Sweep). It waits for the writes already running to finish, then asks every
// participant of the cell whether the Organization may go (see Participant): when one refuses, nothing has changed and the
// error is ErrDeletionRefused with the participant's reason; when one fails to answer, or takes too long, nothing has
// changed either and the error names it. The names of the participants are recorded with the step, so a sweep by a server
// that lacks one deletes nothing (ErrParticipantMissing). One start of a deletion at a time asks the participants in this
// process: another waits for it, or for its own context. Beginning the deletion of one that is already being deleted is not
// an error and asks nobody. Errors: ErrNotFound, ErrInvalidState, ErrDeletionRefused.
func (c *Cell) BeginDeletion(ctx context.Context, id uuid.UUID) (Organization, error) {
	return c.BeginDeletionAlso(ctx, id, nil)
}

// BeginDeletionAlso is BeginDeletion with more work in its transaction, after every participant agreed (see Also).
func (c *Cell) BeginDeletionAlso(ctx context.Context, id uuid.UUID, also Also) (Organization, error) {
	// A deletion that could not finish never begins: deleting has no way back.
	if _, err := c.sweptTables(ctx); err != nil {
		return Organization{}, err
	}
	if len(c.participants) > 0 {
		select {
		case c.starting <- struct{}{}:
			defer func() { <-c.starting }()
		case <-ctx.Done():
			return Organization{}, ctx.Err()
		}
	}
	return c.stepWith(ctx, reasonBeginDeletion, id, Deleting, c.participantNames(), func(inside context.Context, q *tenancydb.Queries, stepped tenancydb.KernelOrganization) error {
		// The step is made and not committed, and the Organization's lock is held: the participants read, through the door
		// and on the caller's context, an Organization no writer can change, and a refusal rolls the step back.
		o, err := c.organizationFrom(stepped)
		if err != nil {
			return err
		}
		if stepped.PreviousState != nil {
			// What the participants are handed is the Organization as every other transaction still sees it.
			o.state = State(*stepped.PreviousState)
		}
		if err = c.refusal(ctx, o); err != nil {
			return err
		}
		// The creation keys of an Organization that is going away are of no use to anyone.
		return q.ClearCreateKeysOfOrganization(inside, id)
	}, also)
}

// finishDeletion is the last step of the sweep: the Organization's own row goes to deleted, after every row of every walled
// table is gone.
func (c *Cell) finishDeletion(ctx context.Context, id uuid.UUID) (Organization, error) {
	return c.step(ctx, reasonEndDeletion, id, Deleted)
}

// step moves an Organization one step along the line of states.
func (c *Cell) step(ctx context.Context, reason string, id uuid.UUID, to State) (Organization, error) {
	return c.stepWith(ctx, reason, id, to, nil, nil, nil)
}

// stepWith is step with more work in the same transaction. The Organization's lock is taken exclusively first: the step
// waits for the writers already running and every writer after it sees the new state. erasers, when not nil, are the names
// of the participants of a deletion, written with the step to deleting (the table refuses them with any other).
func (c *Cell) stepWith(ctx context.Context, reason string, id uuid.UUID, to State, erasers []string, more func(ctx context.Context, q *tenancydb.Queries, row tenancydb.KernelOrganization) error, also Also) (Organization, error) {
	return c.change(ctx, reason, id, func(ctx context.Context, tx Tx, q *tenancydb.Queries) (tenancydb.KernelOrganization, error) {
		if err := q.LockOrganizationForChange(ctx, id); err != nil {
			return tenancydb.KernelOrganization{}, err
		}
		row, err := q.TransitionOrganization(ctx, tenancydb.TransitionOrganizationParams{ID: id, HomeCell: c.name, ToState: string(to), FromStates: to.before(), Erasers: erasers})
		if err == nil && more != nil {
			err = more(ctx, q, row)
		}
		if err == nil && also != nil {
			var o Organization
			if o, err = c.organizationFrom(row); err == nil {
				err = also(ctx, tx, o)
			}
		}
		return row, err
	}, func(o Organization) bool { return o.state == to })
}

// change runs one update of the Organization's row as global work. When the update found no row, a look says why: no such
// Organization, or one in a state that does not allow it, or (when already says so) one that is already as asked.
func (c *Cell) change(ctx context.Context, reason string, id uuid.UUID, update func(ctx context.Context, tx Tx, q *tenancydb.Queries) (tenancydb.KernelOrganization, error), already func(Organization) bool) (Organization, error) {
	var out Organization
	err := c.global(ctx, reason, id, func(ctx context.Context, tx data.DBTX) error {
		q := tenancydb.New(tx)
		row, err := update(ctx, tx, q)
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

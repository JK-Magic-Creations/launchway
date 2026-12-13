// Package orgs is what an operator does to the Organizations of the installation: create one (with its keys, its name and the
// invitation of its first Owner), list them and read one, suspend and resume one with a reason from a closed list, begin the
// deletion of one and follow it, and issue the first Owner's invitation again while the Organization has no member. Every
// operation is recorded in the installation's trail in the operator's name, by the tenancy part, in the transaction of the change;
// an Organization learns in its own ledger of what changes it (its creation, its suspension and resumption, an invitation).
// Nothing here reads an Organization's data: an operator sees its id, slug, state and times, never its name, its members or its
// content.
package orgs

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/profile"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// The kinds of the entries this part writes in an Organization's ledger, in the operator's name.
const (
	KindCreated   entry.Kind = "orgs.organization.created"
	KindSuspended entry.Kind = "orgs.organization.suspended"
	KindResumed   entry.Kind = "orgs.organization.resumed"
)

// Reasons are the reasons an operator may give for suspending or resuming an Organization: a closed list, so the record says why
// in words every reader understands, and no free text an operator could fill with anything.
func Reasons() []string {
	return []string{"billing", "abuse", "security", "legal", "owner_request", "maintenance", "resolved"}
}

// Errors of the part.
var (
	// ErrReason: the reason is not one of Reasons.
	ErrReason = errors.New("orgs: the reason is not one of the list")
	// ErrConfig: the part cannot be made from its configuration.
	ErrConfig = errors.New("orgs: the part cannot be made")
)

// LedgerKinds are the kinds this part writes in an Organization's ledger.
func LedgerKinds() []entry.Spec {
	reason := entry.Field{Name: "reason", Type: entry.FieldString, Max: 20}
	return []entry.Spec{
		{Kind: KindCreated, Explain: "An operator created the Organization.", Fields: []entry.Field{{Name: "slug", Type: entry.FieldString, Max: 40}}},
		{Kind: KindSuspended, Explain: "An operator suspended the Organization: it can be read and not changed until it is resumed.", Fields: []entry.Field{reason}},
		{Kind: KindResumed, Explain: "An operator resumed the Organization: it can be changed again.", Fields: []entry.Field{reason}},
	}
}

// DeclareKinds declares the kinds this part writes in an Organization's ledger.
func DeclareKinds(reg *entry.Registry) error { return reg.Declare("orgs", LedgerKinds()...) }

// Recorder writes an entry in an Organization's ledger, in its transaction (the records part).
type Recorder interface {
	Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error
}

// Config is what the part is made from.
type Config struct {
	Cell     *admin.Cell
	Keys     *crypt.Service
	Profiles *profile.Profiles
	Access   People
	Recorder Recorder
	// Origin is the installation's public origin: the links of invitations open its page /join.
	Origin string
}

// People is what the identity part does for this one: issue the first Owner's invitation, and stop the members' sessions once a
// deletion begins. *access.Service is it.
type People interface {
	IssueFirstOwnerInvitation(ctx context.Context, org uuid.UUID) (access.Invitation, error)
	OrganizationGone(ctx context.Context, org uuid.UUID) error
}

// Service is the part.
type Service struct {
	cell     *admin.Cell
	keys     *crypt.Service
	profiles *profile.Profiles
	access   People
	rec      Recorder
	origin   string
}

// New makes the part.
func New(cfg Config) (*Service, error) {
	if cfg.Cell == nil || cfg.Keys == nil || cfg.Profiles == nil || cfg.Access == nil || cfg.Recorder == nil || cfg.Origin == "" {
		return nil, ErrConfig
	}
	return &Service{cell: cfg.Cell, keys: cfg.Keys, profiles: cfg.Profiles, access: cfg.Access, rec: cfg.Recorder, origin: cfg.Origin}, nil
}

// Created is an Organization that was created, and the invitation of its first Owner: its link is shown once and never kept.
// Invitation is the zero value on a retry of a create whose Organization has a member already.
type Created struct {
	Organization tenancy.Organization
	Invitation   access.Invitation
}

// Create makes an Organization with the slug and the display name, for the operator by, under the idempotency key: its row
// (recorded in the trail), its keys, its name and the record of its creation in its own ledger, then the first Owner's
// invitation. A retry with the same key returns the same Organization, finishes what a failed attempt left undone, and issues
// the invitation again (the earlier link stops working), unless the Organization has a member.
func (s *Service) Create(ctx context.Context, by uuid.UUID, slug, name, key string) (Created, error) {
	if err := profile.ValidateName(name); err != nil {
		return Created{}, err
	}
	org, err := s.cell.Create(ctx, admin.CreateParams{Slug: slug, Key: key, By: by})
	if err != nil {
		return Created{}, err
	}
	scope := admin.OrgScope(org)
	if err = s.keys.Provision(ctx, scope); err != nil {
		return Created{}, err
	}
	err = admin.Operate(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if serr := s.profiles.SetName(ctx, tx, scope, name); serr != nil {
			return serr
		}
		return s.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindCreated, Target: entry.Ref{Kind: "organization", ID: org.ID()}, Facts: map[string]any{"slug": org.Slug()}})
	})
	if err != nil {
		return Created{}, err
	}
	inv, err := s.access.IssueFirstOwnerInvitation(ctx, org.ID())
	if errors.Is(err, access.ErrHasMembers) {
		return Created{Organization: org}, nil
	}
	if err != nil {
		return Created{}, err
	}
	return Created{Organization: org, Invitation: inv}, nil
}

// List returns a page of the Organizations, in the order they were made, after the id given; state, when not empty, keeps one.
func (s *Service) List(ctx context.Context, after uuid.UUID, state string, size int32) (admin.Page, error) {
	p := admin.ListParams{After: after, PageSize: size}
	if state != "" {
		st := tenancy.State(state)
		p.State = &st
	}
	return s.cell.List(ctx, p)
}

// Get returns an Organization by its id, in any state.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (tenancy.Organization, error) {
	return s.cell.GetByID(ctx, id)
}

// Suspend suspends an Organization for a reason of the list, and tells the Organization in its ledger. Suspending a suspended one
// is not an error, and tells it again.
func (s *Service) Suspend(ctx context.Context, id uuid.UUID, reason string) (tenancy.Organization, error) {
	return s.step(ctx, id, reason, KindSuspended, s.cell.Suspend)
}

// Resume resumes a suspended Organization for a reason of the list, and tells the Organization in its ledger.
func (s *Service) Resume(ctx context.Context, id uuid.UUID, reason string) (tenancy.Organization, error) {
	return s.step(ctx, id, reason, KindResumed, s.cell.Resume)
}

// step changes the state (recorded in the trail in the same transaction), then records the reason in the Organization's ledger.
// When the second fails, the state has changed and the error says so: the same call again records it, as stepping to the same
// state is not an error.
func (s *Service) step(ctx context.Context, id uuid.UUID, reason string, kind entry.Kind, change func(context.Context, uuid.UUID) (tenancy.Organization, error)) (tenancy.Organization, error) {
	if !slices.Contains(Reasons(), reason) {
		return tenancy.Organization{}, ErrReason
	}
	org, err := change(ctx, id)
	if err != nil {
		return tenancy.Organization{}, err
	}
	scope := admin.OrgScope(org)
	err = admin.Operate(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return s.rec.Record(ctx, tx, scope, entry.Entry{Kind: kind, Target: entry.Ref{Kind: "organization", ID: org.ID()}, Facts: map[string]any{"reason": reason}})
	})
	return org, err
}

// BeginDeletion begins the deletion of an Organization. When a participant refuses, nothing changed and the error wraps
// tenancy.ErrDeletionRefused with its reason.
func (s *Service) BeginDeletion(ctx context.Context, id uuid.UUID) (tenancy.Organization, error) {
	org, err := s.cell.BeginDeletion(ctx, id)
	if err != nil {
		return tenancy.Organization{}, err
	}
	// The members' sessions stop at once; the deletion's participant ends them for good.
	return org, s.access.OrganizationGone(ctx, org.ID())
}

// Deletion is the state of an Organization's deletion.
type Deletion struct {
	Organization tenancy.Organization
	// Done says the Organization is deleted: every participant erased what it kept, and its rows are gone.
	Done bool
}

// DeletionStatus says how far the deletion of an Organization is. An Organization whose deletion has not begun is
// tenancy.ErrInvalidState.
func (s *Service) DeletionStatus(ctx context.Context, id uuid.UUID) (Deletion, error) {
	org, err := s.cell.GetByID(ctx, id)
	if err != nil {
		return Deletion{}, err
	}
	switch org.State() {
	case tenancy.Deleting:
		return Deletion{Organization: org}, nil
	case tenancy.Deleted:
		return Deletion{Organization: org, Done: true}, nil
	}
	return Deletion{}, tenancy.ErrInvalidState
}

// ReissueInvitation voids the first Owner's invitation and issues a new one, while the Organization has no member
// (access.ErrHasMembers once it has one); recorded in the Organization's ledger.
func (s *Service) ReissueInvitation(ctx context.Context, id uuid.UUID) (access.Invitation, error) {
	org, err := s.cell.GetByID(ctx, id)
	if err != nil {
		return access.Invitation{}, err
	}
	return s.access.IssueFirstOwnerInvitation(ctx, org.ID())
}

// Link is the address of an invitation: the installation's page that accepts one, with the invitation after #, which a browser
// never sends to a server, so it reaches no log, no Referer and no address the server sees.
func (s *Service) Link(inv access.Invitation) string { return s.origin + "/join#" + inv.Link }

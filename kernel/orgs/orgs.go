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
	"fmt"
	"log/slog"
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

// changedAt is the fact that says when the change was made: the entries of this part are queued as notices and delivered later,
// so the time of the entry itself is the time of its delivery.
func changedAt() entry.Field { return entry.Field{Name: "changed_at", Type: entry.FieldTime} }

// LedgerKinds are the kinds this part writes in an Organization's ledger.
func LedgerKinds() []entry.Spec {
	reason := entry.Field{Name: "reason", Type: entry.FieldString, Max: 20}
	return []entry.Spec{
		{Kind: KindCreated, Explain: "An operator created the Organization.", Fields: []entry.Field{{Name: "slug", Type: entry.FieldString, Max: 40}, changedAt()}},
		{Kind: KindSuspended, Explain: "An operator suspended the Organization: it can be read and not changed until it is resumed.", Fields: []entry.Field{reason, changedAt()}},
		{Kind: KindResumed, Explain: "An operator resumed the Organization: it can be changed again.", Fields: []entry.Field{reason, changedAt()}},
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
	// Logger is told when a delivery of the notices for the ledgers fails; the identity part's loop delivers them later.
	Logger *slog.Logger
}

// People is what the identity part does for this one: issue the first Owner's invitation; queue, in the transaction of a step, the
// entry the Organization's ledger receives, and deliver it; tell every server, in the transaction of the step, that a deletion
// began; name the Owners; and hold the operator and their session in the transaction of a step, refusing one whose session has ended.
// *access.Service is it.
type People interface {
	IssueFirstOwnerInvitation(ctx context.Context, org uuid.UUID) (access.Invitation, error)
	CreateHostOwner(ctx context.Context, org uuid.UUID, reason string) (uuid.UUID, error)
	Notify(ctx context.Context, tx tenancy.Tx, n access.Notice) error
	DeliverNotices(ctx context.Context) error
	OrganizationGoneIn(ctx context.Context, tx tenancy.Tx, org uuid.UUID) error
	Owners(ctx context.Context, org uuid.UUID) ([]uuid.UUID, error)
	HoldOperator(ctx context.Context, tx tenancy.Tx) error
}

// Service is the part.
type Service struct {
	cell     *admin.Cell
	keys     *crypt.Service
	profiles *profile.Profiles
	access   People
	rec      Recorder
	origin   string
	log      *slog.Logger
}

// New makes the part.
func New(cfg Config) (*Service, error) {
	if cfg.Cell == nil || cfg.Keys == nil || cfg.Profiles == nil || cfg.Access == nil || cfg.Recorder == nil || cfg.Origin == "" || cfg.Logger == nil {
		return nil, ErrConfig
	}
	return &Service{cell: cfg.Cell, keys: cfg.Keys, profiles: cfg.Profiles, access: cfg.Access, rec: cfg.Recorder, origin: cfg.Origin, log: cfg.Logger}, nil
}

// Created is an Organization that was created, and the invitation of its first Owner: its link is shown once and never kept.
// Invitation is the zero value on a retry of a create whose Organization has a member already.
type Created struct {
	Organization tenancy.Organization
	Invitation   access.Invitation
}

// Create makes an Organization with the slug and the display name, for the operator by, under the idempotency key: its row,
// recorded in the trail, with the notice of its creation for its own ledger in the same transaction; then its keys, its name and
// the first Owner's invitation. A retry with the same key returns the same Organization, queues no second notice, finishes what a
// failed attempt left undone, and issues the invitation again (the earlier link stops working), unless the Organization has a
// member.
func (s *Service) Create(ctx context.Context, by uuid.UUID, slug, name, key string) (Created, error) {
	org, err := s.make(ctx, by, slug, name, key)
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

// hostPrincipal is who the cell's idempotency key of the host's creation belongs to: the host's own command, which is one caller whoever
// runs it.
func hostPrincipal() uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("launchway.host.create-organization"))
}

// CreateByHost makes an Organization for the host's own command, by the very steps Create takes, and its first Owner as a person
// with no sign-in method (access.CreateHostOwner), in place of an invitation that only a browser can accept. It returns the
// Organization and the Owner's member id. The reason is kept in the installation's trail. A slug that is taken or reserved is
// refused as Create refuses it. The creation is under a key of the slug, so a command that stopped between the Organization and its
// Owner is run again with the same slug and goes on from where it stopped: it finds the Organization it made and, when that has no
// member, makes the Owner (the key is remembered for CreateKeyTTL; after that the slug is taken, and the host asks an operator for
// the Owner's invitation). A second run after the Owner was made is refused (access.ErrHasMembers).
func (s *Service) CreateByHost(ctx context.Context, slug, name, reason string) (tenancy.Organization, uuid.UUID, error) {
	ctx = access.HostContext(ctx)
	org, err := s.make(ctx, hostPrincipal(), slug, name, "host-create:"+slug)
	if err != nil {
		return tenancy.Organization{}, uuid.Nil, err
	}
	member, err := s.access.CreateHostOwner(ctx, org.ID(), reason)
	if errors.Is(err, access.ErrHasMembers) {
		return tenancy.Organization{}, uuid.Nil, fmt.Errorf("the Organization %s has a member already: %w", slug, err)
	}
	if err != nil {
		return tenancy.Organization{}, uuid.Nil, fmt.Errorf("the Organization %s was made and its Owner was not (run the command again with the same slug): %w", slug, err)
	}
	return org, member, nil
}

// make is the steps both ways of creating an Organization share: its row, recorded in the trail, with the notice of its creation
// for its own ledger in the same transaction; then its keys and its name.
func (s *Service) make(ctx context.Context, by uuid.UUID, slug, name, key string) (tenancy.Organization, error) {
	if err := profile.ValidateName(name); err != nil {
		return tenancy.Organization{}, err
	}
	org, err := s.cell.Create(ctx, admin.CreateParams{Slug: slug, Key: key, By: by, Also: func(ctx context.Context, tx tenancy.Tx, org tenancy.Organization) error {
		if err := s.access.HoldOperator(ctx, tx); err != nil {
			return err
		}
		return s.access.Notify(ctx, tx, access.Notice{Org: org.ID(), Kind: KindCreated, Target: orgRef(org), Facts: map[string]any{"slug": org.Slug()}})
	}})
	if err != nil {
		return tenancy.Organization{}, err
	}
	scope := admin.OrgScope(org)
	if err = s.keys.Provision(ctx, scope); err != nil {
		return tenancy.Organization{}, err
	}
	if err = admin.Operate(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		// Asked here too: a create that is tried again finds the row it made and comes to this step first.
		if herr := s.access.HoldOperator(ctx, tx); herr != nil {
			return herr
		}
		return s.profiles.SetName(ctx, tx, scope, name)
	}); err != nil {
		return tenancy.Organization{}, err
	}
	s.deliver(ctx)
	return org, nil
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

// Suspend suspends an Organization for a reason of the list; the notice for its ledger is queued in the transaction of the step.
// Suspending a suspended one is not an error, and queues nothing.
func (s *Service) Suspend(ctx context.Context, id uuid.UUID, reason string) (tenancy.Organization, error) {
	return s.step(ctx, id, reason, KindSuspended, s.cell.SuspendAlso)
}

// Resume resumes a suspended Organization for a reason of the list, with the notice for its ledger in the same transaction.
func (s *Service) Resume(ctx context.Context, id uuid.UUID, reason string) (tenancy.Organization, error) {
	return s.step(ctx, id, reason, KindResumed, s.cell.ResumeAlso)
}

// step changes the state, recorded in the trail, and queues the notice for the Organization's ledger, in one transaction; then it
// delivers the notices. A delivery that fails is done by the next one: the identity part delivers every second.
func (s *Service) step(ctx context.Context, id uuid.UUID, reason string, kind entry.Kind, change func(context.Context, uuid.UUID, admin.Also) (tenancy.Organization, error)) (tenancy.Organization, error) {
	if !slices.Contains(Reasons(), reason) {
		return tenancy.Organization{}, ErrReason
	}
	org, err := change(ctx, id, func(ctx context.Context, tx tenancy.Tx, org tenancy.Organization) error {
		if err := s.access.HoldOperator(ctx, tx); err != nil {
			return err
		}
		return s.access.Notify(ctx, tx, access.Notice{Org: org.ID(), Kind: kind, Target: orgRef(org), Facts: map[string]any{"reason": reason}})
	})
	if err != nil {
		return tenancy.Organization{}, err
	}
	s.deliver(ctx)
	return org, nil
}

// deliver delivers the queued notices now, so the ledger is current when the answer returns; what fails waits for the next
// delivery, which the identity part runs every second, so the answer does not.
func (s *Service) deliver(ctx context.Context) {
	if err := s.access.DeliverNotices(ctx); err != nil {
		s.log.WarnContext(ctx, "orgs: the notices for the ledgers were not delivered now; the identity part delivers them within a second", "error", err)
	}
}

// NoticeKinds are the kinds of the notices this part queues for an Organization's ledger, which the identity part delivers.
func NoticeKinds() []entry.Spec { return LedgerKinds() }

func orgRef(org tenancy.Organization) entry.Ref { return entry.Ref{Kind: "organization", ID: org.ID()} }

// BeginDeletion begins the deletion of an Organization and, in the same transaction, tells every server: within two seconds of the
// commit no server serves a session bound to it from memory. When a participant refuses, nothing changed and the error wraps
// tenancy.ErrDeletionRefused with its reason. The Organization's ledger receives no notice: it is erased with the Organization,
// and the installation's trail keeps the step.
func (s *Service) BeginDeletion(ctx context.Context, id uuid.UUID) (tenancy.Organization, error) {
	return s.cell.BeginDeletionAlso(ctx, id, func(ctx context.Context, tx tenancy.Tx, org tenancy.Organization) error {
		if err := s.access.HoldOperator(ctx, tx); err != nil {
			return err
		}
		return s.access.OrganizationGoneIn(ctx, tx, org.ID())
	})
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

// Owners returns the member ids of the Organization's Owners and nothing else about its members, for an operator who helps an
// Owner who lost every passkey; it is recorded in the installation's trail and in the Organization's ledger.
func (s *Service) Owners(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	org, err := s.cell.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.access.Owners(ctx, org.ID())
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

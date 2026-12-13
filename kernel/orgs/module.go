package orgs

import (
	"context"
	_ "embed"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/profile"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

//go:embed contract.yaml
var contractYAML []byte

// Fragment is the part's fragment of the contract.
func Fragment() contract.Fragment { return contract.Fragment{Name: "orgs", Data: contractYAML} }

// Name is the part's name.
func (*Service) Name() string { return "orgs" }

// Contract is the part's fragment of the contract.
func (*Service) Contract() contract.Fragment { return Fragment() }

// OrganizationInfo is an Organization in an answer.
type OrganizationInfo struct {
	ID        uuid.UUID `json:"id"`
	Slug      string    `json:"slug"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
}

// OrganizationPage is a page of Organizations.
type OrganizationPage struct {
	Items []OrganizationInfo `json:"items"`
	Next  *uuid.UUID         `json:"next,omitempty"`
}

// NewOrganization is the body of a create.
type NewOrganization struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	Key  string `json:"key"`
}

// InvitationLink is an invitation in an answer.
type InvitationLink struct {
	Link      string    `json:"link"`
	ExpiresAt time.Time `json:"expires_at"`
}

// CreatedOrganization is the answer of a create.
type CreatedOrganization struct {
	Organization OrganizationInfo `json:"organization"`
	Invitation   *InvitationLink  `json:"invitation,omitempty"`
}

// StepReason is the body of a suspension or a resumption.
type StepReason struct {
	Reason string `json:"reason"`
}

// DeletionRequest is the body of the start of a deletion.
type DeletionRequest struct {
	Slug string `json:"slug"`
}

// DeletionStatus is the answer about a deletion.
type DeletionStatus struct {
	Organization OrganizationInfo `json:"organization"`
	Done         bool             `json:"done"`
}

// OwnerList is the member ids of an Organization's Owners.
type OwnerList struct {
	Owners []uuid.UUID `json:"owners"`
}

// OrgEmpty is a body with no fields.
type OrgEmpty struct{}

// Register binds the part's handlers.
func (s *Service) Register(r *api.Registry) error {
	return errors.Join(
		api.Handle(r, "listOrganizations", s.list),
		api.Handle(r, "createOrganization", s.create),
		api.Handle(r, "getOrganization", s.get),
		api.Handle(r, "suspendOrganization", s.suspend),
		api.Handle(r, "resumeOrganization", s.resume),
		api.Handle(r, "beginOrganizationDeletion", s.beginDeletion),
		api.Handle(r, "getOrganizationDeletion", s.deletion),
		api.Handle(r, "reissueOwnerInvitation", s.reissue),
		api.Handle(r, "listOrganizationOwners", s.owners),
	)
}

func info(o tenancy.Organization) OrganizationInfo {
	return OrganizationInfo{ID: o.ID(), Slug: o.Slug(), State: string(o.State()), CreatedAt: o.CreatedAt().UTC()}
}

// answer turns an error of the part into the API's; nothing of the cause is told.
func answer(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, tenancy.ErrNotFound):
		return api.NewError("not_found", "There is no such object.")
	case errors.Is(err, tenancy.ErrDeletionRefused):
		return api.NewError("deletion_refused", "A part that keeps something of the Organization refused its deletion now. Nothing changed.").WithCause(err)
	case errors.Is(err, access.ErrHasMembers):
		return api.NewError("has_members", "The Organization has a member: its Owners invite the others.")
	case errors.Is(err, admin.ErrInvalidSlug), errors.Is(err, admin.ErrReservedSlug), errors.Is(err, admin.ErrInvalidKey),
		errors.Is(err, profile.ErrInvalidName), errors.Is(err, ErrReason):
		return api.NewError("invalid_request", "The slug, the name, the key or the reason is not one that can be used.")
	case errors.Is(err, tenancy.ErrConflict):
		return api.NewError("already_exists", "The slug is taken, or the key was used for another Organization.")
	case errors.Is(err, tenancy.ErrInvalidState), errors.Is(err, tenancy.ErrGone):
		return api.NewError("conflict", "The Organization is in a state that does not allow this.")
	}
	return err
}

func (s *Service) list(ctx context.Context, call *api.Call, _ api.None) (OrganizationPage, error) {
	after := uuid.Nil
	if v, ok := call.Query("after"); ok {
		id, err := uuid.Parse(v)
		if err != nil {
			return OrganizationPage{}, api.NewError("invalid_request", "The after is not an id.")
		}
		after = id
	}
	state, _ := call.Query("state")
	size, ok := call.QueryInt("limit")
	if !ok {
		size = int(admin.DefaultPageSize)
	}
	page, err := s.List(ctx, after, state, int32(min(max(size, 1), 100)))
	if err != nil {
		return OrganizationPage{}, answer(err)
	}
	out := OrganizationPage{Items: make([]OrganizationInfo, 0, len(page.Items))}
	for _, o := range page.Items {
		out.Items = append(out.Items, info(o))
	}
	if page.Next != uuid.Nil {
		next := page.Next
		out.Next = &next
	}
	return out, nil
}

func (s *Service) create(ctx context.Context, call *api.Call, in NewOrganization) (CreatedOrganization, error) {
	c, err := s.Create(ctx, call.Principal.ID, in.Slug, in.Name, in.Key)
	if err != nil {
		return CreatedOrganization{}, answer(err)
	}
	out := CreatedOrganization{Organization: info(c.Organization)}
	if c.Invitation.Link != "" {
		out.Invitation = &InvitationLink{Link: s.Link(c.Invitation), ExpiresAt: c.Invitation.ExpiresAt.UTC()}
	}
	call.SetStatus(201)
	return out, nil
}

// idOf is the Organization the path names.
func idOf(call *api.Call) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("id"))
	if err != nil {
		return uuid.Nil, answer(tenancy.ErrNotFound)
	}
	return id, nil
}

func (s *Service) get(ctx context.Context, call *api.Call, _ api.None) (OrganizationInfo, error) {
	id, err := idOf(call)
	if err != nil {
		return OrganizationInfo{}, err
	}
	o, err := s.Get(ctx, id)
	return info(o), answer(err)
}

func (s *Service) suspend(ctx context.Context, call *api.Call, in StepReason) (OrganizationInfo, error) {
	id, err := idOf(call)
	if err != nil {
		return OrganizationInfo{}, err
	}
	o, err := s.Suspend(ctx, id, in.Reason)
	if err != nil {
		return OrganizationInfo{}, answer(err)
	}
	return info(o), nil
}

func (s *Service) resume(ctx context.Context, call *api.Call, in StepReason) (OrganizationInfo, error) {
	id, err := idOf(call)
	if err != nil {
		return OrganizationInfo{}, err
	}
	o, err := s.Resume(ctx, id, in.Reason)
	if err != nil {
		return OrganizationInfo{}, answer(err)
	}
	return info(o), nil
}

func (s *Service) beginDeletion(ctx context.Context, call *api.Call, in DeletionRequest) (DeletionStatus, error) {
	id, err := idOf(call)
	if err != nil {
		return DeletionStatus{}, err
	}
	o, err := s.Get(ctx, id)
	if err != nil {
		return DeletionStatus{}, answer(err)
	}
	if o.Slug() != in.Slug {
		return DeletionStatus{}, api.NewError("invalid_request", "The slug is not the one of the Organization the path names.")
	}
	if o, err = s.BeginDeletion(ctx, id); err != nil {
		return DeletionStatus{}, answer(err)
	}
	call.SetStatus(202)
	return DeletionStatus{Organization: info(o)}, nil
}

func (s *Service) deletion(ctx context.Context, call *api.Call, _ api.None) (DeletionStatus, error) {
	id, err := idOf(call)
	if err != nil {
		return DeletionStatus{}, err
	}
	d, err := s.DeletionStatus(ctx, id)
	if err != nil {
		return DeletionStatus{}, answer(err)
	}
	return DeletionStatus{Organization: info(d.Organization), Done: d.Done}, nil
}

func (s *Service) reissue(ctx context.Context, call *api.Call, _ OrgEmpty) (InvitationLink, error) {
	id, err := idOf(call)
	if err != nil {
		return InvitationLink{}, err
	}
	inv, err := s.ReissueInvitation(ctx, id)
	if err != nil {
		return InvitationLink{}, answer(err)
	}
	call.SetStatus(201)
	return InvitationLink{Link: s.Link(inv), ExpiresAt: inv.ExpiresAt.UTC()}, nil
}

func (s *Service) owners(ctx context.Context, call *api.Call, _ OrgEmpty) (OwnerList, error) {
	id, err := idOf(call)
	if err != nil {
		return OwnerList{}, err
	}
	owners, err := s.Owners(ctx, id)
	if err != nil {
		return OwnerList{}, answer(err)
	}
	if owners == nil {
		owners = []uuid.UUID{}
	}
	return OwnerList{Owners: owners}, nil
}

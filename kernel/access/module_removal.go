package access

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// MadeJSON is a thing a member made that stays when they leave.
type MadeJSON struct {
	ID        uuid.UUID `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// MadePage is a page of what a member made.
type MadePage struct {
	Items      []MadeJSON `json:"items"`
	Unrecorded bool       `json:"unrecorded"`
	OpenCodes  bool       `json:"unrecorded_join_codes"`
	NextCursor *string    `json:"next_cursor,omitempty"`
}

// FormerMemberJSON is a member who left.
type FormerMemberJSON struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	LeftAt time.Time `json:"left_at"`
}

// FormerMemberPage is a page of the members who left.
type FormerMemberPage struct {
	Items      []FormerMemberJSON `json:"items"`
	NextCursor *string            `json:"next_cursor,omitempty"`
}

// removalAnswer turns an error of removing a member, or of giving one another role, into the API's.
func removalAnswer(err error) error {
	switch {
	case errors.Is(err, ErrHostMade):
		return api.NewError("unprocessable", "This member was made by the host's command, so they cannot be removed or given another role here.")
	case errors.Is(err, ErrBeyondOwnRole):
		return api.NewError("unprocessable", "This member's role, or the new one, holds a right your own role does not: ask an Owner.")
	case errors.Is(err, ErrLastOwner):
		return api.NewError("conflict", "The last Owner keeps the role and stays: make another member an Owner first.")
	}
	return answer(err)
}

// memberChange is a change of the member the path names, by the caller, who has just used a passkey.
func memberChange(call *api.PartCall, change func(by, member uuid.UUID) error) (api.None, error) {
	if err := managesMembers(call); err != nil {
		return api.None{}, err
	}
	member, err := uuid.Parse(call.Path("member"))
	if err != nil {
		return api.None{}, answer(ErrNotFound)
	}
	if err = change(call.Principal.ID, member); err != nil {
		return api.None{}, removalAnswer(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (s *Service) changeMemberRole(ctx context.Context, call *api.PartCall, in RoleChange) (api.None, error) {
	return memberChange(call, func(by, member uuid.UUID) error {
		if _, _, err := s.mayChange(ctx, call.Tx, call.Scope.Organization().ID(), by, member, in.Role); err != nil {
			return err
		}
		_, err := s.ChangeRole(ctx, call.Tx, call.Scope, member, in.Role)
		return err
	})
}

func (s *Service) removeMember(ctx context.Context, call *api.PartCall, _ api.None) (api.None, error) {
	return memberChange(call, func(by, member uuid.UUID) error {
		return s.RemoveMember(ctx, call.Tx, call.Scope, by, member)
	})
}

func (s *Service) forgetFormerMember(ctx context.Context, call *api.PartCall, _ api.None) (api.None, error) {
	return memberChange(call, func(by, member uuid.UUID) error {
		return s.ForgetFormerMember(ctx, call.Tx, call.Scope, by, member)
	})
}

func (s *Service) listMadeByMember(ctx context.Context, call *api.PartCall, _ api.None) (MadePage, error) {
	member, err := uuid.Parse(call.Path("member"))
	if err != nil {
		return MadePage{}, answer(ErrNotFound)
	}
	page, err := call.Page()
	if err != nil {
		return MadePage{}, err
	}
	after, err := afterOf(page)
	if err != nil {
		return MadePage{}, err
	}
	rows, unrecorded, err := s.MadeBy(ctx, call.Tx, call.Scope, member, after, page.Fetch())
	if err != nil {
		return MadePage{}, err
	}
	items, next, err := api.Paginate(page, rows, func(m Made) []string { return []string{m.ID.String()} })
	if err != nil {
		return MadePage{}, err
	}
	out := MadePage{Items: make([]MadeJSON, 0, len(items)), Unrecorded: unrecorded.Things, OpenCodes: unrecorded.OpenCodes, NextCursor: next}
	for _, m := range items {
		out.Items = append(out.Items, MadeJSON{ID: m.ID, Kind: m.Kind, Name: m.Name, CreatedAt: m.CreatedAt.UTC()})
	}
	return out, nil
}

func (s *Service) listFormerMembers(ctx context.Context, call *api.PartCall, _ api.None) (FormerMemberPage, error) {
	page, err := call.Page()
	if err != nil {
		return FormerMemberPage{}, err
	}
	after, err := afterOf(page)
	if err != nil {
		return FormerMemberPage{}, err
	}
	rows, err := s.FormerMembers(ctx, call.Tx, call.Scope, after, page.Fetch())
	if err != nil {
		return FormerMemberPage{}, answer(err)
	}
	items, next, err := api.Paginate(page, rows, func(m FormerMember) []string { return []string{m.ID.String()} })
	if err != nil {
		return FormerMemberPage{}, err
	}
	out := FormerMemberPage{Items: make([]FormerMemberJSON, 0, len(items)), NextCursor: next}
	for _, m := range items {
		out.Items = append(out.Items, FormerMemberJSON{ID: m.ID, Name: m.Name, LeftAt: m.LeftAt.UTC()})
	}
	return out, nil
}

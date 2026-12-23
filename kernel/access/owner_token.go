package access

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/actor"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
)

// The bounds of the token the host's command makes for an Organization's Owner. It is the way in for automation on an installation
// whose Owner has no browser yet: it holds the Owner's own role, so it lives only a short while.
const (
	// OwnerTokenName is the name the token carries in the Owner's list of tokens: the mark of a token the host made.
	OwnerTokenName = "bootstrap"
	// OwnerTokenLife is the life of the token unless the host's command chooses another; OwnerTokenMaxLife is the longest it may be.
	// The shortest is MinTokenLife, the shortest of any token.
	OwnerTokenLife    = MinTokenLife
	OwnerTokenMaxLife = 7 * 24 * time.Hour
)

// ErrOwnerTokenExists says the Owner of the Organization has a token of the Owner's grant that has neither ended nor expired. A
// second one is never made while the first lives, unless the host asks for a break-glass token.
var ErrOwnerTokenExists = errors.New("access: the Owner of the Organization has a live token of the Owner's role already")

// ErrOwnerCanSignIn says the Owner of the Organization has a passkey, so a person can sign in without the host's help: the host's
// token is for an Organization whose Owner cannot, unless the host asks for a break-glass token.
var ErrOwnerCanSignIn = errors.New("access: the Owner of the Organization can sign in with a passkey")

// The purposes the trail names for the host's token: the way in of an Organization whose Owner has neither a token nor a passkey,
// and the break-glass token of one whose Owner has either.
const (
	PurposeOwnerBootstrap  = "owner_bootstrap"
	PurposeOwnerBreakGlass = "owner_break_glass"
)

// IssueOwnerToken makes a token of the Owner's grant for the Organization's one Owner, and returns its text, which the host's
// command prints and nothing else keeps: the row holds only its verifier. It lives life (OwnerTokenLife when zero, at most
// OwnerTokenMaxLife; a break-glass token at most OwnerTokenLife), is named OwnerTokenName and is made by the host. The database
// takes a token made by the host only from the owner login, so a service on the application's login fails here with a refusal of
// the database, whatever this code asks.
//
// It is the Organization's way in while its Owner has neither a live token nor a passkey. It is refused while the Owner has a live
// token of the Owner's grant (ErrOwnerTokenExists) or a passkey (ErrOwnerCanSignIn), for an Organization with no Owner or more
// than one (ErrNotSoleOwner), and for a suspended or deleting Organization. breakGlass is the host's word that it needs the token
// anyway (an Owner who lost every passkey and every token): the two refusals do not apply, and the trail's entry says so
// (PurposeOwnerBreakGlass). The token is recorded in the Organization's ledger as any token is, and the issue, with the reason, in
// the installation's trail; when the trail cannot be written the token is revoked and nothing is returned.
func (s *Service) IssueOwnerToken(ctx context.Context, org uuid.UUID, reason string, life time.Duration, breakGlass bool) (string, error) {
	life, err := ownerTokenLife(reason, life, breakGlass)
	if err != nil {
		return "", err
	}
	hostCtx := actor.Host(ctx)
	var minted Minted
	var member uuid.UUID
	purpose := PurposeOwnerBootstrap
	err = s.door.Org(hostCtx, org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		// The Owners are locked before they are counted and before the tokens are, as a change of roles locks them (ChangeRole): two
		// commands at once, and a command and a change of roles, are made one after the other, and the member that gets the token is
		// the one Owner the Organization has when it is made, not when the command began.
		owners, lerr := lockOwners(ctx, memberdb.New(tx), org)
		if lerr != nil {
			return lerr
		}
		if len(owners) != 1 {
			return ErrNotSoleOwner
		}
		member = owners[0]
		refusal, cerr := s.ownerWayInRefusal(ctx, tx, org, member)
		if cerr != nil {
			return cerr
		}
		if refusal != nil {
			if !breakGlass {
				return refusal
			}
			purpose = PurposeOwnerBreakGlass
		}
		minted, cerr = s.MintToken(ctx, tx, scope, NewToken{
			Holder: TokenHolder{Kind: HolderMember, ID: member}, Name: OwnerTokenName, Role: RoleOwner, Life: life, CreatedByKind: MadeByHost,
		})
		return cerr
	})
	if err != nil {
		return "", err
	}
	if err = s.recordOwnerToken(hostCtx, org, member, minted, purpose, reason); err != nil {
		return "", errors.Join(err, s.revokeOwnerToken(hostCtx, org, minted.ID))
	}
	return minted.Text, nil
}

// ownerTokenLife holds the host's request to its bounds before anything is made: a reason of 1 to 200 characters, and a life (the
// default when zero) from a day to a week, at most a day for a break-glass token. It returns the life.
func ownerTokenLife(reason string, life time.Duration, breakGlass bool) (time.Duration, error) {
	if err := validReason(reason); err != nil {
		return 0, err
	}
	if life == 0 {
		life = OwnerTokenLife
	}
	if life < MinTokenLife || life > OwnerTokenMaxLife || breakGlass && life > OwnerTokenLife {
		return 0, ErrLife
	}
	return life, nil
}

// validReason says a host's reason is 1 to 200 characters.
func validReason(reason string) error {
	if n := utf8.RuneCountInString(reason); n < 1 || n > 200 || !utf8.ValidString(reason) {
		return ErrReason
	}
	return nil
}

// ownerWayInRefusal is why the Organization's Owner already has a way in: a live token of the Owner's grant, or a passkey. Nil
// says the host's token is the only way.
func (s *Service) ownerWayInRefusal(ctx context.Context, tx tenancy.Tx, org, member uuid.UUID) (refusal, err error) {
	live, err := tokendb.New(tx).CountLiveHolderAuthsOfRole(ctx, tokendb.CountLiveHolderAuthsOfRoleParams{
		OrgID: org, HolderKind: HolderMember, HolderID: member, Role: RoleOwner, Now: s.clock.Now(), RowLimit: 1,
	})
	if err != nil {
		return nil, err
	}
	if live > 0 {
		return ErrOwnerTokenExists, nil
	}
	keys, err := accessdb.New(tx).CountMemberKeys(ctx, accessdb.CountMemberKeysParams{OrganizationID: org, MemberID: member, RowLimit: 1})
	if err != nil {
		return nil, err
	}
	if keys > 0 {
		return ErrOwnerCanSignIn, nil
	}
	return nil, nil
}

// recordOwnerToken writes the issue in the installation's trail: ids, the purpose and the host's words, never the token.
func (s *Service) recordOwnerToken(ctx context.Context, org, member uuid.UUID, m Minted, purpose, reason string) error {
	return s.door.Write(ctx, func(context.Context, tenancy.Tx) ([]directory.Entry, error) {
		return []directory.Entry{{Kind: KindHostTokenIssued, Facts: map[string]any{
			"purpose": purpose, "organization": org.String(), "member": member.String(), "token": m.ID.String(),
			"expires_at": m.ExpiresAt.UTC().Format(time.RFC3339), "reason": reason,
		}}}, nil
	})
}

// revokeOwnerToken ends a token that was made when its issue could not be recorded.
func (s *Service) revokeOwnerToken(ctx context.Context, org, token uuid.UUID) error {
	return s.door.Org(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		return s.RevokeToken(ctx, tx, scope, token, RevokedByMaker)
	})
}

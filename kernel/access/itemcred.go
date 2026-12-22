package access

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The read credential of an item (stations.ReadCredential) at the Git door: it is the caller for as long as the item is leased to the
// Station it was made for, and it reads the one repository it names, over HTTPS, and nothing else. It is checked again at every request:
// nothing is kept of it, so when the item ends the next request is refused.

// itemCaller is the caller a read credential names. Every refusal is api.ErrUnauthenticated, whatever the reason, as for a token: a text
// of the wrong shape, an Organization or an item that is not there, an item that is not leased, another fence, another MAC. The text is
// neither logged nor kept.
func (s *Service) itemCaller(ctx context.Context, text string) (api.Principal, error) {
	if s.queue == nil {
		return api.Principal{}, api.ErrUnauthenticated
	}
	org, ok := stations.ReadOrganization(text)
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	// A forged text that names an Organization that is not there, or one whose key is gone, is refused as every wrong credential is: the
	// answer says nothing of whether the Organization exists. The reads it makes are held to the same cap as the reads of API tokens, so a
	// spray of well-formed texts cannot fill the database's connections.
	release, ok := s.tokenFallback.take(ctx, org)
	if !ok {
		return api.Principal{}, ErrBusy
	}
	defer release()
	var grant stations.ReadGrant
	err := s.door.Org(ctx, org, true, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		var verr error
		grant, verr = s.queue.VerifyRead(ctx, tx, scope, text)
		return verr
	})
	if err = tokenReadError(err); errors.Is(err, errTokenRefused) || errors.Is(err, stations.ErrReadRefused) || tenancy.IsNoRows(err) {
		return api.Principal{}, api.ErrUnauthenticated
	} else if err != nil {
		return api.Principal{}, err
	}
	s.tokenFallback.good(org)
	// The ledger names the item, and the Station that holds it is the one it acts for. The credential is bound to one Organization, so a
	// request for another is answered as for one that does not exist.
	return api.Principal{ID: grant.Item, Kind: entry.ActorItem, Via: entry.ViaToken, OnBehalfOf: grant.Station, TokenRef: grant.Item, Organization: org.String(),
		Repositories: &api.RepositoryScope{IDs: []uuid.UUID{grant.Repository}}}, nil
}

// authorizeItem decides for a read credential: it may fetch (git.read) in the Git transport of its own Organization and do nothing else. It
// never pushes and never calls an operation of the API. Which repository it may reach is the transport door's, from the principal's set.
func authorizeItem(p api.Principal, req api.AuthzRequest) error {
	if req.OperationID != "gitTransport" || req.Organization.IsZero() || p.Organization != req.Organization.ID().String() || req.Permission != permissionGitRead {
		return api.ErrDenied
	}
	return nil
}

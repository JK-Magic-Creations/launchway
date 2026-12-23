package access

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The kinds of the entries about delegations, in an Organization's ledger.
const (
	KindDelegationMade  entry.Kind = "access.delegation.made"
	KindDelegationEnded entry.Kind = "access.delegation.ended"
)

const (
	permissionServiceAccounts = "service_accounts.manage"
	delegationProof           = 5 * time.Minute
	delegationDays            = 30
	delegationMostAge         = 90
)

func delegationSpecs() []entry.Spec {
	id := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldUUID} }
	return []entry.Spec{
		{Kind: KindDelegationMade, Explain: "A member let one API token make decisions in their name, until a time.", Fields: []entry.Field{
			id("token"), {Name: "areas", Type: entry.FieldString, Max: 200}, {Name: "expires_at", Type: entry.FieldTime},
		}},
		{Kind: KindDelegationEnded, Explain: "A member ended delegations they had made.", Fields: []entry.Field{{Name: "ended", Type: entry.FieldInt}}},
	}
}

// NewDelegation is the body of createDelegation.
type NewDelegation struct {
	TokenID       string           `json:"token_id"`
	Everything    bool             `json:"everything,omitempty"`
	Areas         []string         `json:"areas,omitempty"`
	Secrets       []api.SecretName `json:"secrets,omitempty"`
	Networks      []string         `json:"networks,omitempty"`
	Anywhere      bool             `json:"anywhere,omitempty"`
	Irreversible  bool             `json:"irreversible,omitempty"`
	ExpiresInDays int              `json:"expires_in_days,omitempty"`
}

// DelegationJSON is a delegation as the API shows it.
type DelegationJSON struct {
	ID           uuid.UUID        `json:"id"`
	TokenID      uuid.UUID        `json:"token_id"`
	Everything   bool             `json:"everything"`
	Irreversible bool             `json:"irreversible"`
	Areas        []string         `json:"areas"`
	Secrets      []api.SecretName `json:"secrets"`
	Networks     []string         `json:"networks"`
	CreatedAt    time.Time        `json:"created_at"`
	ExpiresAt    time.Time        `json:"expires_at"`
	EndedAt      *time.Time       `json:"ended_at,omitempty"`
	Uses         int64            `json:"uses"`
}

// DelegationPage is a page of the caller's delegations.
type DelegationPage struct {
	Items      []DelegationJSON `json:"items"`
	NextCursor *string          `json:"next_cursor,omitempty"`
}

// EndedDelegations says how many delegations an end ended.
type EndedDelegations struct {
	Ended int64 `json:"ended"`
}

func badDelegation(why string) error { return api.NewError("unprocessable", why) }

// networksOf reads the networks a delegation is held to: some, or the word that it is held to none.
func networksOf(in NewDelegation) ([]netip.Prefix, error) {
	if in.Anywhere == (len(in.Networks) > 0) {
		return nil, badDelegation("Say the networks the token is used from, or anywhere: one of the two.")
	}
	out := make([]netip.Prefix, 0, len(in.Networks))
	for _, n := range in.Networks {
		p, err := netip.ParsePrefix(n)
		if err != nil {
			return nil, badDelegation("A network is written as an address and a length, such as 203.0.113.0/24.")
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// registerDelegations binds the handlers of delegations.
func (s *Service) registerDelegations(r *api.Registry) error {
	return errors.Join(
		api.HandlePart(r, "createDelegation", s.createDelegation),
		api.HandlePart(r, "listDelegations", s.listDelegations),
		api.HandlePart(r, "endDelegation", s.endDelegation),
		api.HandlePart(r, "endAllDelegations", s.endAllDelegations),
	)
}

// askedOf checks what was asked and reads the token, the networks and the days out of it.
func askedOf(in NewDelegation) (token uuid.UUID, networks []netip.Prefix, days int, err error) {
	if token, err = uuid.Parse(in.TokenID); err != nil {
		return token, nil, 0, badDelegation("The token is named by its id.")
	}
	if in.Everything == (len(in.Areas) > 0) {
		return token, nil, 0, badDelegation("Say everything, or the areas: one of the two.")
	}
	if networks, err = networksOf(in); err != nil {
		return token, nil, 0, err
	}
	if days = in.ExpiresInDays; days == 0 {
		days = delegationDays
	}
	if days < 1 || days > delegationMostAge {
		return token, nil, 0, badDelegation("A delegation lasts from 1 to 90 days.")
	}
	return token, networks, days, nil
}

// delegatedToken checks that the token is one the caller may delegate to: a live token of their own, or of a service account when they
// manage service accounts.
func (s *Service) delegatedToken(ctx context.Context, call *api.PartCall, id uuid.UUID) error {
	org := call.Scope.Organization().ID()
	row, err := tokendb.New(call.Tx).GetAuth(ctx, tokendb.GetAuthParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return api.NewError("not_found", "There is no such object.")
	}
	if err != nil {
		return err
	}
	role, err := s.callerRole(ctx, call)
	if err != nil {
		return err
	}
	own := row.HolderKind == HolderMember && row.HolderID == call.Principal.ID
	if !own && (row.HolderKind != HolderService || !s.holds[role][permissionServiceAccounts]) {
		return api.NewError("not_found", "There is no such object.")
	}
	if row.RevokedAt != nil || !s.clock.Now().Before(row.ExpiresAt) {
		return badDelegation("The token has ended.")
	}
	return nil
}

func (s *Service) createDelegation(ctx context.Context, call *api.PartCall, in NewDelegation) (DelegationJSON, error) {
	var none DelegationJSON
	if err := onlyBySession(call.Principal); err != nil {
		return none, err
	}
	if err := api.FreshPasskey(call.Call, delegationProof); err != nil {
		return none, err
	}
	token, networks, days, err := askedOf(in)
	if err != nil {
		return none, err
	}
	if err = s.delegatedToken(ctx, call, token); err != nil {
		return none, err
	}
	now := s.clock.Now().UTC()
	out := DelegationJSON{TokenID: token, Everything: in.Everything, Irreversible: in.Irreversible, Areas: append([]string{}, in.Areas...), Secrets: append([]api.SecretName{}, in.Secrets...),
		Networks: []string{}, CreatedAt: now, ExpiresAt: now.AddDate(0, 0, days)}
	for _, n := range networks {
		out.Networks = append(out.Networks, n.String())
	}
	if out.ID, err = uuid.NewV7(); err != nil {
		return none, err
	}
	names, err := json.Marshal(out.Secrets)
	if err != nil {
		return none, err
	}
	reach, err := json.Marshal(networks)
	if err != nil {
		return none, err
	}
	org, q := call.Scope.Organization().ID(), tokendb.New(call.Tx)
	if err = q.EndLiveDelegation(ctx, tokendb.EndLiveDelegationParams{OrgID: org, TokenID: token, Now: now, EndedBy: call.Principal.ID}); err != nil {
		return none, err
	}
	err = q.InsertDelegation(ctx, tokendb.InsertDelegationParams{OrgID: org, ID: out.ID, TokenID: token, MakerID: call.Principal.ID,
		IsEverything: in.Everything, Areas: out.Areas, Secrets: names, AllowIrreversible: in.Irreversible, Networks: reach, Now: now, ExpiresAt: out.ExpiresAt})
	if err != nil {
		return none, err
	}
	areas := "everything"
	if !in.Everything {
		areas = strings.Join(out.Areas, " ")
	}
	err = s.rec.Record(ctx, call.Tx, call.Scope, entry.Entry{Kind: KindDelegationMade, Target: entry.Ref{Kind: "delegation", ID: out.ID},
		Facts: map[string]any{"token": token, "areas": areas, "expires_at": out.ExpiresAt}})
	if err != nil {
		return none, err
	}
	call.SetStatus(201)
	return out, nil
}

// endDelegations ends one live delegation of the caller, or with no id all of them. A token may do it: it only takes power away.
func (s *Service) endDelegations(ctx context.Context, call *api.PartCall, only *uuid.UUID) (EndedDelegations, error) {
	if err := onlyAPerson(call.Principal); err != nil {
		return EndedDelegations{}, err
	}
	n, err := tokendb.New(call.Tx).EndDelegations(ctx, tokendb.EndDelegationsParams{OrgID: call.Scope.Organization().ID(), MakerID: call.Principal.ID,
		Now: s.clock.Now().UTC(), EndedBy: call.Principal.ID, OnlyID: only})
	if err != nil {
		return EndedDelegations{}, err
	}
	if n == 0 && only != nil {
		return EndedDelegations{}, api.NewError("not_found", "There is no such object.")
	}
	err = s.rec.Record(ctx, call.Tx, call.Scope, entry.Entry{Kind: KindDelegationEnded, Target: entry.Ref{Kind: "member", ID: call.Principal.ID},
		Facts: map[string]any{"ended": n}})
	return EndedDelegations{Ended: n}, err
}

func (s *Service) endDelegation(ctx context.Context, call *api.PartCall, _ Empty) (EndedDelegations, error) {
	id, err := uuid.Parse(call.Path("delegation"))
	if err != nil {
		return EndedDelegations{}, api.NewError("not_found", "There is no such object.")
	}
	return s.endDelegations(ctx, call, &id)
}

func (s *Service) endAllDelegations(ctx context.Context, call *api.PartCall, _ Empty) (EndedDelegations, error) {
	return s.endDelegations(ctx, call, nil)
}

func (*Service) listDelegations(ctx context.Context, call *api.PartCall, _ api.None) (DelegationPage, error) {
	var out DelegationPage
	if err := onlyAPerson(call.Principal); err != nil {
		return out, err
	}
	page, err := call.Page()
	if err != nil {
		return out, err
	}
	after, err := afterOf(page)
	if err != nil {
		return out, err
	}
	rows, err := tokendb.New(call.Tx).ListDelegations(ctx, tokendb.ListDelegationsParams{OrgID: call.Scope.Organization().ID(),
		MakerID: call.Principal.ID, After: after, RowLimit: page.Fetch()})
	if err != nil {
		return out, err
	}
	items, next, err := api.Paginate(page, rows, func(r tokendb.ListDelegationsRow) []string { return []string{r.ID.String()} })
	if err != nil {
		return out, err
	}
	out = DelegationPage{Items: make([]DelegationJSON, 0, len(items)), NextCursor: next}
	for _, r := range items {
		j := DelegationJSON{ID: r.ID, TokenID: r.TokenID, Everything: r.IsEverything, Irreversible: r.AllowIrreversible, Areas: r.Areas, Secrets: []api.SecretName{}, Networks: []string{},
			CreatedAt: r.CreatedAt.UTC(), ExpiresAt: r.ExpiresAt.UTC(), EndedAt: utcOf(r.EndedAt), Uses: r.Uses}
		if err = errors.Join(json.Unmarshal(r.Networks, &j.Networks), json.Unmarshal(r.Secrets, &j.Secrets)); err != nil {
			return out, err
		}
		out.Items = append(out.Items, j)
	}
	return out, nil
}

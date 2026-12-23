package access

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/stationdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The kinds of the entries about delegations, in an Organization's ledger.
const (
	KindDelegationMade    entry.Kind = "access.delegation.made"
	KindDelegationEnded   entry.Kind = "access.delegation.ended"
	KindDelegationSecret  entry.Kind = "access.delegation.secret.named"
	KindDelegationNetwork entry.Kind = "access.delegation.network.named"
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
			{Name: "irreversible", Type: entry.FieldBool}, {Name: "anywhere", Type: entry.FieldBool},
			{Name: "networks", Type: entry.FieldInt}, {Name: "secrets", Type: entry.FieldInt},
		}},
		{Kind: KindDelegationSecret, Explain: "A secret a delegation may decide about, by its store and key, with the kind of the store for a vault entry; a long key goes on in key_rest.", Fields: []entry.Field{
			id("delegation"), {Name: "store_kind", Type: entry.FieldString, Max: 16}, {Name: "store", Type: entry.FieldString, Max: entry.MaxStringMax}, {Name: "key", Type: entry.FieldString, Max: entry.MaxStringMax},
			{Name: "key_rest", Type: entry.FieldString, Max: entry.MaxStringMax},
		}},
		{Kind: KindDelegationNetwork, Explain: "A network the token of a delegation may be used from.", Fields: []entry.Field{
			id("delegation"), {Name: "network", Type: entry.FieldString},
		}},
		{Kind: KindDelegationEnded, Explain: "A delegation ended: by its maker or an Owner, by another made for its token, or because the maker was removed, recovered or given a lesser role.", Fields: []entry.Field{id("delegation"), id("maker")}},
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
	MakerID      uuid.UUID        `json:"maker_id"`
	Areas        []string         `json:"areas"`
	Secrets      []api.SecretName `json:"secrets"`
	Networks     []string         `json:"networks"`
	CreatedAt    time.Time        `json:"created_at"`
	ExpiresAt    time.Time        `json:"expires_at"`
	EndedAt      *time.Time       `json:"ended_at,omitempty"`
	Uses         int64            `json:"uses"`
}

// DelegationPage is a page of delegations: the caller's own, and for an Owner every member's.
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

// namesOf checks the secrets named: a delegation that covers secrets names each.
func namesOf(in NewDelegation) error {
	if (in.Everything || slices.Contains(in.Areas, contract.AreaSecrets)) && len(in.Secrets) == 0 {
		return badDelegation("A delegation that covers secrets names each one, by its store and its key.")
	}
	for _, n := range in.Secrets {
		if n.Store == "" || n.Key == "" {
			return badDelegation("A secret is named by a store and a key.")
		}
		if strings.Contains(n.Store+n.Key, "*") {
			return badDelegation("A named secret is one secret: no star.")
		}
		if n.Kind != "" && n.Kind != "vault" && n.Kind != "kubernetes" {
			return badDelegation("The kind of a store is vault or kubernetes.")
		}
	}
	return nil
}

// namedEntries say, one each, the secrets and the networks of a delegation that was made.
func namedEntries(delegation uuid.UUID, secrets []api.SecretName, networks []netip.Prefix) []entry.Entry {
	target := entry.Ref{Kind: "delegation", ID: delegation}
	out := make([]entry.Entry, 0, len(secrets)+len(networks))
	for _, n := range secrets {
		key, rest := n.Key, ""
		if len(key) > entry.MaxStringMax {
			cut := entry.MaxStringMax
			for !utf8.RuneStart(key[cut]) {
				cut--
			}
			key, rest = key[:cut], key[cut:]
		}
		facts := map[string]any{"delegation": delegation, "store": n.Store, "key": key}
		if n.Kind != "" {
			facts["store_kind"] = n.Kind
		}
		if rest != "" {
			facts["key_rest"] = rest
		}
		out = append(out, entry.Entry{Kind: KindDelegationSecret, Target: target, Facts: facts})
	}
	for _, n := range networks {
		out = append(out, entry.Entry{Kind: KindDelegationNetwork, Target: target, Facts: map[string]any{"delegation": delegation, "network": n.String()}})
	}
	return out
}

// endDelegationsOf ends every live delegation of a member, with the join codes made by them, in the change that takes the member's
// rights away: a role given back later brings none of them back. It answers the entries for the ledger.
func (s *Service) endDelegationsOf(ctx context.Context, tx tenancy.Tx, org, member uuid.UUID) ([]entry.Entry, error) {
	by := member
	if m := makerFrom(ctx); m != nil {
		by = *m
	}
	ended, err := tokendb.New(tx).EndDelegations(ctx, tokendb.EndDelegationsParams{OrgID: org, MakerID: &member, Now: s.clock.Now().UTC(), EndedBy: by})
	if err != nil {
		return nil, err
	}
	rows := make([]endedDelegation, 0, len(ended))
	for _, r := range ended {
		rows = append(rows, endedDelegation(r))
	}
	return s.endedEntries(ctx, tx, org, rows)
}

// endedDelegation is a delegation that was just ended.
type endedDelegation struct{ ID, MakerID uuid.UUID }

// endedEntries are what the ledger keeps of delegations that ended: one entry each, with its id and its maker, and one for each join
// code of theirs that is voided.
func (s *Service) endedEntries(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ended []endedDelegation) ([]entry.Entry, error) {
	if len(ended) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, 0, len(ended))
	out := make([]entry.Entry, 0, len(ended))
	for _, d := range ended {
		ids = append(ids, d.ID)
		out = append(out, entry.Entry{Kind: KindDelegationEnded, Target: entry.Ref{Kind: "delegation", ID: d.ID}, Facts: map[string]any{"delegation": d.ID, "maker": d.MakerID}})
	}
	codes, err := s.voidCodesOfDelegations(ctx, tx, org, ids)
	return append(out, codes...), err
}

// voidCodesOfDelegations voids the join codes that were made by the delegations and could still be used.
func (s *Service) voidCodesOfDelegations(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID) ([]entry.Entry, error) {
	codes, err := stationdb.New(tx).VoidJoinCodesByDelegations(ctx, stationdb.VoidJoinCodesByDelegationsParams{OrgID: org, DelegationIds: ids, Now: s.clock.Now()})
	out := make([]entry.Entry, 0, len(codes))
	for _, id := range codes {
		out = append(out, stationCodeVoided(id))
	}
	return out, err
}

// endDelegationsAndRecord is endDelegationsOf in a change of the Organization, which records at once.
func (s *Service) endDelegationsAndRecord(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, member uuid.UUID) error {
	ended, err := s.endDelegationsOf(ctx, tx, scope.Organization().ID(), member)
	if err != nil {
		return err
	}
	return s.recordAll(ctx, tx, scope, ended)
}

// recordAll records the entries in the Organization.
func (s *Service) recordAll(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, entries []entry.Entry) error {
	for _, e := range entries {
		if err := s.rec.Record(ctx, tx, scope, e); err != nil {
			return err
		}
	}
	return nil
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
	if err = namesOf(in); err != nil {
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
	out, err := s.writeDelegation(ctx, call, in, token, networks, days)
	if err != nil {
		return none, err
	}
	call.SetStatus(201)
	return out, nil
}

// writeDelegation ends the token's delegation before, writes the new one and records it.
func (s *Service) writeDelegation(ctx context.Context, call *api.PartCall, in NewDelegation, token uuid.UUID, networks []netip.Prefix, days int) (DelegationJSON, error) {
	var none DelegationJSON
	var err error
	now := s.clock.Now().UTC()
	out := DelegationJSON{MakerID: call.Principal.ID, TokenID: token, Everything: in.Everything, Irreversible: in.Irreversible, Areas: append([]string{}, in.Areas...), Secrets: append([]api.SecretName{}, in.Secrets...),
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
	replaced, err := q.EndLiveDelegation(ctx, tokendb.EndLiveDelegationParams{OrgID: org, TokenID: token, Now: now, EndedBy: call.Principal.ID})
	if err != nil {
		return none, err
	}
	rows := make([]endedDelegation, 0, len(replaced))
	for _, r := range replaced {
		rows = append(rows, endedDelegation(r))
	}
	ended, err := s.endedEntries(ctx, call.Tx, org, rows)
	if err != nil {
		return none, err
	}
	if err = s.recordAll(ctx, call.Tx, call.Scope, ended); err != nil {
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
	facts := map[string]any{"token": token, "areas": areas, "expires_at": out.ExpiresAt, "irreversible": in.Irreversible, "anywhere": in.Anywhere,
		"networks": int64(len(networks)), "secrets": int64(len(in.Secrets))}
	err = s.rec.Record(ctx, call.Tx, call.Scope, entry.Entry{Kind: KindDelegationMade, Target: entry.Ref{Kind: "delegation", ID: out.ID}, Facts: facts})
	if err != nil {
		return none, err
	}
	if err = s.recordAll(ctx, call.Tx, call.Scope, namedEntries(out.ID, in.Secrets, networks)); err != nil {
		return none, err
	}
	return out, nil
}

// othersToo says whether the caller sees and ends every member's delegations and not only their own: an Owner does.
func (s *Service) othersToo(ctx context.Context, call *api.PartCall) (bool, error) {
	role, err := s.callerRole(ctx, call)
	return role == RoleOwner, err
}

// endDelegations ends one live delegation, the caller's own or for an Owner anyone's, or with no id all of the caller's. A token may
// do it: it only takes power away.
func (s *Service) endDelegations(ctx context.Context, call *api.PartCall, only *uuid.UUID) (EndedDelegations, error) {
	var none EndedDelegations
	if err := onlyAPerson(call.Principal); err != nil {
		return none, err
	}
	maker := &call.Principal.ID
	if only != nil {
		all, err := s.othersToo(ctx, call)
		if err != nil {
			return none, err
		}
		if all {
			maker = nil
		}
	}
	org := call.Scope.Organization().ID()
	ended, err := tokendb.New(call.Tx).EndDelegations(ctx, tokendb.EndDelegationsParams{OrgID: org, MakerID: maker, Now: s.clock.Now().UTC(), EndedBy: call.Principal.ID, OnlyID: only})
	if err != nil {
		return none, err
	}
	if len(ended) == 0 && only != nil {
		return none, api.NewError("not_found", "There is no such object.")
	}
	rows := make([]endedDelegation, 0, len(ended))
	for _, r := range ended {
		rows = append(rows, endedDelegation(r))
	}
	entries, err := s.endedEntries(ctx, call.Tx, org, rows)
	if err != nil {
		return none, err
	}
	return EndedDelegations{Ended: int64(len(ended))}, s.recordAll(ctx, call.Tx, call.Scope, entries)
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

func (s *Service) listDelegations(ctx context.Context, call *api.PartCall, _ api.None) (DelegationPage, error) {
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
	all, err := s.othersToo(ctx, call)
	if err != nil {
		return out, err
	}
	maker := &call.Principal.ID
	if all {
		maker = nil
	}
	rows, err := tokendb.New(call.Tx).ListDelegations(ctx, tokendb.ListDelegationsParams{OrgID: call.Scope.Organization().ID(),
		MakerID: maker, After: after, RowLimit: page.Fetch()})
	if err != nil {
		return out, err
	}
	items, next, err := api.Paginate(page, rows, func(r tokendb.ListDelegationsRow) []string { return []string{r.ID.String()} })
	if err != nil {
		return out, err
	}
	out = DelegationPage{Items: make([]DelegationJSON, 0, len(items)), NextCursor: next}
	for _, r := range items {
		ended := r.EndedAt
		if ended == nil {
			if ended, err = recoveredSince(ctx, call.Tx, call.Scope.Organization().ID(), r.MakerID, r.CreatedAt); err != nil {
				return out, err
			}
		}
		j := DelegationJSON{ID: r.ID, MakerID: r.MakerID, TokenID: r.TokenID, Everything: r.IsEverything, Irreversible: r.AllowIrreversible, Areas: r.Areas, Secrets: []api.SecretName{}, Networks: []string{},
			CreatedAt: r.CreatedAt.UTC(), ExpiresAt: r.ExpiresAt.UTC(), EndedAt: utcOf(ended), Uses: r.Uses}
		if err = errors.Join(json.Unmarshal(r.Networks, &j.Networks), json.Unmarshal(r.Secrets, &j.Secrets)); err != nil {
			return out, err
		}
		out.Items = append(out.Items, j)
	}
	return out, nil
}

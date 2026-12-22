package access

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// DeployKeyJSON is a deploy key in an answer: its fingerprint, never the key.
type DeployKeyJSON struct {
	ID           uuid.UUID   `json:"id"`
	Name         string      `json:"name"`
	Type         string      `json:"type"`
	Fingerprint  string      `json:"fingerprint"`
	Access       string      `json:"access"`
	Repositories []uuid.UUID `json:"repositories"`
	Trashed      []uuid.UUID `json:"trashed_repositories"`
	CreatedAt    time.Time   `json:"created_at"`
	ExpiresAt    *time.Time  `json:"expires_at,omitempty"`
	LastUsedAt   *time.Time  `json:"last_used_at,omitempty"`
}

// DeployKeyList is the answer of the list of deploy keys.
type DeployKeyList struct {
	Keys []DeployKeyJSON `json:"keys"`
}

// DeployKeyAdd is the body of the addition of a deploy key. Access is "read" or "write", and read when it is left out.
type DeployKeyAdd struct {
	Name         string      `json:"name,omitempty"`
	PublicKey    string      `json:"public_key"`
	Access       string      `json:"access,omitempty"`
	Repositories []uuid.UUID `json:"repositories"`
	ExpiresAt    *time.Time  `json:"expires_at,omitempty"`
}

func deployKeyJSON(k DeployKeyInfo) DeployKeyJSON {
	return DeployKeyJSON{ID: k.ID, Name: k.Name, Type: k.Type, Fingerprint: k.Fingerprint, Access: accessLevel(k.Write), Repositories: k.Repositories, Trashed: nonNil(k.Trashed),
		CreatedAt: k.CreatedAt.UTC(), ExpiresAt: utcOf(k.ExpiresAt), LastUsedAt: utcOf(k.LastUsedAt)}
}

// registerDeployKeys binds the handlers of the deploy keys of an Organization.
func (s *Service) registerDeployKeys(r *api.Registry) error {
	return errors.Join(
		api.HandlePart(r, "listDeployKeys", s.listDeployKeysHandler),
		api.HandlePart(r, "addDeployKey", s.addDeployKeyHandler),
		api.HandlePart(r, "removeDeployKey", s.removeDeployKeyHandler),
	)
}

// deployKeyAnswer turns an error of the deploy keys into the API's.
func deployKeyAnswer(err error) error {
	if errors.Is(err, ErrDeployKeyLimit) {
		return api.NewError("unprocessable", fmt.Sprintf("An Organization may hold at most %d deploy keys: remove one first.", MaxDeployKeys))
	}
	return answer(err)
}

func (s *Service) listDeployKeysHandler(ctx context.Context, call *api.PartCall, _ api.None) (DeployKeyList, error) {
	keys, err := s.ListDeployKeys(ctx, call.Tx, call.Scope.Organization().ID())
	if err != nil {
		return DeployKeyList{}, answer(err)
	}
	out := DeployKeyList{Keys: make([]DeployKeyJSON, 0, len(keys))}
	for _, k := range keys {
		out.Keys = append(out.Keys, deployKeyJSON(k))
	}
	return out, nil
}

func (s *Service) addDeployKeyHandler(ctx context.Context, call *api.PartCall, in DeployKeyAdd) (DeployKeyJSON, error) {
	// A key is a credential that does not end: a person adds it, with a session that has just proved who they are, never a token.
	if err := onlyBySession(call.Principal); err != nil {
		return DeployKeyJSON{}, err
	}
	// It outlives every session, so a provider's word is not enough (IAM-68).
	if err := (Member{Provider: call.Principal.Provider}).provedByPasskey(); err != nil {
		return DeployKeyJSON{}, deployKeyAnswer(err)
	}
	if in.Access != "" && in.Access != "read" && in.Access != "write" {
		return DeployKeyJSON{}, deployKeyAnswer(invalidKey("access is read or write"))
	}
	k, err := s.AddDeployKey(ctx, call.Tx, call.Scope, call.Principal.ID, NewDeployKey{Name: in.Name, PublicKey: in.PublicKey, Write: in.Access == "write",
		Repositories: in.Repositories, ExpiresAt: in.ExpiresAt})
	if err != nil {
		return DeployKeyJSON{}, deployKeyAnswer(err)
	}
	call.SetStatus(201)
	return deployKeyJSON(k), nil
}

func (s *Service) removeDeployKeyHandler(ctx context.Context, call *api.PartCall, _ api.None) (api.None, error) {
	id, err := uuid.Parse(call.Path("key"))
	if err != nil {
		return api.None{}, answer(ErrNotFound)
	}
	if err = s.RemoveDeployKey(ctx, call.Tx, call.Scope, id); err != nil {
		return api.None{}, deployKeyAnswer(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

// deployKeySpecs are the kinds of the deploy keys in an Organization's ledger.
func deployKeySpecs() []entry.Spec {
	id := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldUUID} }
	fingerprint := entry.Field{Name: "fingerprint", Type: entry.FieldString, Max: 64}
	return []entry.Spec{
		{Kind: KindDeployKeyAdded, Explain: "A deploy key was added to the Organization, for the repositories it names, to read them or to read and push; never the key.", Fields: []entry.Field{id("key"), {Name: "key_type", Type: entry.FieldString, Max: 40}, fingerprint, {Name: "access", Type: entry.FieldString, Max: 8}, {Name: "repositories", Type: entry.FieldInt}, {Name: "expires_at", Type: entry.FieldTime}}},
		{Kind: KindDeployKeyGone, Explain: "A deploy key was removed from the Organization.", Fields: []entry.Field{id("key"), fingerprint}},
	}
}

func nonNil(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

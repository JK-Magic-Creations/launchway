package vault

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/modules/vault/rules"
)

// NewEntryBody is the body of vaultCreateEntry.
type NewEntryBody struct {
	Name        string `json:"name"`
	Use         string `json:"use"`
	StoreKind   string `json:"store_kind"`
	StoreName   string `json:"store_name"`
	Key         string `json:"key"`
	Field       string `json:"field,omitempty"`
	Description string `json:"description,omitempty"`
}

// ChangeBody is the body of vaultChangeEntry: the fields that are present change.
type ChangeBody struct {
	Use         *string `json:"use,omitempty"`
	StoreKind   *string `json:"store_kind,omitempty"`
	StoreName   *string `json:"store_name,omitempty"`
	Key         *string `json:"key,omitempty"`
	Field       *string `json:"field,omitempty"`
	Description *string `json:"description,omitempty"`
}

// PrincipalBody names who made an entry.
type PrincipalBody struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// EntryBody is an entry as the API shows it: where its value is kept and what it is for, never a value.
type EntryBody struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Use         string        `json:"use"`
	StoreKind   string        `json:"store_kind"`
	StoreName   string        `json:"store_name"`
	Key         string        `json:"key"`
	Field       string        `json:"field,omitempty"`
	Description string        `json:"description,omitempty"`
	CreatedBy   PrincipalBody `json:"created_by"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

// EntryPage is a page of entries.
type EntryPage struct {
	Items      []EntryBody `json:"items"`
	NextCursor *string     `json:"next_cursor,omitempty"`
}

func bodyOf(e Entry) EntryBody {
	return EntryBody{ID: e.ID.String(), Name: e.Name, Use: string(e.Use), StoreKind: e.StoreKind, StoreName: e.StoreName, Key: e.Key, Field: e.Field,
		Description: e.Description, CreatedBy: PrincipalBody{Kind: string(e.CreatedByKind), ID: e.CreatedBy.String()},
		CreatedAt: e.CreatedAt.UTC(), UpdatedAt: e.UpdatedAt.UTC()}
}

func problem(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return api.NewError("not_found", "There is no such entry.")
	case errors.Is(err, ErrTaken):
		return api.NewError("already_exists", "An entry has that name already.")
	case errors.Is(err, ErrLimit):
		return api.NewError("unprocessable", "The Organization holds its limit of entries.")
	case errors.Is(err, ErrOwnStore):
		return api.NewError("unprocessable", "The platform's own store is not available yet; name a store of kind vault or kubernetes.")
	case errors.Is(err, rules.ErrInvalidName):
		return api.NewError("unprocessable", "A name is lower-case letters, digits, dots, hyphens and underscores, from 1 to 63 characters, and starts with a letter or digit.")
	case errors.Is(err, rules.ErrInvalidUse):
		return api.NewError("unprocessable", "The use is env, git or registry.")
	case errors.Is(err, rules.ErrInvalidStore):
		return api.NewError("unprocessable", "The store kind is vault or kubernetes, and a store name is lower-case letters, digits, hyphens and underscores.")
	case errors.Is(err, rules.ErrInvalidKey):
		return api.NewError("unprocessable", "A key has plain segments (none empty, . or ..) and no more than 200 characters.")
	case errors.Is(err, rules.ErrInvalidField):
		return api.NewError("unprocessable", "A field is at most 100 characters of letters, digits, dots, hyphens and underscores.")
	case errors.Is(err, rules.ErrInvalidAbout), errors.Is(err, ErrInvalid):
		return api.NewError("unprocessable", "A description is at most 500 characters and has no control character.")
	}
	return err
}

type handlers struct{ *Records }

// stepUpWithin is how old the passkey of a decision about the vault may be, as the contract says of these operations.
const stepUpWithin = 5 * time.Minute

func (h *handlers) createEntry(ctx context.Context, call *api.OrgCall, in NewEntryBody) (EntryBody, error) {
	if err := call.FreshPasskeyFor(stepUpWithin, in.StoreKind, in.StoreName, in.Key); err != nil {
		return EntryBody{}, err
	}
	e, err := h.Create(ctx, call.Unit, NewEntry{Name: in.Name, Use: rules.Use(in.Use), StoreKind: in.StoreKind, StoreName: in.StoreName, Key: in.Key,
		Field: in.Field, Description: in.Description})
	if err != nil {
		return EntryBody{}, problem(err)
	}
	call.SetStatus(201)
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/vault/entries/" + e.Name)
	return bodyOf(e), nil
}

func (h *handlers) getEntry(ctx context.Context, call *api.OrgCall, _ api.None) (EntryBody, error) {
	e, err := h.Get(ctx, call.Unit, call.Path("entry"))
	if err != nil {
		return EntryBody{}, problem(err)
	}
	return bodyOf(e), nil
}

func (h *handlers) listEntries(ctx context.Context, call *api.OrgCall, _ api.None) (EntryPage, error) {
	page, err := call.Page()
	if err != nil {
		return EntryPage{}, err
	}
	after := uuid.Nil
	if len(page.After) > 0 {
		if after, err = uuid.Parse(page.After[0]); err != nil {
			return EntryPage{}, api.ErrCursor
		}
	}
	rows, err := h.List(ctx, call.Unit, after, page.Fetch())
	if err != nil {
		return EntryPage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(e Entry) []string { return []string{e.ID.String()} })
	out := make([]EntryBody, 0, len(rows))
	for _, e := range rows {
		out = append(out, bodyOf(e))
	}
	return EntryPage{Items: out, NextCursor: next}, err
}

func (h *handlers) changeEntry(ctx context.Context, call *api.OrgCall, in ChangeBody) (EntryBody, error) {
	if err := api.FreshPasskey(call.Call, stepUpWithin); err != nil {
		return EntryBody{}, err
	}
	c := Change{StoreKind: in.StoreKind, StoreName: in.StoreName, Key: in.Key, Field: in.Field, Description: in.Description}
	if in.Use != nil {
		use := rules.Use(*in.Use)
		c.Use = &use
	}
	e, err := h.Change(ctx, call.Unit, call.Path("entry"), c)
	if err != nil {
		return EntryBody{}, problem(err)
	}
	return bodyOf(e), nil
}

func (h *handlers) removeEntry(ctx context.Context, call *api.OrgCall, _ api.None) (api.None, error) {
	if err := api.FreshPasskey(call.Call, stepUpWithin); err != nil {
		return api.None{}, err
	}
	if err := h.Remove(ctx, call.Unit, call.Path("entry")); err != nil {
		return api.None{}, problem(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

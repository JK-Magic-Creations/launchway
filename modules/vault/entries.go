package vault

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/vault/rules"
	"github.com/jk-magic-creations/launchway-kernel/modules/vault/vaultdb"
)

// Bounds of the fields of an entry, as the ledger declares them.
const (
	keyBound   = rules.KeyBytes
	fieldBound = rules.FieldBytes
)

var (
	// ErrNotFound means there is no such entry in the Organization.
	ErrNotFound = errors.New("vault: no such entry")
	// ErrTaken means an entry has the name already.
	ErrTaken = errors.New("vault: an entry has that name already")
	// ErrLimit means the Organization holds its limit of entries.
	ErrLimit = errors.New("vault: the Organization holds its limit of entries")
	// ErrInvalid is the class of a refusal of what was asked: the text names the rule and never repeats what was written.
	ErrInvalid = errors.New("vault: the request is not valid")
	// ErrOwnStore means the platform's own store is asked for before it exists.
	ErrOwnStore = errors.New("vault: the platform's own store is not available yet; name a store of kind vault or kubernetes")
)

// Entry is an entry of the vault as the module shows it: where a value is kept and what it is for, never a value.
type Entry struct {
	ID            uuid.UUID
	Name          string
	Use           rules.Use
	StoreKind     string
	StoreName     string
	Key           string
	Field         string
	Description   string
	CreatedByKind entry.ActorKind
	CreatedBy     uuid.UUID
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// NewEntry is what an entry is made with.
type NewEntry struct {
	Name        string
	Use         rules.Use
	StoreKind   string
	StoreName   string
	Key         string
	Field       string
	Description string
	Project     uuid.UUID
}

// Change is what an entry is changed to: the fields that are not nil. The name never changes: a pipeline names it.
type Change struct {
	Use         *rules.Use
	StoreKind   *string
	StoreName   *string
	Key         *string
	Field       *string
	Description *string
}

// Records are the module's reads and writes of entries.
type Records struct {
	settings *module.Settings
}

// NewRecords makes the records over the module's settings.
func NewRecords(settings *module.Settings) *Records { return &Records{settings: settings} }

func ruleOf(e vaultdb.VaultEntry) rules.Entry {
	return rules.Entry{Name: e.Name, StoreKind: e.StoreKind, StoreName: e.StoreName, Key: e.Key, Field: e.Field, Use: rules.Use(e.Use), Description: e.Description}
}

func entryOf(row vaultdb.VaultEntry) Entry {
	return Entry{ID: row.ID, Name: row.Name, Use: rules.Use(row.Use), StoreKind: row.StoreKind, StoreName: row.StoreName, Key: row.Key,
		Field: row.Field, Description: row.Description, CreatedByKind: entry.ActorKind(row.CreatedByKind), CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

// invalid joins the class of a refusal to the rule that was broken, so a caller can ask for either.
func invalid(err error) error { return fmt.Errorf("%w: %w", ErrInvalid, err) }

// checked holds an entry to the rules, and refuses the platform's own store, which does not exist yet.
func checked(e rules.Entry) error {
	if e.StoreKind == rules.StoreOwn {
		return fmt.Errorf("%w: %w", ErrInvalid, ErrOwnStore)
	}
	if err := e.Validate(); err != nil {
		return invalid(err)
	}
	return nil
}

// Create makes an entry in the unit's Organization and records it. It is not yet placed in a Project: the register of Projects has no part
// in the deletion of an Organization, so a placed resource would stop it. The Organization holds a limited number
// of entries.
func (r *Records) Create(ctx context.Context, u *work.Unit, in NewEntry) (Entry, error) {
	if err := checked(rules.Entry{Name: in.Name, StoreKind: in.StoreKind, StoreName: in.StoreName, Key: in.Key, Field: in.Field, Use: in.Use, Description: in.Description}); err != nil {
		return Entry{}, err
	}
	q := vaultdb.New(u.Tx())
	most, err := r.settings.Int(ctx, u, SettingMaxEntries)
	if err != nil {
		return Entry{}, err
	}
	n, err := q.CountEntries(ctx, u.Organization())
	if err != nil {
		return Entry{}, err
	}
	if n >= most {
		return Entry{}, fmt.Errorf("%w: this Organization holds its limit of %d entries", ErrLimit, most)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Entry{}, err
	}
	by := u.Actor()
	row, err := q.InsertEntry(ctx, vaultdb.InsertEntryParams{OrgID: u.Organization(), ID: id, Name: in.Name, Use: string(in.Use), StoreKind: in.StoreKind,
		StoreName: in.StoreName, Key: in.Key, Field: in.Field, Description: in.Description, CreatedByKind: string(by.Kind), CreatedBy: by.Ref, Now: u.Now()})
	if tenancy.IsDuplicate(err) {
		return Entry{}, ErrTaken
	}
	if err != nil {
		return Entry{}, err
	}
	return entryOf(row), u.Record(ctx, entry.Entry{Kind: KindEntryCreated, Target: target(id), Facts: facts(row, "")})
}

func target(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetEntry, ID: id} }

// facts are the facts of an entry of the ledger about an entry: where the value is kept, never the value.
func facts(row vaultdb.VaultEntry, changed string) map[string]any {
	f := map[string]any{"name": row.Name, "use": row.Use, "store_kind": row.StoreKind, "store_name": row.StoreName, "key": row.Key, "field": row.Field}
	if changed != "" {
		f["changed"] = changed
	}
	return f
}

// Get reads the entry with the name.
func (r *Records) Get(ctx context.Context, u *work.Unit, name string) (Entry, error) {
	row, err := vaultdb.New(u.Tx()).GetEntryByName(ctx, vaultdb.GetEntryByNameParams{OrgID: u.Organization(), Name: name})
	if tenancy.IsNoRows(err) {
		return Entry{}, ErrNotFound
	}
	if err != nil {
		return Entry{}, err
	}
	return entryOf(row), nil
}

// List reads a page of the entries in the order of their ids, after the id after.
func (r *Records) List(ctx context.Context, u *work.Unit, after uuid.UUID, size int32) ([]Entry, error) {
	rows, err := vaultdb.New(u.Tx()).ListEntries(ctx, vaultdb.ListEntriesParams{OrgID: u.Organization(), After: after, PageSize: size})
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(rows))
	for _, row := range rows {
		out = append(out, entryOf(row))
	}
	return out, nil
}

// Change changes the entry with the name and records which fields changed. A change that changes nothing writes nothing.
func (r *Records) Change(ctx context.Context, u *work.Unit, name string, c Change) (Entry, error) {
	q := vaultdb.New(u.Tx())
	cur, err := q.GetEntryByName(ctx, vaultdb.GetEntryByNameParams{OrgID: u.Organization(), Name: name})
	if tenancy.IsNoRows(err) {
		return Entry{}, ErrNotFound
	}
	if err != nil {
		return Entry{}, err
	}
	next, changed := ruleOf(cur), []string(nil)
	set := func(field string, differs bool, apply func()) {
		if differs {
			apply()
			changed = append(changed, field)
		}
	}
	if c.Use != nil {
		set("use", *c.Use != next.Use, func() { next.Use = *c.Use })
	}
	if c.StoreKind != nil {
		set("store_kind", *c.StoreKind != next.StoreKind, func() { next.StoreKind = *c.StoreKind })
	}
	if c.StoreName != nil {
		set("store_name", *c.StoreName != next.StoreName, func() { next.StoreName = *c.StoreName })
	}
	if c.Key != nil {
		set("key", *c.Key != next.Key, func() { next.Key = *c.Key })
	}
	if c.Field != nil {
		set("field", *c.Field != next.Field, func() { next.Field = *c.Field })
	}
	if c.Description != nil {
		set("description", *c.Description != next.Description, func() { next.Description = *c.Description })
	}
	if err = checked(next); err != nil {
		return Entry{}, err
	}
	if len(changed) == 0 {
		return entryOf(cur), nil
	}
	row, err := q.UpdateEntry(ctx, vaultdb.UpdateEntryParams{OrgID: u.Organization(), ID: cur.ID, Use: string(next.Use), StoreKind: next.StoreKind, StoreName: next.StoreName,
		Key: next.Key, Field: next.Field, Description: next.Description, Now: u.Now()})
	if err != nil {
		return Entry{}, err
	}
	return entryOf(row), u.Record(ctx, entry.Entry{Kind: KindEntryChanged, Target: target(row.ID), Facts: facts(row, strings.Join(changed, ","))})
}

// Remove takes the entry with the name away and records it.
func (r *Records) Remove(ctx context.Context, u *work.Unit, name string) error {
	q := vaultdb.New(u.Tx())
	cur, err := q.GetEntryByName(ctx, vaultdb.GetEntryByNameParams{OrgID: u.Organization(), Name: name})
	if tenancy.IsNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	row, err := q.DeleteEntry(ctx, vaultdb.DeleteEntryParams{OrgID: u.Organization(), ID: cur.ID})
	if err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindEntryRemoved, Target: target(row.ID), Facts: facts(row, "")})
}

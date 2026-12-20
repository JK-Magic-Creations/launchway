package inventory

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory/inventorydb"
)

// Product is a Product as the module shows it: the upper record Projects are grouped under.
type Product struct {
	ID          uuid.UUID
	Name        string
	Slug        string
	Description string
	// Owner is the member accountable for the Product for the business; the nil id when none is named.
	Owner      uuid.UUID
	Importance string
	Source     string
	Archived   bool
	Version    int64
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// NewProduct is what a Product is made with. An empty Slug is made from the name; an empty Owner is the person who makes it.
type NewProduct struct {
	Name        string
	Slug        string
	Description string
	Owner       uuid.UUID
	Importance  string
}

// ProductChange is a change of a Product: each field that is not nil is the new value; an empty owner or importance clears it.
type ProductChange struct {
	Name        *string
	Description *string
	Owner       *uuid.UUID
	Importance  *string
	Archived    *bool
}

func productOf(r inventorydb.InventoryProduct) Product {
	return Product{ID: r.ID, Name: r.Name, Slug: r.Slug, Description: r.Description, Owner: idOf(r.OwnerID), Importance: text(r.Importance), Source: r.Source,
		Archived: r.IsArchived, Version: r.Version, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}
}

// CreateProduct makes a Product of the unit's Organization and records it.
func (r *Records) CreateProduct(ctx context.Context, u *work.Unit, in NewProduct) (Product, error) {
	if in.Slug == "" {
		in.Slug = Slug(in.Name)
	}
	if err := checkProduct(in.Name, in.Description, in.Importance); err != nil {
		return Product{}, err
	}
	if err := checkSlug(in.Slug); err != nil {
		return Product{}, err
	}
	if in.Owner == uuid.Nil {
		if who, err := person(u); err == nil {
			in.Owner = who
		}
	}
	most, err := r.settings.Int(ctx, u, SettingMaxProducts)
	if err != nil {
		return Product{}, err
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	if _, err = q.GetProductBySlug(ctx, inventorydb.GetProductBySlugParams{OrgID: org, Slug: in.Slug}); err == nil {
		return Product{}, refuse(ErrTaken, "another Product has the short name %q", in.Slug)
	} else if !tenancy.IsNoRows(err) {
		return Product{}, err
	}
	held, err := q.CountProducts(ctx, inventorydb.CountProductsParams{OrgID: org, Bound: bound32(most)})
	if err != nil {
		return Product{}, err
	}
	if held >= most {
		return Product{}, refuse(ErrLimit, "this Organization holds its limit of %d Products", most)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Product{}, err
	}
	row, err := q.CreateProduct(ctx, inventorydb.CreateProductParams{OrgID: org, ID: id, Name: in.Name, Slug: in.Slug, Description: in.Description,
		OwnerID: ref(in.Owner), Importance: nullable(in.Importance), Source: SourceManual})
	if err != nil {
		if tenancy.IsDuplicate(err) {
			return Product{}, refuse(ErrTaken, "another Product has the short name %q", in.Slug)
		}
		return Product{}, err
	}
	err = u.Record(ctx, entry.Entry{Kind: KindProductCreated, Target: productTarget(id), Facts: map[string]any{"name": in.Name, "slug": in.Slug}})
	return productOf(row), err
}

func checkProduct(name, description, importance string) error {
	if err := checkName("name", name); err != nil {
		return err
	}
	if err := checkLength("description", description, descriptionBound); err != nil {
		return err
	}
	if importance != "" {
		return checkImportance(importance)
	}
	return nil
}

// Product finds a Product of the unit's Organization by its short name.
func (*Records) Product(ctx context.Context, u *work.Unit, slug string) (Product, error) {
	if checkSlug(slug) != nil {
		return Product{}, ErrNotFound
	}
	row, err := inventorydb.New(u.Tx()).GetProductBySlug(ctx, inventorydb.GetProductBySlugParams{OrgID: u.Organization(), Slug: slug})
	if err != nil {
		return Product{}, notFound(err)
	}
	return productOf(row), nil
}

// ListProducts reads a page of the Products of the unit's Organization in the order of their short names, after the short name
// given (empty for the first page), at most size of them. State is empty for every Product, "active" or "archived" for those.
func (*Records) ListProducts(ctx context.Context, u *work.Unit, state, after string, size int32) ([]Product, error) {
	if state != "" && state != "active" && state != "archived" {
		return nil, refuse(ErrInvalid, "the state is active or archived")
	}
	rows, err := inventorydb.New(u.Tx()).ListProducts(ctx, inventorydb.ListProductsParams{OrgID: u.Organization(), After: after, State: state, PageSize: size})
	out := make([]Product, 0, len(rows))
	for _, row := range rows {
		out = append(out, productOf(row))
	}
	return out, err
}

// UpdateProduct changes a Product at the version that was read and records the fields it changed. A change that changes nothing
// writes nothing.
func (*Records) UpdateProduct(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, c ProductChange) (Product, error) {
	q, org := inventorydb.New(u.Tx()), u.Organization()
	cur, err := q.LockProduct(ctx, inventorydb.LockProductParams{OrgID: org, ID: id})
	if err != nil {
		return Product{}, notFound(err)
	}
	if cur.Version != version {
		return Product{}, ErrVersion
	}
	next := productOf(cur)
	changed := c.applyTo(&next)
	if err = checkProduct(next.Name, next.Description, next.Importance); err != nil {
		return Product{}, err
	}
	archive := c.Archived != nil && *c.Archived != next.Archived
	if archive {
		next.Archived = *c.Archived
	}
	if len(changed) == 0 && !archive {
		return productOf(cur), nil
	}
	if len(changed) > 0 {
		next.Source = SourceManual
	}
	row, err := q.UpdateProduct(ctx, inventorydb.UpdateProductParams{OrgID: org, ID: id, Version: version, Name: next.Name, Description: next.Description,
		OwnerID: ref(next.Owner), Importance: nullable(next.Importance), Source: next.Source, IsArchived: next.Archived})
	if err != nil {
		return Product{}, notFoundAsVersion(err)
	}
	if err = recordProductChange(ctx, u, id, changed, archive, next.Archived); err != nil {
		return Product{}, err
	}
	return productOf(row), nil
}

// applyTo makes the change to the Product and returns the names of the fields that changed. The archive mark is not among them.
func (c ProductChange) applyTo(p *Product) (changed []string) {
	changed = []string{}
	if c.Name != nil && *c.Name != p.Name {
		p.Name, changed = *c.Name, append(changed, "name")
	}
	if c.Description != nil && *c.Description != p.Description {
		p.Description, changed = *c.Description, append(changed, "description")
	}
	if c.Owner != nil && *c.Owner != p.Owner {
		p.Owner, changed = *c.Owner, append(changed, "owner")
	}
	if c.Importance != nil && *c.Importance != p.Importance {
		p.Importance, changed = *c.Importance, append(changed, "importance")
	}
	return changed
}

// recordProductChange writes the entries of a change: the fields changed, and the archive or the return from it.
func recordProductChange(ctx context.Context, u *work.Unit, id uuid.UUID, changed []string, archive, archived bool) error {
	if len(changed) > 0 {
		if err := u.Record(ctx, entry.Entry{Kind: KindProductChanged, Target: productTarget(id), Facts: map[string]any{"fields": strings.Join(changed, ",")}}); err != nil {
			return err
		}
	}
	if !archive {
		return nil
	}
	kind := KindProductUnarchived
	if archived {
		kind = KindProductArchived
	}
	return u.Record(ctx, entry.Entry{Kind: kind, Target: productTarget(id)})
}

// notFoundAsVersion turns "no row" of a versioned update, after the row was locked, into ErrVersion.
func notFoundAsVersion(err error) error {
	if tenancy.IsNoRows(err) {
		return ErrVersion
	}
	return err
}

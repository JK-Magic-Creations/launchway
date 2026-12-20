package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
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
	// WordsPending says a background job still rewrites the words of the Product's name in its Projects, after a rename: a search by the
	// new name may miss some of them until it is done.
	WordsPending bool
	Version      int64
	CreatedAt    time.Time
	UpdatedAt    time.Time
	// Identifiers are the external identifiers the Product carries, and Fields the values of its custom fields.
	Identifiers []Identifier
	Fields      []FieldValue
}

// NewProduct is what a Product is made with. An empty Slug is made from the name; an empty Owner is the person who makes it.
type NewProduct struct {
	Name        string
	Slug        string
	Description string
	Owner       uuid.UUID
	Importance  string
	// Identifiers are the external identifiers the Product carries from the start, and Fields the values of its custom fields.
	Identifiers []Identifier
	Fields      []FieldValue
}

// ProductChange is a change of a Product: each field that is not nil is the new value; an empty owner or importance clears it.
type ProductChange struct {
	Name        *string
	Description *string
	Owner       *uuid.UUID
	Importance  *string
	Archived    *bool
	// Identifiers replaces the whole list of identifiers; Fields sets the custom fields it names and clears those given an empty value.
	Identifiers *[]Identifier
	Fields      []FieldValue
}

func productOf(r inventorydb.InventoryProduct) Product {
	return Product{Identifiers: []Identifier{}, Fields: []FieldValue{}, ID: r.ID, Name: r.Name, Slug: r.Slug, Description: r.Description, Owner: idOf(r.OwnerID), Importance: text(r.Importance), Source: r.Source,
		Archived: r.IsArchived, WordsPending: r.HasWordsPending, Version: r.Version, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}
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
	if in.Owner != uuid.Nil {
		if err := checkOwnerChange(u, uuid.Nil, in.Owner); err != nil {
			return Product{}, err
		}
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	if err := r.roomForProduct(ctx, u, q, in.Slug); err != nil {
		return Product{}, err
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
	if _, _, err = r.setExtras(ctx, u, LevelProduct, id, "", in.Owner, &in.Identifiers, in.Fields, true); err != nil {
		return Product{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindProductCreated, Target: productTarget(id), Facts: map[string]any{"name": in.Name, "slug": in.Slug}}); err != nil {
		return Product{}, err
	}
	return r.one(ctx, u, productOf(row))
}

// roomForProduct refuses a new Product whose short name is taken, or past the Organization's limit of Products.
func (r *Records) roomForProduct(ctx context.Context, u *work.Unit, q *inventorydb.Queries, slug string) error {
	most, err := r.settings.Int(ctx, u, SettingMaxProducts)
	if err != nil {
		return err
	}
	org := u.Organization()
	if _, err = q.GetProductBySlug(ctx, inventorydb.GetProductBySlugParams{OrgID: org, Slug: slug}); err == nil {
		return refuse(ErrTaken, "another Product has the short name %q", slug)
	} else if !tenancy.IsNoRows(err) {
		return err
	}
	held, err := q.CountProducts(ctx, inventorydb.CountProductsParams{OrgID: org, Bound: bound32(most)})
	if err != nil {
		return err
	}
	if held >= most {
		return refuse(ErrLimit, "this Organization holds its limit of %d Products", most)
	}
	return nil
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
func (r *Records) Product(ctx context.Context, u *work.Unit, slug string) (Product, error) {
	if checkSlug(slug) != nil {
		return Product{}, ErrNotFound
	}
	row, err := inventorydb.New(u.Tx()).GetProductBySlug(ctx, inventorydb.GetProductBySlugParams{OrgID: u.Organization(), Slug: slug})
	if err != nil {
		return Product{}, notFound(err)
	}
	return r.one(ctx, u, productOf(row))
}

// ListProducts reads a page of the Products of the unit's Organization in the order of their short names, after the short name
// given (empty for the first page), at most size of them. State is empty for every Product, "active" or "archived" for those.
func (r *Records) ListProducts(ctx context.Context, u *work.Unit, state, after string, size int32) ([]Product, error) {
	if state != "" && state != "active" && state != "archived" {
		return nil, refuse(ErrInvalid, "the state is active or archived")
	}
	rows, err := inventorydb.New(u.Tx()).ListProducts(ctx, inventorydb.ListProductsParams{OrgID: u.Organization(), After: after, State: state, PageSize: size})
	out := mapRows(rows, productOf)
	if err != nil {
		return out, err
	}
	return out, r.decorate(ctx, u, out)
}

// UpdateProduct changes a Product at the version that was read and records the fields it changed. A change that changes nothing
// writes nothing.
func (r *Records) UpdateProduct(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, c ProductChange) (Product, error) {
	q, org := inventorydb.New(u.Tx()), u.Organization()
	cur, err := q.LockProduct(ctx, inventorydb.LockProductParams{OrgID: org, ID: id})
	if err != nil {
		return Product{}, notFound(err)
	}
	if cur.Version != version {
		return Product{}, ErrVersion
	}
	next, changed, renamed, err := c.settle(u, cur)
	if err != nil {
		return Product{}, err
	}
	archive := c.Archived != nil && *c.Archived != next.Archived
	if archive {
		next.Archived = *c.Archived
	}
	extra, keys, err := r.setExtras(ctx, u, LevelProduct, id, "", idOf(cur.OwnerID), c.Identifiers, c.Fields, false)
	if err != nil {
		return Product{}, err
	}
	changed = append(changed, extra...)
	if len(changed) == 0 && !archive {
		return r.one(ctx, u, productOf(cur))
	}
	if len(changed) > 0 {
		next.Source = SourceManual
	}
	row, err := q.UpdateProduct(ctx, inventorydb.UpdateProductParams{OrgID: org, ID: id, Version: version, Name: next.Name, Description: next.Description,
		OwnerID: ref(next.Owner), Importance: nullable(next.Importance), Source: next.Source, IsArchived: next.Archived})
	if err != nil {
		return Product{}, notFoundAsVersion(err)
	}
	if renamed {
		if row, err = r.renamed(ctx, u, id, next.Name); err != nil {
			return Product{}, err
		}
	}
	if err = recordProductChange(ctx, u, id, changed, keys, archive, next.Archived); err != nil {
		return Product{}, err
	}
	return r.one(ctx, u, productOf(row))
}

// settle makes the change to a copy of the Product, held to the rules: the owner of a record changes only as checkOwnerChange says, the
// fields to their bounds. It returns the copy, the names of the fields
// that changed and whether the name did.
func (c ProductChange) settle(u *work.Unit, cur inventorydb.InventoryProduct) (next Product, changed []string, renamed bool, err error) {
	next = productOf(cur)
	if c.Owner != nil && *c.Owner != next.Owner {
		if err = checkOwnerChange(u, next.Owner, *c.Owner); err != nil {
			return next, nil, false, err
		}
	}
	changed = c.applyTo(&next)
	if err = checkProduct(next.Name, next.Description, next.Importance); err != nil {
		return next, nil, false, err
	}
	return next, changed, next.Name != cur.Name, nil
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
func recordProductChange(ctx context.Context, u *work.Unit, id uuid.UUID, changed, keys []string, archive, archived bool) error {
	if len(changed) > 0 {
		if err := u.Record(ctx, entry.Entry{Kind: KindProductChanged, Target: productTarget(id), Facts: changeFacts(changed, keys)}); err != nil {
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

// changeFacts are the facts of an entry of a change: the fields that changed and the keys of the custom fields among them.
func changeFacts(changed, keys []string) map[string]any {
	facts := map[string]any{"fields": strings.Join(changed, ",")}
	if len(keys) > 0 {
		facts["keys"] = joinKeys(keys)
	}
	return facts
}

// setExtras sets the identifiers and the custom fields of a record, when the call names them, and returns the names of what changed
// and the keys of the custom fields that did.
func (r *Records) setExtras(ctx context.Context, u *work.Unit, level string, subject uuid.UUID, path string, owner uuid.UUID, ids *[]Identifier, fields []FieldValue, isNew bool) (changed, keys []string, err error) {
	if ids != nil {
		moved, ierr := r.setIdentifiers(ctx, u, level, subject, path, *ids, isNew)
		if ierr != nil {
			return nil, nil, ierr
		}
		if moved {
			changed = append(changed, "identifiers")
		}
	}
	if fields != nil || isNew {
		if keys, err = r.setFields(ctx, u, level, subject, path, owner, fields, isNew); err != nil {
			return nil, nil, err
		}
		if len(keys) > 0 {
			changed = append(changed, "fields")
		}
	}
	return changed, keys, nil
}

// one adds the identifiers and the custom values to a Product.
func (r *Records) one(ctx context.Context, u *work.Unit, p Product) (Product, error) {
	list := []Product{p}
	err := r.decorate(ctx, u, list)
	return list[0], err
}

// decorate adds the identifiers and the custom values to Products, with one read of each.
func (*Records) decorate(ctx context.Context, u *work.Unit, ps []Product) error {
	if len(ps) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(ps))
	for _, p := range ps {
		ids = append(ids, p.ID)
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	idents, err := identifiersOf(ctx, q, org, LevelProduct, ids)
	if err != nil {
		return err
	}
	fields, err := fieldsOf(ctx, q, org, LevelProduct, ids)
	if err != nil {
		return err
	}
	for i := range ps {
		if v := idents[ps[i].ID]; v != nil {
			ps[i].Identifiers = v
		}
		if v := fields[ps[i].ID]; v != nil {
			ps[i].Fields = v
		}
	}
	return nil
}

// productRefreshBound is the most Projects a rename of a Product rewrites the words of in the unit of the rename: the words of a
// Project hold the words of its Product's name, so a rename rewrites them. A Product with more Projects is renamed at once all the
// same, and a background job rewrites the words in batches of the same size (words_pending is true until it is done).
const productRefreshBound = 500

// renamed follows a rename of a Product: the words of its Projects are rewritten in the unit when there are few of them, and by a job
// otherwise, and the Product is returned as it reads now.
func (r *Records) renamed(ctx context.Context, u *work.Unit, id uuid.UUID, name string) (inventorydb.InventoryProduct, error) {
	q, org := inventorydb.New(u.Tx()), u.Organization()
	held, err := q.CountProjectsOfProduct(ctx, inventorydb.CountProjectsOfProductParams{OrgID: org, ProductID: &id, Bound: productRefreshBound + 1})
	if err != nil {
		return inventorydb.InventoryProduct{}, err
	}
	later := held > productRefreshBound
	if later && r.jobs == nil {
		return inventorydb.InventoryProduct{}, refuse(ErrNotAvailable, "this server runs no background jobs, so a Product with more than %d Projects cannot be renamed", productRefreshBound)
	}
	gen, err := q.BeginProductWords(ctx, inventorydb.BeginProductWordsParams{OrgID: org, ID: id, Pending: later})
	if err != nil {
		return inventorydb.InventoryProduct{}, err
	}
	if later {
		err = r.enqueueWords(ctx, u, wordsTask{Product: id, Gen: gen})
	} else {
		var rows []inventorydb.ProductProjectsAfterRow
		if rows, err = q.ProductProjectsAfter(ctx, inventorydb.ProductProjectsAfterParams{OrgID: org, ProductID: &id, AfterPath: []byte{}, RowLimit: productRefreshBound}); err == nil {
			err = r.refreshWords(ctx, u, mapRows(rows, func(r inventorydb.ProductProjectsAfterRow) uuid.UUID { return r.ID }), name)
		}
	}
	if err != nil {
		return inventorydb.InventoryProduct{}, err
	}
	return q.GetProduct(ctx, inventorydb.GetProductParams{OrgID: org, ID: id})
}

// KindProductWords is the kind of the job that rewrites, in batches, the words of a renamed Product's name in its Projects.
const KindProductWords = "inventory.product_words"

// wordsTask is the payload of the job: the Product, the count of its renames the job is for, and the position after which the next
// batch starts (the path and the id of the last Project of the batch before). It is written in the same transaction as the batch
// it follows, so a crash between batches leaves the next one queued where the last ended.
type wordsTask struct {
	Product   uuid.UUID `json:"product"`
	Gen       int64     `json:"gen"`
	AfterPath []byte    `json:"after_path,omitempty"`
	AfterID   uuid.UUID `json:"after_id,omitempty"`
}

// enqueuer is the part of the module's job queue the module uses.
type enqueuer interface {
	EnqueueFor(ctx context.Context, u *work.Unit, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error)
}

func (r *Records) enqueueWords(ctx context.Context, u *work.Unit, t wordsTask) error {
	_, err := r.jobs.EnqueueFor(ctx, u, KindProductWords, t, jobs.MaxAttempts(5))
	return err
}

// RewriteWords is the handler of the job: one batch of at most productRefreshBound Projects in the unit of the run. It rewrites the
// words and the paths kept beside the facts of each Project from the name the Product has now, then queues the next batch from where
// this one ended, or, at the end, marks the words as no longer pending. A job of a rename that a newer rename has replaced does
// nothing: the newer one has its own job. Run again with the same payload it does the same work again, so a retry is safe.
func (r *Records) RewriteWords(ctx context.Context, u *work.Unit, payload []byte) error {
	var t wordsTask
	if err := json.Unmarshal(payload, &t); err != nil {
		return fmt.Errorf("inventory: the words job's payload is not one: %w", err)
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	prod, err := q.GetProduct(ctx, inventorydb.GetProductParams{OrgID: org, ID: t.Product})
	if tenancy.IsNoRows(err) || err == nil && prod.WordsGen != t.Gen {
		return nil
	}
	if err != nil {
		return err
	}
	if t.AfterPath == nil {
		t.AfterPath = []byte{} // the first batch starts before every path, and a missing position is not a position
	}
	rows, err := q.ProductProjectsAfter(ctx, inventorydb.ProductProjectsAfterParams{OrgID: org, ProductID: &t.Product, AfterPath: t.AfterPath, AfterID: t.AfterID, RowLimit: productRefreshBound})
	if err != nil {
		return err
	}
	ids := mapRows(rows, func(r inventorydb.ProductProjectsAfterRow) uuid.UUID { return r.ID })
	if err = r.refreshWords(ctx, u, ids, prod.Name); err != nil {
		return err
	}
	done := len(rows) < productRefreshBound
	if done {
		_, err = q.FinishProductWords(ctx, inventorydb.FinishProductWordsParams{OrgID: org, ID: t.Product, Gen: t.Gen})
	} else {
		last := rows[len(rows)-1]
		err = r.enqueueWords(ctx, u, wordsTask{Product: t.Product, Gen: t.Gen, AfterPath: last.Path, AfterID: last.ID})
	}
	if err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindProductWordsRewritten, Target: productTarget(t.Product), Facts: map[string]any{"projects": int64(len(rows)), "done": done}})
}

// refreshWords makes the words, and the path kept beside each fact, of the Projects named fit the name the Product has and the path
// each Project has now, a hundred Projects at a time.
func (r *Records) refreshWords(ctx context.Context, u *work.Unit, ids []uuid.UUID, name string) error {
	q, org := inventorydb.New(u.Tx()), u.Organization()
	const chunk = 100
	for from := 0; from < len(ids); from += chunk {
		part := ids[from:min(from+chunk, len(ids))]
		now, err := r.places.ListIn(ctx, u, projects.Filter{Restrict: true, Within: part, Limit: len(part)})
		if err != nil {
			return err
		}
		facts, err := factsOfProjects(ctx, q, org, part)
		if err != nil {
			return err
		}
		for _, p := range now {
			f, ok := facts[p.ID]
			if !ok {
				continue
			}
			if _, err = q.RefreshFactsPath(ctx, inventorydb.RefreshFactsPathParams{OrgID: org, ID: p.ID, Path: []byte(p.Path)}); err != nil {
				return err
			}
			if err = reindex(ctx, q, org, p.ID, p.Path, f, name, false); err != nil {
				return err
			}
		}
	}
	return nil
}

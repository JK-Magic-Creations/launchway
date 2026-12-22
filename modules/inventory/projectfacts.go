package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory/inventorydb"
)

// Link is a link of a Project: where its dashboard, its runbook or its documents are.
type Link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// Facts are what the inventory says of a Project of the kernel. A Project nobody described has the zero facts, at version 0.
type Facts struct {
	Description  string
	Owner        uuid.UUID
	SupportGroup string
	Importance   string
	Product      uuid.UUID
	Tags         []string
	Links        []Link
	// Source is manual when a person wrote any of it, default when the platform filled it; empty before any is written.
	Source    string
	Version   int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ProjectView is a Project of the kernel with the facts the inventory keeps of it and the answer for the caller.
type ProjectView struct {
	Project projects.Project
	Facts   Facts
	Product *Product
	// Starred says whether the caller starred it.
	Starred bool
	// Identifiers are the external identifiers the Project carries, and Fields the values of its custom fields.
	Identifiers []Identifier
	Fields      []FieldValue
}

// FactsChange is a change of the facts of a Project: each field that is not nil is the new value. An empty owner, Product,
// support group or importance clears it; Tags and Links replace the whole list.
type FactsChange struct {
	Description  *string
	Owner        *uuid.UUID
	SupportGroup *string
	Importance   *string
	Product      *uuid.UUID
	Tags         *[]string
	Links        *[]Link
	// Identifiers replaces the whole list of identifiers; Fields sets the custom fields it names and clears those given an empty value.
	Identifiers *[]Identifier
	Fields      []FieldValue
}

func factsOf(row inventorydb.InventoryProjectFact, tags []string) (Facts, error) {
	f := Facts{Description: row.Description, Owner: idOf(row.OwnerID), SupportGroup: text(row.SupportGroup), Importance: text(row.Importance),
		Product: idOf(row.ProductID), Tags: tags, Source: row.Source, Version: row.Version, CreatedAt: row.CreatedAt.UTC(), UpdatedAt: row.UpdatedAt.UTC()}
	if err := json.Unmarshal(row.Links, &f.Links); err != nil {
		return Facts{}, err
	}
	if f.Tags == nil {
		f.Tags = []string{}
	}
	slices.Sort(f.Tags) // the database's collation need not order as bytes, and a change of the tags is told by comparing lists
	if f.Links == nil {
		f.Links = []Link{}
	}
	return f, nil
}

// emptyFacts are the facts of a Project nobody described.
func emptyFacts() Facts { return Facts{Tags: []string{}, Links: []Link{}} }

// ProjectOf returns a Project of the unit's Organization with its facts and the caller's star.
func (r *Records) ProjectOf(ctx context.Context, u *work.Unit, id uuid.UUID) (ProjectView, error) {
	p, err := r.places.ProjectIn(ctx, u, id)
	if err != nil {
		return ProjectView{}, projectErr(err)
	}
	views, err := view(ctx, u, []projects.Project{p})
	if err != nil {
		return ProjectView{}, err
	}
	return views[0], nil
}

// projectErr turns the kernel's refusal of an unknown Project into the module's.
func projectErr(err error) error {
	if errors.Is(err, projects.ErrNotFound) || tenancy.IsNoRows(err) {
		return ErrNotFound
	}
	return err
}

// view adds to Projects the facts, the Products and the caller's stars with one read of each, whatever the page.
func view(ctx context.Context, u *work.Unit, ps []projects.Project) ([]ProjectView, error) {
	ids := make([]uuid.UUID, 0, len(ps))
	for _, p := range ps {
		ids = append(ids, p.ID)
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	facts, err := factsOfProjects(ctx, q, org, ids)
	if err != nil {
		return nil, err
	}
	products, err := productsOfFacts(ctx, q, org, facts)
	if err != nil {
		return nil, err
	}
	starred := map[uuid.UUID]bool{}
	if who, perr := person(u); perr == nil {
		got, serr := q.StarredAmong(ctx, inventorydb.StarredAmongParams{OrgID: org, MemberID: who, Ids: ids})
		if serr != nil {
			return nil, serr
		}
		for _, id := range got {
			starred[id] = true
		}
	}
	idents, err := identifiersOf(ctx, q, org, LevelProject, ids)
	if err != nil {
		return nil, err
	}
	fields, err := fieldsOf(ctx, q, org, LevelProject, ids)
	if err != nil {
		return nil, err
	}
	out := make([]ProjectView, 0, len(ps))
	for _, p := range ps {
		v := ProjectView{Project: p, Facts: emptyFacts(), Starred: starred[p.ID], Identifiers: []Identifier{}, Fields: []FieldValue{}}
		if list := idents[p.ID]; list != nil {
			v.Identifiers = list
		}
		if m := fields[p.ID]; m != nil {
			v.Fields = m
		}
		if f, ok := facts[p.ID]; ok {
			v.Facts = f
		}
		if prod, ok := products[v.Facts.Product]; ok {
			v.Product = &prod
		}
		out = append(out, v)
	}
	return out, nil
}

// factsOfProjects reads the facts and the tags of the Projects named, with one statement each.
func factsOfProjects(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]Facts, error) {
	rows, err := q.FactsByProjects(ctx, inventorydb.FactsByProjectsParams{OrgID: org, Ids: ids})
	if err != nil {
		return nil, err
	}
	tagRows, err := q.TagsByProjects(ctx, inventorydb.TagsByProjectsParams{OrgID: org, Ids: ids})
	if err != nil {
		return nil, err
	}
	tags := map[uuid.UUID][]string{}
	for _, t := range tagRows {
		tags[t.ProjectID] = append(tags[t.ProjectID], t.Tag)
	}
	facts := map[uuid.UUID]Facts{}
	for _, row := range rows {
		f, ferr := factsOf(row, tags[row.ID])
		if ferr != nil {
			return nil, ferr
		}
		facts[row.ID] = f
	}
	return facts, nil
}

// productsOfFacts reads the Products the facts name, with one statement.
func productsOfFacts(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, facts map[uuid.UUID]Facts) (map[uuid.UUID]Product, error) {
	var ids []uuid.UUID
	for _, f := range facts {
		if f.Product != uuid.Nil && !slices.Contains(ids, f.Product) {
			ids = append(ids, f.Product)
		}
	}
	out := map[uuid.UUID]Product{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.ProductsByIDs(ctx, inventorydb.ProductsByIDsParams{OrgID: org, Ids: ids})
	for _, row := range rows {
		out[row.ID] = productOf(row)
	}
	return out, err
}

func checkTags(tags []string, most int) ([]string, error) {
	if len(tags) > most {
		return nil, refuse(ErrInvalid, "a Project has at most %d tags", most)
	}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		t = strings.ToLower(t)
		if !tagPattern.MatchString(t) {
			return nil, refuse(ErrInvalid, "a tag is lower-case letters, digits, dot, dash and underscore, at most %d", tagBound)
		}
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	slices.Sort(out)
	return out, nil
}

func checkLinks(links []Link, most int) error {
	if len(links) > most {
		return refuse(ErrInvalid, "a Project has at most %d links", most)
	}
	for _, l := range links {
		if err := checkName("link label", l.Label); err != nil {
			return err
		}
		if err := checkLength("link label", l.Label, linkLabelBound); err != nil {
			return err
		}
		if err := checkURL("link address", l.URL); err != nil {
			return err
		}
	}
	return nil
}

// UpdateProject changes the facts of a Project of the unit's Organization at the version that was read (0 for a Project nobody
// described) and records the fields it changed. Describing a Project makes nobody its owner: the owner stays empty until a person names
// themself, and only the owner changes it after that (a holder of inventory.configure clears it or takes it, ClearProjectOwner and
// TakeProjectOwnership). A change that changes nothing writes nothing. A Project that is archived, or below one that is, is frozen and
// not changed.
func (r *Records) UpdateProject(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, c FactsChange) (ProjectView, error) {
	p, err := r.places.ProjectIn(ctx, u, id)
	if err != nil {
		return ProjectView{}, projectErr(err)
	}
	if p.Frozen {
		return ProjectView{}, refuse(ErrArchived, "the Project is archived, so its facts are not changed")
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	cur, exists, err := lockFacts(ctx, q, org, id)
	if err != nil {
		return ProjectView{}, err
	}
	if cur.Version != version {
		return ProjectView{}, ErrVersion
	}
	next, changed, err := r.apply(ctx, u, q, cur, c)
	if err != nil {
		return ProjectView{}, err
	}
	owner := cur.Owner // who may set a field only the owner may set is the owner before this change, never the one it makes
	extra, keys, err := r.setExtras(ctx, u, LevelProject, id, p.Path, owner, c.Identifiers, c.Fields, false)
	if err != nil {
		return ProjectView{}, err
	}
	changed = append(changed, extra...)
	if len(changed) == 0 {
		return r.ProjectOf(ctx, u, id)
	}
	if err = saveFacts(ctx, q, org, id, version, exists, p.Path, next); err != nil {
		return ProjectView{}, err
	}
	product, err := productNameOf(ctx, q, org, next.Product)
	if err != nil {
		return ProjectView{}, err
	}
	if err = reindex(ctx, q, org, id, p.Path, next, product, slices.Contains(changed, "tags")); err != nil {
		return ProjectView{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindProjectUpdated, Target: projectTarget(id), Facts: changeFacts(changed, keys)}); err != nil {
		return ProjectView{}, err
	}
	return r.ProjectOf(ctx, u, id)
}

// apply makes the change to a copy of the facts, held to the bounds, and returns it with the names of the fields that changed.
func (r *Records) apply(ctx context.Context, u *work.Unit, q *inventorydb.Queries, cur Facts, c FactsChange) (Facts, []string, error) {
	next, changed := cur, []string{}
	note := func(name string, differs bool) bool {
		if differs {
			changed = append(changed, name)
		}
		return differs
	}
	if err := applyScalars(&next, c, note); err != nil {
		return cur, nil, err
	}
	if c.Owner != nil && *c.Owner != next.Owner {
		if err := checkOwnerChange(u, next.Owner, *c.Owner); err != nil {
			return cur, nil, err
		}
		next.Owner = *c.Owner
		note("owner", true)
	}
	if err := r.applyProduct(ctx, q, u.Organization(), &next, c.Product, note); err != nil {
		return cur, nil, err
	}
	if err := r.applyLists(ctx, u, &next, c, note); err != nil {
		return cur, nil, err
	}
	return next, changed, nil
}

// applyScalars makes the changes of the description, the support group and the importance, held to their bounds.
func applyScalars(next *Facts, c FactsChange, note func(string, bool) bool) error {
	if c.Description != nil {
		if err := checkLength("description", *c.Description, descriptionBound); err != nil {
			return err
		}
		if note("description", *c.Description != next.Description) {
			next.Description = *c.Description
		}
	}
	if c.SupportGroup != nil {
		if err := checkLength("support group", *c.SupportGroup, groupBound); err != nil {
			return err
		}
		if note("support_group", *c.SupportGroup != next.SupportGroup) {
			next.SupportGroup = *c.SupportGroup
		}
	}
	if c.Importance != nil {
		if err := checkImportanceOrNone(*c.Importance); err != nil {
			return err
		}
		if note("importance", *c.Importance != next.Importance) {
			next.Importance = *c.Importance
		}
	}
	return nil
}

// applyProduct moves the Project to another Product, or out of its Product, when the change names one that is allowed.
func (*Records) applyProduct(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, next *Facts, product *uuid.UUID, note func(string, bool) bool) error {
	if product == nil || *product == next.Product {
		return nil
	}
	if *product != uuid.Nil {
		prod, err := q.GetProduct(ctx, inventorydb.GetProductParams{OrgID: org, ID: *product})
		if err != nil {
			return refuse(ErrInvalid, "there is no such Product")
		}
		if prod.IsArchived {
			return refuse(ErrArchived, "the Product is archived and takes no more Projects")
		}
	}
	next.Product = *product
	note("product", true)
	return nil
}

// applyLists replaces the tags and the links when the change names them, held to the Organization's limits.
func (r *Records) applyLists(ctx context.Context, u *work.Unit, next *Facts, c FactsChange, note func(string, bool) bool) error {
	if c.Tags != nil {
		most, err := r.settings.Int(ctx, u, SettingMaxTags)
		if err != nil {
			return err
		}
		tags, err := checkTags(*c.Tags, int(most))
		if err != nil {
			return err
		}
		if note("tags", !slices.Equal(tags, next.Tags)) {
			next.Tags = tags
		}
	}
	if c.Links != nil {
		most, err := r.settings.Int(ctx, u, SettingMaxLinks)
		if err != nil {
			return err
		}
		if err = checkLinks(*c.Links, int(most)); err != nil {
			return err
		}
		if note("links", !slices.Equal(*c.Links, next.Links)) {
			next.Links = *c.Links
		}
	}
	return nil
}

// saveFacts writes the facts of a Project, as a new row or at the version that was read. Two first writers at once leave one row, and
// the other is told the facts changed since it read them.
func saveFacts(ctx context.Context, q *inventorydb.Queries, org, id uuid.UUID, version int64, exists bool, path string, f Facts) error {
	links, err := json.Marshal(f.Links)
	if err != nil {
		return err
	}
	if !exists {
		_, err = q.InsertFacts(ctx, inventorydb.InsertFactsParams{OrgID: org, ID: id, Description: f.Description, OwnerID: ref(f.Owner),
			SupportGroup: nullable(f.SupportGroup), Importance: nullable(f.Importance), ProductID: ref(f.Product), Links: links, Path: []byte(path), Source: SourceManual})
		if tenancy.IsDuplicate(err) {
			return ErrVersion
		}
		return err
	}
	_, err = q.UpdateFacts(ctx, inventorydb.UpdateFactsParams{OrgID: org, ID: id, Version: version, Description: f.Description, OwnerID: ref(f.Owner),
		SupportGroup: nullable(f.SupportGroup), Importance: nullable(f.Importance), ProductID: ref(f.Product), Links: links, Path: []byte(path), Source: SourceManual})
	return notFoundAsVersion(err)
}

// reindex makes everything that is found by the facts of a Project fit them: its tags when they changed, the path kept beside each of
// its tags, stars, identifiers and values, and the words by which it is found: those of its path, the name of its Product, its tags,
// its support group and its description, each with its prefixes. The path is as old as the last write of the facts.
func reindex(ctx context.Context, q *inventorydb.Queries, org, id uuid.UUID, path string, f Facts, product string, tagsChanged bool) error {
	if tagsChanged {
		if _, err := q.DeleteTags(ctx, inventorydb.DeleteTagsParams{OrgID: org, ProjectID: id}); err != nil {
			return err
		}
		if len(f.Tags) > 0 {
			ids, err := newIDs(len(f.Tags))
			if err != nil {
				return err
			}
			if err = q.InsertTags(ctx, inventorydb.InsertTagsParams{OrgID: org, ProjectID: id, Path: []byte(path), Ids: ids, Tags: f.Tags}); err != nil {
				return err
			}
		}
	}
	for _, refresh := range []func() (int64, error){
		func() (int64, error) {
			return q.RefreshTagsPath(ctx, inventorydb.RefreshTagsPathParams{OrgID: org, ProjectID: id, Path: []byte(path)})
		},
		func() (int64, error) {
			return q.RefreshStarsPath(ctx, inventorydb.RefreshStarsPathParams{OrgID: org, ProjectID: id, Path: []byte(path)})
		},
		func() (int64, error) {
			return q.RefreshIdentifiersPath(ctx, inventorydb.RefreshIdentifiersPathParams{OrgID: org, ProjectID: id, Path: []byte(path)})
		},
		func() (int64, error) {
			return q.RefreshFieldValuesPath(ctx, inventorydb.RefreshFieldValuesPathParams{OrgID: org, ProjectID: id, Path: []byte(path)})
		},
	} {
		if _, err := refresh(); err != nil {
			return err
		}
	}
	if _, err := q.DeleteTerms(ctx, inventorydb.DeleteTermsParams{OrgID: org, ProjectID: id}); err != nil {
		return err
	}
	terms := termsOf(path, product, strings.Join(f.Tags, " "), f.SupportGroup, f.Description)
	if len(terms) == 0 {
		return nil
	}
	ids, err := newIDs(len(terms))
	if err != nil {
		return err
	}
	return q.InsertTerms(ctx, inventorydb.InsertTermsParams{OrgID: org, ProjectID: id, Path: []byte(path), Ids: ids, Terms: terms})
}

// productNameOf is the name of a Product, empty for none.
func productNameOf(ctx context.Context, q *inventorydb.Queries, org, id uuid.UUID) (string, error) {
	if id == uuid.Nil {
		return "", nil
	}
	row, err := q.GetProduct(ctx, inventorydb.GetProductParams{OrgID: org, ID: id})
	return row.Name, err
}

// newIDs makes n ids.
func newIDs(n int) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, n)
	for range n {
		id, err := uuid.NewV7()
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

// lockFacts reads the facts of a Project and locks their row; a Project nobody described reads as empty facts at version 0.
func lockFacts(ctx context.Context, q *inventorydb.Queries, org, id uuid.UUID) (Facts, bool, error) {
	row, err := q.LockFacts(ctx, inventorydb.LockFactsParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return emptyFacts(), false, nil
	}
	if err != nil {
		return Facts{}, false, err
	}
	tagRows, err := q.TagsByProjects(ctx, inventorydb.TagsByProjectsParams{OrgID: org, Ids: []uuid.UUID{id}})
	if err != nil {
		return Facts{}, false, err
	}
	tags := make([]string, 0, len(tagRows))
	for _, t := range tagRows {
		tags = append(tags, t.Tag)
	}
	f, err := factsOf(row, tags)
	return f, true, err
}

// Star marks a Project as one the acting member wants to find again. A star that is there already changes nothing. A star is a
// person's own bookmark and leaves no entry in the ledger, for the ledger would be a browsable list of who starred what.
func (r *Records) Star(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	who, err := person(u)
	if err != nil {
		return err
	}
	p, err := r.places.ProjectIn(ctx, u, id)
	if err != nil {
		return projectErr(err)
	}
	most, err := r.settings.Int(ctx, u, SettingMaxStars)
	if err != nil {
		return err
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	held, err := q.CountStars(ctx, inventorydb.CountStarsParams{OrgID: org, MemberID: who, Bound: bound32(most)})
	if err != nil {
		return err
	}
	if held >= most {
		if got, serr := q.StarredAmong(ctx, inventorydb.StarredAmongParams{OrgID: org, MemberID: who, Ids: []uuid.UUID{id}}); serr != nil || len(got) > 0 {
			return serr
		}
		return refuse(ErrLimit, "you have starred as many Projects as you may: %d", most)
	}
	row, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = q.InsertStar(ctx, inventorydb.InsertStarParams{OrgID: org, ID: row, MemberID: who, ProjectID: id, Path: []byte(p.Path)})
	return err
}

// Unstar takes the acting member's star off a Project. No star there changes nothing.
func (*Records) Unstar(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	who, err := person(u)
	if err != nil {
		return err
	}
	_, err = inventorydb.New(u.Tx()).DeleteStar(ctx, inventorydb.DeleteStarParams{OrgID: u.Organization(), MemberID: who, ProjectID: id})
	return err
}

// checkOwnerChange holds a change of owner to what can be told today. A record with no owner takes the person who acts, and an owner
// lets go; nobody else is named an owner until the members of the Organization can be looked up. SEAM: when the kernel gives a lookup of
// members (Manifest.Lookups), replace the refusal of ErrNotAvailable here with a check that the member is one of the Organization's.
func checkOwnerChange(u *work.Unit, current, want uuid.UUID) error {
	if want != uuid.Nil && !actorIs(u, want) {
		return refuse(ErrNotAvailable, "a person other than you cannot be named an owner yet: the members of the Organization cannot be looked up")
	}
	if current != uuid.Nil && !actorIs(u, current) {
		return refuse(ErrNotYours, "the owner of the record changes it")
	}
	return nil
}

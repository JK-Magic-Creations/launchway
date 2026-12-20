package inventory

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// handlers are the module's handlers of the API: they decode, ask the records, and show what comes back.
type handlers struct {
	*Records
}

// ProductBody is a Product as the API shows it.
type ProductBody struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	Owner       string `json:"owner,omitempty"`
	Importance  string `json:"importance,omitempty"`
	Source      string `json:"source"`
	Archived    bool   `json:"archived"`
	// WordsPending is true while a job still rewrites the words of the Product's name in its Projects after a rename.
	WordsPending bool      `json:"words_pending"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	// Identifiers are the external identifiers of the Product, and Fields the values of its custom fields.
	Identifiers []Identifier `json:"identifiers"`
	Fields      []FieldValue `json:"fields"`
}

// Page is a page of items of any kind, with the cursor of the next page when there is one.
type Page[B any] struct {
	Items      []B     `json:"items"`
	NextCursor *string `json:"next_cursor,omitempty"`
}

// ProductPage is a page of Products.
type ProductPage = Page[ProductBody]

// NewProductBody is the body of inventoryCreateProduct.
type NewProductBody struct {
	Name        string `json:"name"`
	Slug        string `json:"slug,omitempty"`
	Description string `json:"description,omitempty"`
	Owner       string `json:"owner,omitempty"`
	Importance  string `json:"importance,omitempty"`
	// Identifiers are the external identifiers the Product carries from the start, and Fields the values of its custom fields.
	Identifiers []Identifier `json:"identifiers,omitempty"`
	Fields      []FieldValue `json:"fields,omitempty"`
}

// ProductChangeBody is the body of inventoryUpdateProduct. An empty owner or importance clears it.
type ProductChangeBody struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Owner       *string `json:"owner,omitempty"`
	Importance  *string `json:"importance,omitempty"`
	// Identifiers replaces the whole list; Fields sets the custom fields it names, and a field given an empty value is cleared.
	Identifiers *[]Identifier `json:"identifiers,omitempty"`
	Fields      []FieldValue  `json:"fields,omitempty"`
}

// ProductRef is the Product a Project is part of, as a Project shows it.
type ProductRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// ProjectBody is a Project as the API shows it: the kernel's Project and what the inventory says of it. A Project nobody described
// has empty facts, no Product and source "none".
type ProjectBody struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	DisplayName  string      `json:"display_name"`
	Path         string      `json:"path"`
	Default      bool        `json:"default"`
	State        string      `json:"state"`
	Frozen       bool        `json:"frozen"`
	Description  string      `json:"description"`
	Owner        string      `json:"owner,omitempty"`
	SupportGroup string      `json:"support_group,omitempty"`
	Importance   string      `json:"importance,omitempty"`
	Product      *ProductRef `json:"product,omitempty"`
	Tags         []string    `json:"tags"`
	Links        []Link      `json:"links"`
	Starred      bool        `json:"starred"`
	Source       string      `json:"source"`
	CreatedAt    time.Time   `json:"created_at"`
	UpdatedAt    time.Time   `json:"updated_at"`
	// Identifiers are the external identifiers of the Project, and Fields the values of its custom fields.
	Identifiers []Identifier `json:"identifiers"`
	Fields      []FieldValue `json:"fields"`
}

// ProjectPage is a page of Projects. Partial is true when the walk stopped at its budget with a page that is short (it may be empty):
// the list is not over, and NextCursor continues after the last entry looked at.
type ProjectPage struct {
	Items      []ProjectBody `json:"items"`
	NextCursor *string       `json:"next_cursor,omitempty"`
	Partial    bool          `json:"partial"`
}

// ProjectChangeBody is the body of inventoryUpdateProject. An empty owner, Product, support group or importance clears it; tags and
// links replace the whole list.
type ProjectChangeBody struct {
	Description  *string   `json:"description,omitempty"`
	Owner        *string   `json:"owner,omitempty"`
	SupportGroup *string   `json:"support_group,omitempty"`
	Importance   *string   `json:"importance,omitempty"`
	Product      *string   `json:"product,omitempty"`
	Tags         *[]string `json:"tags,omitempty"`
	Links        *[]Link   `json:"links,omitempty"`
	// Identifiers replaces the whole list; Fields sets the custom fields it names, and a field given an empty value is cleared.
	Identifiers *[]Identifier `json:"identifiers,omitempty"`
	Fields      []FieldValue  `json:"fields,omitempty"`
}

func idText(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

func productBody(p Product) ProductBody {
	return ProductBody{ID: p.ID.String(), Name: p.Name, Slug: p.Slug, Description: p.Description, Owner: idText(p.Owner), Importance: p.Importance, Source: p.Source,
		Archived: p.Archived, WordsPending: p.WordsPending, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, Identifiers: p.Identifiers, Fields: fieldsBody(p.Fields)}
}

func projectBody(v ProjectView) ProjectBody {
	p, f := v.Project, v.Facts
	out := ProjectBody{ID: p.ID.String(), Name: p.Name, DisplayName: p.Name, Path: p.Path, Default: p.Default, State: p.State, Frozen: p.Frozen,
		Description: f.Description, Owner: idText(f.Owner), SupportGroup: f.SupportGroup, Importance: f.Importance, Tags: f.Tags, Links: f.Links,
		Starred: v.Starred, Source: f.Source, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, Identifiers: v.Identifiers, Fields: fieldsBody(v.Fields)}
	if p.Default {
		out.DisplayName = DefaultProjectTitle
	}
	if out.Source == "" {
		out.Source = "none"
	}
	if v.Product != nil {
		out.Product = &ProductRef{ID: v.Product.ID.String(), Name: v.Product.Name, Slug: v.Product.Slug}
	}
	return out
}

func productETag(p Product) string {
	return api.ETagOf("inventory-product", p.ID.String(), strconv.FormatInt(p.Version, 10))
}

func projectETag(v ProjectView) string {
	return api.ETagOf("inventory-project", v.Project.ID.String(), strconv.FormatInt(v.Facts.Version, 10))
}

// problem turns the module's errors into the API's; any other error is the framework's to map.
func problem(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return api.NewError("not_found", "There is no such record.")
	case errors.Is(err, ErrTaken):
		return api.NewError("already_exists", sentence(err))
	case errors.Is(err, ErrArchived):
		return api.NewError("conflict", sentence(err))
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrLimit), errors.Is(err, ErrNotAvailable):
		return api.NewError("unprocessable", sentence(err))
	case errors.Is(err, ErrPerson), errors.Is(err, ErrNotYours):
		return api.NewError("forbidden", sentence(err))
	case errors.Is(err, ErrVersion):
		return api.NewError("precondition_failed", "The record changed since it was read. Read it again.")
	}
	return err
}

// sentence is the detail of a refusal of the module, which says what is wrong in words.
func sentence(err error) string {
	d := detailOf(err)
	if !strings.HasSuffix(d, ".") {
		d += "."
	}
	return d
}

// memberOf reads an id a body names: the nil id for none, and a refusal for text that is not an id.
func memberOf(what, s string) (uuid.UUID, error) {
	if s == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, problem(refuse(ErrInvalid, "the %s is an id", what))
	}
	return id, nil
}

// optionalID reads a pointer to text that names an id.
func optionalID(what string, s *string) (*uuid.UUID, error) {
	if s == nil {
		return nil, nil
	}
	id, err := memberOf(what, *s)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// listPage reads and shows a page: it asks read for the rows after the position of the cursor, at most one more than a page, cuts them
// to the page and returns the items shown and the cursor of the next page.
func listPage[T, B any](call *api.OrgCall, read func(after []string, size int32) ([]T, error), position func(T) []string, show func(T) B) (Page[B], error) {
	page, err := call.Page()
	if err != nil {
		return Page[B]{}, err
	}
	rows, err := read(page.After, page.Fetch())
	if err != nil {
		return Page[B]{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, position)
	return Page[B]{Items: mapRows(rows, show), NextCursor: next}, err
}

// first is the first of the values of a position, empty for the first page.
func first(after []string) string {
	if len(after) > 0 {
		return after[0]
	}
	return ""
}

func (h *handlers) listProducts(ctx context.Context, call *api.OrgCall, _ api.None) (ProductPage, error) {
	state, _ := call.Query("state")
	return listPage(call, func(after []string, size int32) ([]Product, error) {
		return h.ListProducts(ctx, call.Unit, state, first(after), size)
	}, func(p Product) []string { return []string{p.Slug} }, productBody)
}

func (h *handlers) createProduct(ctx context.Context, call *api.OrgCall, in NewProductBody) (ProductBody, error) {
	owner, err := memberOf("owner", in.Owner)
	if err != nil {
		return ProductBody{}, err
	}
	p, err := h.CreateProduct(ctx, call.Unit, NewProduct{Name: in.Name, Slug: in.Slug, Description: in.Description, Owner: owner, Importance: in.Importance, Identifiers: in.Identifiers, Fields: in.Fields})
	if err != nil {
		return ProductBody{}, problem(err)
	}
	call.SetStatus(201)
	call.SetETag(productETag(p))
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/inventory/products/" + p.Slug)
	return productBody(p), nil
}

func (h *handlers) getProduct(ctx context.Context, call *api.OrgCall, _ api.None) (ProductBody, error) {
	p, err := h.Product(ctx, call.Unit, call.Path("product"))
	if err != nil {
		return ProductBody{}, problem(err)
	}
	call.SetETag(productETag(p))
	return productBody(p), nil
}

// currentProduct finds the Product of the route and checks If-Match against its version.
func (h *handlers) currentProduct(ctx context.Context, call *api.OrgCall) (Product, error) {
	p, err := h.Product(ctx, call.Unit, call.Path("product"))
	if err != nil {
		return Product{}, problem(err)
	}
	return p, call.CheckIfMatch(productETag(p))
}

func (h *handlers) changeProduct(ctx context.Context, call *api.OrgCall, c ProductChange) (ProductBody, error) {
	p, err := h.currentProduct(ctx, call)
	if err != nil {
		return ProductBody{}, err
	}
	p, err = h.UpdateProduct(ctx, call.Unit, p.ID, p.Version, c)
	if err != nil {
		return ProductBody{}, problem(err)
	}
	call.SetETag(productETag(p))
	return productBody(p), nil
}

func (h *handlers) updateProduct(ctx context.Context, call *api.OrgCall, in ProductChangeBody) (ProductBody, error) {
	owner, err := optionalID("owner", in.Owner)
	if err != nil {
		return ProductBody{}, err
	}
	return h.changeProduct(ctx, call, ProductChange{Name: in.Name, Description: in.Description, Owner: owner, Importance: in.Importance, Identifiers: in.Identifiers, Fields: in.Fields})
}

func (h *handlers) archiveProduct(ctx context.Context, call *api.OrgCall, _ api.None) (ProductBody, error) {
	yes := true
	return h.changeProduct(ctx, call, ProductChange{Archived: &yes})
}

func (h *handlers) unarchiveProduct(ctx context.Context, call *api.OrgCall, _ api.None) (ProductBody, error) {
	no := false
	return h.changeProduct(ctx, call, ProductChange{Archived: &no})
}

// projectQueryOf reads the filters of a list of Projects from the query of the call.
func projectQueryOf(call *api.OrgCall, page api.PageRequest) (ProjectQuery, error) {
	q := ProjectQuery{Limit: int(page.Fetch()), AfterPath: first(page.After), Mine: flag(call, "mine"), Starred: flag(call, "starred")}
	if len(page.After) == 2 {
		id, err := uuid.Parse(page.After[1])
		if err != nil {
			return q, api.ErrCursor
		}
		q.AfterID = id
	}
	for name, dst := range map[string]*string{"tag": &q.Tag, "state": &q.State, "q": &q.Q} {
		if v, ok := call.Query(name); ok {
			*dst = v
		}
	}
	for name, dst := range map[string]*uuid.UUID{"product": &q.Product, "owner": &q.Owner} {
		if v, ok := call.Query(name); ok {
			id, err := memberOf(name, v)
			if err != nil {
				return q, err
			}
			*dst = id
		}
	}
	var err error
	if q.Identifier, err = pairQuery(call, "identifier", "a scheme key"); err != nil {
		return q, err
	}
	pair, err := pairQuery(call, "field", "a field key")
	if pair != nil {
		q.FieldKey, q.FieldValue = pair.Scheme, pair.Value
	}
	if err != nil {
		return q, err
	}
	return q, nil
}

func (h *handlers) listProjects(ctx context.Context, call *api.OrgCall, _ api.None) (ProjectPage, error) {
	page, err := call.Page()
	if err != nil {
		return ProjectPage{}, err
	}
	q, err := projectQueryOf(call, page)
	if err != nil {
		return ProjectPage{}, err
	}
	list, err := h.ListProjects(ctx, call.Unit, q)
	if err != nil {
		return ProjectPage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, list.Rows, func(r ProjectRow) []string { return r.Cursor })
	if err == nil && list.Resume != nil && next == nil {
		// The page is short because the walk looked at as many entries as its budget allows, not because the list ended: say where to go on.
		next, err = page.Next(list.Resume)
	}
	out := ProjectPage{Items: make([]ProjectBody, 0, len(rows)), NextCursor: next, Partial: list.Resume != nil}
	for _, r := range rows {
		if r.View != nil {
			out.Items = append(out.Items, projectBody(*r.View))
		}
	}
	return out, err
}

func (h *handlers) getProject(ctx context.Context, call *api.OrgCall, _ api.None) (ProjectBody, error) {
	id, err := projectID(call)
	if err != nil {
		return ProjectBody{}, err
	}
	v, err := h.ProjectOf(ctx, call.Unit, id)
	if err != nil {
		return ProjectBody{}, problem(err)
	}
	call.SetETag(projectETag(v))
	return projectBody(v), nil
}

// projectID is the id of the Project of the route; the contract holds it to the form of a uuid.
func projectID(call *api.OrgCall) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("project"))
	if err != nil {
		return uuid.Nil, problem(ErrNotFound)
	}
	return id, nil
}

func (h *handlers) updateProject(ctx context.Context, call *api.OrgCall, in ProjectChangeBody) (ProjectBody, error) {
	id, err := projectID(call)
	if err != nil {
		return ProjectBody{}, err
	}
	cur, err := h.ProjectOf(ctx, call.Unit, id)
	if err != nil {
		return ProjectBody{}, problem(err)
	}
	if err = call.CheckIfMatch(projectETag(cur)); err != nil {
		return ProjectBody{}, err
	}
	c := FactsChange{Description: in.Description, SupportGroup: in.SupportGroup, Importance: in.Importance, Tags: in.Tags, Links: in.Links, Identifiers: in.Identifiers, Fields: in.Fields}
	if c.Owner, err = optionalID("owner", in.Owner); err != nil {
		return ProjectBody{}, err
	}
	if c.Product, err = optionalID("Product", in.Product); err != nil {
		return ProjectBody{}, err
	}
	v, err := h.UpdateProject(ctx, call.Unit, id, cur.Facts.Version, c)
	if err != nil {
		return ProjectBody{}, problem(err)
	}
	call.SetETag(projectETag(v))
	return projectBody(v), nil
}

func (h *handlers) starProject(ctx context.Context, call *api.OrgCall, _ api.None) (ProjectBody, error) {
	return h.setStar(ctx, call, true)
}

func (h *handlers) unstarProject(ctx context.Context, call *api.OrgCall, _ api.None) (ProjectBody, error) {
	return h.setStar(ctx, call, false)
}

// setStar stars or unstars the Project of the route and shows it as it is now.
func (h *handlers) setStar(ctx context.Context, call *api.OrgCall, on bool) (ProjectBody, error) {
	id, err := projectID(call)
	if err != nil {
		return ProjectBody{}, err
	}
	if on {
		err = h.Star(ctx, call.Unit, id)
	} else {
		err = h.Unstar(ctx, call.Unit, id)
	}
	if err != nil {
		return ProjectBody{}, problem(err)
	}
	v, err := h.ProjectOf(ctx, call.Unit, id)
	if err != nil {
		return ProjectBody{}, problem(err)
	}
	call.SetETag(projectETag(v))
	return projectBody(v), nil
}

// flag reads a query parameter that is true when it says so.
func flag(call *api.OrgCall, name string) bool {
	v, _ := call.Query(name)
	return v == "true"
}

// pairQuery reads a query parameter made of a key, a colon and a value; nil when the call does not send it.
func pairQuery(call *api.OrgCall, name, what string) (*Identifier, error) {
	v, ok := call.Query(name)
	if !ok {
		return nil, nil
	}
	key, value, found := strings.Cut(v, ":")
	if !found || key == "" || value == "" {
		return nil, problem(refuse(ErrInvalid, "the %s is %s, a colon and the value", name, what))
	}
	return &Identifier{Scheme: key, Value: value}, nil
}

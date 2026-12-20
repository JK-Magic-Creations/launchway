package inventory

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// LevelNameBody is what an Organization calls a level, as the API shows it.
type LevelNameBody struct {
	Level    string `json:"level"`
	Singular string `json:"singular"`
	Plural   string `json:"plural"`
	Default  bool   `json:"default"`
}

// LevelNamesBody is the names of the three levels.
type LevelNamesBody struct {
	Levels []LevelNameBody `json:"levels"`
}

// LevelNameChange is the new names of one level; both empty returns the level to its defaults.
type LevelNameChange struct {
	Level    string `json:"level"`
	Singular string `json:"singular"`
	Plural   string `json:"plural"`
}

// LevelNamesChange is the body of inventorySetLevelNames: the levels to name, and no other.
type LevelNamesChange struct {
	Levels []LevelNameChange `json:"levels"`
}

func levelNamesBody(names []LevelName) LevelNamesBody {
	return LevelNamesBody{Levels: mapRows(names, func(n LevelName) LevelNameBody { return LevelNameBody(n) })}
}

func (h *handlers) getLevelNames(ctx context.Context, call *api.OrgCall, _ api.None) (LevelNamesBody, error) {
	names, err := h.LevelNames(ctx, call.Unit)
	return levelNamesBody(names), problem(err)
}

func (h *handlers) setLevelNames(ctx context.Context, call *api.OrgCall, in LevelNamesChange) (LevelNamesBody, error) {
	names := make([]LevelName, 0, len(in.Levels))
	for _, l := range in.Levels {
		names = append(names, LevelName{Level: l.Level, Singular: l.Singular, Plural: l.Plural})
	}
	out, err := h.SetLevelNames(ctx, call.Unit, names)
	return levelNamesBody(out), problem(err)
}

// SchemeBody is an identifier scheme as the API shows it.
type SchemeBody struct {
	Key       string    `json:"key"`
	Label     string    `json:"label"`
	Pattern   string    `json:"pattern,omitempty"`
	Unique    bool      `json:"unique"`
	Levels    []string  `json:"levels"`
	Required  []string  `json:"required_levels"`
	Retired   bool      `json:"retired"`
	ETag      string    `json:"etag"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SchemePage is a page of identifier schemes.
type SchemePage = Page[SchemeBody]

// NewSchemeBody is the body of inventoryDefineIdentifierScheme.
type NewSchemeBody struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Pattern  string   `json:"pattern,omitempty"`
	Unique   bool     `json:"unique,omitempty"`
	Levels   []string `json:"levels"`
	Required []string `json:"required_levels,omitempty"`
}

func schemeETag(s Scheme) string {
	return api.ETagOf("inventory-scheme", s.ID.String(), strconv.FormatInt(s.Version, 10))
}

func schemeBody(s Scheme) SchemeBody {
	return SchemeBody{Key: s.Key, Label: s.Label, Pattern: s.Pattern, Unique: s.Unique, Levels: s.Levels, Required: nonNilText(s.Required), Retired: s.Retired,
		ETag: schemeETag(s), CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt}
}

func (h *handlers) listSchemes(ctx context.Context, call *api.OrgCall, _ api.None) (SchemePage, error) {
	state, _ := call.Query("state")
	return listPage(call, func(after []string, size int32) ([]Scheme, error) {
		return h.ListSchemes(ctx, call.Unit, state, first(after), size)
	}, func(s Scheme) []string { return []string{s.Key} }, schemeBody)
}

func (h *handlers) defineScheme(ctx context.Context, call *api.OrgCall, in NewSchemeBody) (SchemeBody, error) {
	s, err := h.DefineScheme(ctx, call.Unit, NewScheme(in))
	if err != nil {
		return SchemeBody{}, problem(err)
	}
	call.SetStatus(201)
	call.SetETag(schemeETag(s))
	return schemeBody(s), nil
}

func (h *handlers) retireScheme(ctx context.Context, call *api.OrgCall, _ api.None) (SchemeBody, error) {
	s, err := h.Scheme(ctx, call.Unit, call.Path("scheme"))
	if err != nil {
		return SchemeBody{}, problem(err)
	}
	if err = call.CheckIfMatch(schemeETag(s)); err != nil {
		return SchemeBody{}, err
	}
	s, err = h.RetireScheme(ctx, call.Unit, s.Key, s.Version)
	if err != nil {
		return SchemeBody{}, problem(err)
	}
	call.SetETag(schemeETag(s))
	return schemeBody(s), nil
}

// FieldBody is a custom field as the API shows it.
type FieldBody struct {
	Level      string    `json:"level"`
	Key        string    `json:"key"`
	Label      string    `json:"label"`
	Type       string    `json:"type"`
	Choices    []string  `json:"choices"`
	Required   bool      `json:"required"`
	EditableBy string    `json:"editable_by"`
	Retired    bool      `json:"retired"`
	ETag       string    `json:"etag"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// FieldPage is a page of custom fields.
type FieldPage = Page[FieldBody]

// NewFieldBody is the body of inventoryDefineFieldDefinition.
type NewFieldBody struct {
	Level      string   `json:"level"`
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	Type       string   `json:"type"`
	Choices    []string `json:"choices,omitempty"`
	Required   bool     `json:"required,omitempty"`
	EditableBy string   `json:"editable_by,omitempty"`
}

func fieldETag(d FieldDef) string {
	return api.ETagOf("inventory-field", d.ID.String(), strconv.FormatInt(d.Version, 10))
}

func fieldBody(d FieldDef) FieldBody {
	return FieldBody{Level: d.Level, Key: d.Key, Label: d.Label, Type: d.Type, Choices: nonNilText(d.Choices), Required: d.Required, EditableBy: d.EditableBy,
		Retired: d.Retired, ETag: fieldETag(d), CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt}
}

func (h *handlers) listFields(ctx context.Context, call *api.OrgCall, _ api.None) (FieldPage, error) {
	level, _ := call.Query("level")
	state, _ := call.Query("state")
	return listPage(call, func(after []string, size int32) ([]FieldDef, error) {
		var afterLevel, afterKey string
		if len(after) == 2 {
			afterLevel, afterKey = after[0], after[1]
		}
		return h.ListFields(ctx, call.Unit, level, state, afterLevel, afterKey, size)
	}, func(d FieldDef) []string { return []string{d.Level, d.Key} }, fieldBody)
}

func (h *handlers) defineField(ctx context.Context, call *api.OrgCall, in NewFieldBody) (FieldBody, error) {
	d, err := h.DefineField(ctx, call.Unit, NewField(in))
	if err != nil {
		return FieldBody{}, problem(err)
	}
	call.SetStatus(201)
	call.SetETag(fieldETag(d))
	return fieldBody(d), nil
}

func (h *handlers) retireField(ctx context.Context, call *api.OrgCall, _ api.None) (FieldBody, error) {
	d, err := h.Field(ctx, call.Unit, call.Path("level"), call.Path("key"))
	if err != nil {
		return FieldBody{}, problem(err)
	}
	if err = call.CheckIfMatch(fieldETag(d)); err != nil {
		return FieldBody{}, err
	}
	d, err = h.RetireField(ctx, call.Unit, d.Level, d.Key, d.Version)
	if err != nil {
		return FieldBody{}, problem(err)
	}
	call.SetETag(fieldETag(d))
	return fieldBody(d), nil
}

// fieldsBody is the custom values as the API shows them: a list, empty when there are none.
func fieldsBody(m []FieldValue) []FieldValue {
	if m == nil {
		return []FieldValue{}
	}
	return m
}

// OwnerReasonBody is the body of the four operations that clear an owner or take ownership: why it is done, which the ledger keeps.
type OwnerReasonBody struct {
	Reason string `json:"reason"`
}

// ownerProduct changes the owner of the Product of the route, at the version If-Match names.
func (h *handlers) ownerProduct(ctx context.Context, call *api.OrgCall, in OwnerReasonBody, move func(context.Context, *work.Unit, uuid.UUID, int64, string) (Product, error)) (ProductBody, error) {
	p, err := h.currentProduct(ctx, call)
	if err != nil {
		return ProductBody{}, err
	}
	p, err = move(ctx, call.Unit, p.ID, p.Version, in.Reason)
	if err != nil {
		return ProductBody{}, problem(err)
	}
	call.SetETag(productETag(p))
	return productBody(p), nil
}

// ownerProject changes the owner of the Project of the route, at the version of its facts that If-Match names.
func (h *handlers) ownerProject(ctx context.Context, call *api.OrgCall, in OwnerReasonBody, move func(context.Context, *work.Unit, uuid.UUID, int64, string) (ProjectView, error)) (ProjectBody, error) {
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
	v, err := move(ctx, call.Unit, id, cur.Facts.Version, in.Reason)
	if err != nil {
		return ProjectBody{}, problem(err)
	}
	call.SetETag(projectETag(v))
	return projectBody(v), nil
}

func (h *handlers) clearProductOwner(ctx context.Context, call *api.OrgCall, in OwnerReasonBody) (ProductBody, error) {
	return h.ownerProduct(ctx, call, in, h.ClearProductOwner)
}

func (h *handlers) takeProductOwnership(ctx context.Context, call *api.OrgCall, in OwnerReasonBody) (ProductBody, error) {
	return h.ownerProduct(ctx, call, in, h.TakeProductOwnership)
}

func (h *handlers) clearProjectOwner(ctx context.Context, call *api.OrgCall, in OwnerReasonBody) (ProjectBody, error) {
	return h.ownerProject(ctx, call, in, h.ClearProjectOwner)
}

func (h *handlers) takeProjectOwnership(ctx context.Context, call *api.OrgCall, in OwnerReasonBody) (ProjectBody, error) {
	return h.ownerProject(ctx, call, in, h.TakeProjectOwnership)
}

package inventory

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory/inventorydb"
)

// The states a list of Projects may ask for.
const (
	// StateActive lists the Projects that are not archived; the default.
	StateActive = "active"
	// StateArchived lists the Projects that are archived.
	StateArchived = "archived"
	// StateAll lists both.
	StateAll = "all"
)

// ProjectQuery says which Projects the list returns. Every field left empty selects everything; the fields together select the
// Projects that fit all of them.
type ProjectQuery struct {
	// Product is the Product the Projects are part of.
	Product uuid.UUID
	// Owner is the member who owns the Projects.
	Owner uuid.UUID
	// Mine selects the Projects the acting member owns; it is not given with Owner.
	Mine bool
	// Tag is a tag the Projects have.
	Tag string
	// Starred selects the Projects the acting member starred.
	Starred bool
	// Identifier selects the Projects that carry an identifier of a scheme.
	Identifier *Identifier
	// FieldKey and FieldValue select the Projects whose custom field holds a value, with both given.
	FieldKey, FieldValue string
	// State is StateActive (when empty), StateArchived or StateAll.
	State string
	// Q is a text to find in the path of a Project, its description, its support group, its tags and the name of its Product.
	Q string
	// After is the path of the last Project of the page before; empty for the first page.
	After string
	// Limit is the most Projects returned.
	Limit int
}

// ListProjects returns a page of the Projects of the unit's Organization in the order of their paths. With no Product, owner, tag or
// star asked for, the kernel's index of paths is read a page at a time whatever the Organization holds; with one, the facts select
// the Projects first, at most the setting max_list_matches, and the kernel reads those in the order of their paths. A Project with no
// facts is listed all the same, under no Product.
func (r *Records) ListProjects(ctx context.Context, u *work.Unit, query ProjectQuery) ([]ProjectView, error) {
	most, err := r.settings.Int(ctx, u, SettingMatchLimit)
	if err != nil {
		return nil, err
	}
	f := projects.Filter{After: query.After, Limit: query.Limit}
	if f.State, err = kernelState(query.State); err != nil {
		return nil, err
	}
	q, org, limit := inventorydb.New(u.Tx()), u.Organization(), int(most)
	who, query, err := r.whose(u, query)
	if err != nil {
		return nil, err
	}
	ids, narrowed, err := r.matches(ctx, q, org, who, query, limit)
	if err != nil {
		return nil, err
	}
	f.Restrict, f.Within = narrowed, ids
	if err = search(ctx, q, org, query.Q, limit, &f); err != nil {
		return nil, err
	}
	ps, err := r.places.ListIn(ctx, u, f)
	if err != nil {
		return nil, err
	}
	return view(ctx, u, ps)
}

// kernelState is the kernel's state for the state a list asks for: none for all.
func kernelState(state string) (string, error) {
	switch state {
	case "", StateActive:
		return projects.StateActive, nil
	case StateArchived:
		return projects.StateArchived, nil
	case StateAll:
		return "", nil
	}
	return "", refuse(ErrInvalid, "the state is active, archived or all")
}

// whose settles what "mine" means for the person asking: the Projects the person owns. It returns the person, when the list needs one.
func (*Records) whose(u *work.Unit, query ProjectQuery) (uuid.UUID, ProjectQuery, error) {
	if query.Tag != "" && !tagPattern.MatchString(query.Tag) {
		return uuid.Nil, query, refuse(ErrInvalid, "a tag is lower-case letters, digits, dot, dash and underscore")
	}
	if !query.Mine && !query.Starred {
		return uuid.Nil, query, nil
	}
	who, err := person(u)
	if err != nil {
		return uuid.Nil, query, err
	}
	if query.Mine {
		if query.Owner != uuid.Nil {
			return uuid.Nil, query, refuse(ErrInvalid, "ask for the Projects of an owner or for mine, not both")
		}
		query.Owner = who
	}
	return who, query, nil
}

// search narrows the filter to what a text finds: the Projects whose paths hold it and those whose facts do.
func search(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, text string, limit int, f *projects.Filter) error {
	text = strings.ToLower(strings.TrimSpace(text))
	if len(text) > nameBound {
		return refuse(ErrInvalid, "the text to find has at most %d characters", nameBound)
	}
	if text == "" {
		return nil
	}
	found, err := q.SearchFacts(ctx, inventorydb.SearchFactsParams{OrgID: org, Q: text, RowLimit: bound32(int64(limit) + 1)})
	if err != nil {
		return err
	}
	if len(found) > limit {
		return refuse(ErrLimit, "the text matches more than %d Projects by their facts: narrow it", limit)
	}
	if pathText.MatchString(text) {
		f.Contains, f.Also = text, found
		return nil
	}
	// No path holds such a text, so only what the facts found is listed, and only where the other filters let it through.
	if f.Restrict {
		found = slices.DeleteFunc(found, func(id uuid.UUID) bool { return !slices.Contains(f.Within, id) })
	}
	f.Restrict, f.Within = true, found
	return nil
}

// matches selects the ids the filters of the facts, the stars, the identifiers and the custom fields allow, the Projects that fit all
// of them; narrowed says there was such a filter.
func (*Records) matches(ctx context.Context, q *inventorydb.Queries, org, who uuid.UUID, query ProjectQuery, limit int) (ids []uuid.UUID, narrowed bool, err error) {
	var sets [][]uuid.UUID
	if query.Product != uuid.Nil || query.Owner != uuid.Nil || query.Tag != "" || query.Starred {
		set, serr := factMatches(ctx, q, org, who, query, limit)
		if serr != nil {
			return nil, true, serr
		}
		sets = append(sets, set)
	}
	if query.Identifier != nil {
		set, serr := identifierMatches(ctx, q, org, *query.Identifier, limit)
		if serr != nil {
			return nil, true, serr
		}
		sets = append(sets, set)
	}
	if query.FieldKey != "" || query.FieldValue != "" {
		set, serr := fieldMatches(ctx, q, org, query.FieldKey, query.FieldValue, limit)
		if serr != nil {
			return nil, true, serr
		}
		sets = append(sets, set)
	}
	if len(sets) == 0 {
		return nil, false, nil
	}
	return intersect(sets), true, nil
}

// tooMany refuses a filter that selects more than the Organization's limit.
func tooMany(ids []uuid.UUID, limit int) error {
	if len(ids) > limit {
		return refuse(ErrLimit, "the filters select more than %d Projects: narrow them", limit)
	}
	return nil
}

func factMatches(ctx context.Context, q *inventorydb.Queries, org, who uuid.UUID, query ProjectQuery, limit int) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	var err error
	if query.Starred {
		ids, err = q.MatchStarred(ctx, inventorydb.MatchStarredParams{OrgID: org, MemberID: who, HasProduct: query.Product != uuid.Nil, ProductID: ref(query.Product),
			HasOwner: query.Owner != uuid.Nil, OwnerID: ref(query.Owner), Tag: query.Tag, RowLimit: bound32(int64(limit) + 1)})
	} else {
		ids, err = q.MatchFacts(ctx, inventorydb.MatchFactsParams{OrgID: org, HasProduct: query.Product != uuid.Nil, ProductID: ref(query.Product),
			HasOwner: query.Owner != uuid.Nil, OwnerID: ref(query.Owner), Tag: query.Tag, RowLimit: bound32(int64(limit) + 1)})
	}
	if err != nil {
		return nil, err
	}
	return ids, tooMany(ids, limit)
}

func identifierMatches(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, id Identifier, limit int) ([]uuid.UUID, error) {
	s, err := q.GetSchemeByKey(ctx, inventorydb.GetSchemeByKeyParams{OrgID: org, Key: id.Scheme})
	if tenancy.IsNoRows(err) {
		return nil, refuse(ErrInvalid, "there is no identifier scheme %q", id.Scheme)
	}
	if err != nil {
		return nil, err
	}
	ids, err := q.MatchIdentifier(ctx, inventorydb.MatchIdentifierParams{OrgID: org, SchemeID: s.ID, Value: id.Value, Level: LevelProject, RowLimit: bound32(int64(limit) + 1)})
	if err != nil {
		return nil, err
	}
	return ids, tooMany(ids, limit)
}

func fieldMatches(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, key, value string, limit int) ([]uuid.UUID, error) {
	if key == "" || value == "" {
		return nil, refuse(ErrInvalid, "name the custom field and the value to find")
	}
	row, err := q.GetFieldDefinition(ctx, inventorydb.GetFieldDefinitionParams{OrgID: org, Level: LevelProject, Key: key})
	if tenancy.IsNoRows(err) {
		return nil, refuse(ErrInvalid, "there is no custom field %q for Projects", key)
	}
	if err != nil {
		return nil, err
	}
	d := fieldOf(row)
	canon, err := canonical(d, value)
	if err != nil {
		return nil, err
	}
	ids, err := q.MatchFieldValue(ctx, inventorydb.MatchFieldValueParams{OrgID: org, DefinitionID: d.ID, Value: canon, RowLimit: bound32(int64(limit) + 1)})
	if err != nil {
		return nil, err
	}
	return ids, tooMany(ids, limit)
}

// intersect is the ids that every set holds.
func intersect(sets [][]uuid.UUID) []uuid.UUID {
	out := slices.Clone(sets[0])
	for _, s := range sets[1:] {
		held := make(map[uuid.UUID]bool, len(s))
		for _, id := range s {
			held[id] = true
		}
		out = slices.DeleteFunc(out, func(id uuid.UUID) bool { return !held[id] })
	}
	return out
}

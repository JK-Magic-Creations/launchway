package inventory

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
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
	ids, narrowed, err := matches(ctx, q, org, who, query, limit)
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

// matches selects the ids the filters of the facts and of the stars allow; narrowed says there was such a filter.
func matches(ctx context.Context, q *inventorydb.Queries, org, who uuid.UUID, query ProjectQuery, limit int) (ids []uuid.UUID, narrowed bool, err error) {
	if query.Product == uuid.Nil && query.Owner == uuid.Nil && query.Tag == "" && !query.Starred {
		return nil, false, nil
	}
	if query.Starred {
		ids, err = q.MatchStarred(ctx, inventorydb.MatchStarredParams{OrgID: org, MemberID: who, HasProduct: query.Product != uuid.Nil, ProductID: ref(query.Product),
			HasOwner: query.Owner != uuid.Nil, OwnerID: ref(query.Owner), Tag: query.Tag, RowLimit: bound32(int64(limit) + 1)})
	} else {
		ids, err = q.MatchFacts(ctx, inventorydb.MatchFactsParams{OrgID: org, HasProduct: query.Product != uuid.Nil, ProductID: ref(query.Product),
			HasOwner: query.Owner != uuid.Nil, OwnerID: ref(query.Owner), Tag: query.Tag, RowLimit: bound32(int64(limit) + 1)})
	}
	if err != nil {
		return nil, true, err
	}
	if len(ids) > limit {
		return nil, true, refuse(ErrLimit, "the filters select more than %d Projects: narrow them", limit)
	}
	return ids, true, nil
}

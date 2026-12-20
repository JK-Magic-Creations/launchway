package inventory

import (
	"cmp"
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

// maxUUID is the id that sorts after every other, so a position made of a path alone starts after every Project at that path.
func maxUUID() uuid.UUID {
	return uuid.UUID{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
}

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
	// Q is up to three words to find: a Project is found when it has every word among the words of its path, its description, its
	// support group and its tags, or, for one word, when its path starts with it.
	Q string
	// AfterPath and AfterID are the position after which the page starts: the path of the last Project of the page before and, in a
	// list selected by facts, its id; empty for the first page.
	AfterPath string
	AfterID   uuid.UUID
	// Limit is the most rows returned. The caller asks for one more than a page, to know whether there is another.
	Limit int
}

// ProjectRow is one place of a list: where it sorts, the cursor that continues after it, and the Project when the kernel still has one
// in the state asked for. A row whose Project is gone, or in another state, is kept so the page ends where the index ended.
type ProjectRow struct {
	ID     uuid.UUID
	Cursor []string
	View   *ProjectView
}

// ListProjects returns a page of the Projects of the unit's Organization in the order of their paths, whatever the Organization holds:
// the kernel's index of paths for a list with no filter; the index of the kind of fact a filter names, in the order of the paths kept
// beside each fact, for a list selected by facts; and, for a search by itself, the words of the Projects and the paths that start with
// the text, put in order together. A Project with no facts is listed all the same, under no Product.
func (r *Records) ListProjects(ctx context.Context, u *work.Unit, query ProjectQuery) ([]ProjectRow, error) {
	state, err := kernelState(query.State)
	if err != nil {
		return nil, err
	}
	words, err := searchWords(query.Q)
	if err != nil {
		return nil, err
	}
	who, query, err := r.whose(u, query)
	if err != nil {
		return nil, err
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	d, err := driverOf(ctx, q, org, who, query, words)
	if err != nil {
		return nil, err
	}
	switch {
	case d.kind == "" && len(words) == 0:
		return r.listByPath(ctx, u, query, state)
	case d.kind == "":
		return r.search(ctx, u, q, org, query, words, state)
	}
	return r.listByFacts(ctx, u, q, org, query, d, state)
}

// searchWords are the words of a search text, at most three.
func searchWords(text string) ([]string, error) {
	words := wordsOf(text)
	if len(words) > 3 {
		return nil, refuse(ErrInvalid, "a search takes at most three words")
	}
	if len(text) > nameBound {
		return nil, refuse(ErrInvalid, "the text to find has at most %d characters", nameBound)
	}
	return words, nil
}

// listByPath is the list with nothing to select by: the kernel's index of paths.
func (r *Records) listByPath(ctx context.Context, u *work.Unit, query ProjectQuery, state string) ([]ProjectRow, error) {
	ps, err := r.places.ListIn(ctx, u, projects.Filter{After: query.AfterPath, Limit: query.Limit, State: state})
	if err != nil {
		return nil, err
	}
	return rowsOf(ctx, u, ps, nil)
}

// rowsOf makes the rows of Projects the kernel gave, with the facts of each, and adds the rows named in extra that the kernel did not
// give, with no Project.
func rowsOf(ctx context.Context, u *work.Unit, ps []projects.Project, extra []driven) ([]ProjectRow, error) {
	views, err := view(ctx, u, ps)
	if err != nil {
		return nil, err
	}
	out := make([]ProjectRow, 0, len(views)+len(extra))
	seen := map[uuid.UUID]bool{}
	for i := range views {
		seen[views[i].Project.ID] = true
		out = append(out, ProjectRow{ID: views[i].Project.ID, Cursor: []string{views[i].Project.Path}, View: &views[i]})
	}
	for _, e := range extra {
		if !seen[e.ProjectID] {
			out = append(out, ProjectRow{ID: e.ProjectID, Cursor: []string{e.Path}})
		}
	}
	return out, nil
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

// wordAt is the word at a place of the search, empty when the search has fewer.
func wordAt(words []string, i int) string {
	if i < len(words) {
		return words[i]
	}
	return ""
}

// driven is a place in a list selected by facts: a Project and the path kept beside the fact that selected it.
type driven struct {
	ProjectID uuid.UUID
	Path      string
}

// driver says which index a list walks and what the other filters ask.
type driver struct {
	kind                    string
	who                     uuid.UUID
	product, owner          uuid.UUID
	tag                     string
	starred                 bool
	scheme                  uuid.UUID
	identifierValue         string
	definition              uuid.UUID
	fieldValue              string
	term1, term2, term3     string
	hasIdentifier, hasField bool
}

// driverOf settles which kind of fact the list walks (the kinds of the statement ListBy): stars, tags, identifiers, fields, then the Product and owner, in that order. No
// kind means the list is selected by nothing but the words, or by nothing.
func driverOf(ctx context.Context, q *inventorydb.Queries, org, who uuid.UUID, query ProjectQuery, words []string) (driver, error) {
	d := driver{who: who, product: query.Product, owner: query.Owner, tag: query.Tag, starred: query.Starred}
	d.term1, d.term2, d.term3 = wordAt(words, 0), wordAt(words, 1), wordAt(words, 2)
	if query.Identifier != nil {
		s, err := q.GetSchemeByKey(ctx, inventorydb.GetSchemeByKeyParams{OrgID: org, Key: query.Identifier.Scheme})
		if tenancy.IsNoRows(err) {
			return d, refuse(ErrInvalid, "there is no identifier scheme %q", query.Identifier.Scheme)
		}
		if err != nil {
			return d, err
		}
		d.hasIdentifier, d.scheme, d.identifierValue = true, s.ID, query.Identifier.Value
	}
	if query.FieldKey != "" || query.FieldValue != "" {
		if query.FieldKey == "" || query.FieldValue == "" {
			return d, refuse(ErrInvalid, "name the custom field and the value to find")
		}
		row, err := q.GetFieldDefinition(ctx, inventorydb.GetFieldDefinitionParams{OrgID: org, Level: LevelProject, Key: query.FieldKey})
		if tenancy.IsNoRows(err) {
			return d, refuse(ErrInvalid, "there is no custom field %q for Projects", query.FieldKey)
		}
		if err != nil {
			return d, err
		}
		if d.fieldValue, err = canonical(fieldOf(row), query.FieldValue); err != nil {
			return d, err
		}
		d.hasField, d.definition = true, row.ID
	}
	d.kind = d.pick()
	return d, nil
}

// pick names the kind of fact the list walks.
func (d driver) pick() string {
	switch {
	case d.starred:
		return "star"
	case d.tag != "":
		return "tag"
	case d.hasIdentifier:
		return "identifier"
	case d.hasField:
		return "field"
	case d.product != uuid.Nil || d.owner != uuid.Nil:
		return "facts"
	}
	return ""
}

// listByFacts walks the index of the kind the driver names, a page after the position, and asks the kernel for the Projects it found.
func (r *Records) listByFacts(ctx context.Context, u *work.Unit, q *inventorydb.Queries, org uuid.UUID, query ProjectQuery, d driver, state string) ([]ProjectRow, error) {
	found, err := runDriver(ctx, q, org, d, query)
	if err != nil {
		return nil, err
	}
	return r.rowsFor(ctx, u, found, state, func(e driven) []string { return []string{e.Path, e.ProjectID.String()} })
}

// rowsFor asks the kernel for the Projects of the places found, in the state asked for, and makes a row for each place, in order.
func (r *Records) rowsFor(ctx context.Context, u *work.Unit, found []driven, state string, cursor func(driven) []string) ([]ProjectRow, error) {
	ids := make([]uuid.UUID, 0, len(found))
	for _, e := range found {
		ids = append(ids, e.ProjectID)
	}
	ps, err := r.places.ListIn(ctx, u, projects.Filter{Restrict: true, Within: ids, State: state, Limit: len(ids)})
	if err != nil {
		return nil, err
	}
	views, err := view(ctx, u, ps)
	if err != nil {
		return nil, err
	}
	byID := map[uuid.UUID]*ProjectView{}
	for i := range views {
		byID[views[i].Project.ID] = &views[i]
	}
	out := make([]ProjectRow, 0, len(found))
	for _, e := range found {
		out = append(out, ProjectRow{ID: e.ProjectID, Cursor: cursor(e), View: byID[e.ProjectID]})
	}
	return out, nil
}

// search is a list selected by words alone: the places the words find, and the Projects whose paths start with the text, put in
// one order. Each is a range of an index, so the cost is the page.
func (r *Records) search(ctx context.Context, u *work.Unit, q *inventorydb.Queries, org uuid.UUID, query ProjectQuery, words []string, state string) ([]ProjectRow, error) {
	d := driver{term1: wordAt(words, 0), term2: wordAt(words, 1), term3: wordAt(words, 2)}
	found, err := runTerms(ctx, q, org, d, query)
	if err != nil {
		return nil, err
	}
	var byPrefix []projects.Project
	if len(words) == 1 && pathText.MatchString(words[0]) {
		if byPrefix, err = r.places.ListIn(ctx, u, projects.Filter{After: query.AfterPath, Limit: query.Limit, Prefix: words[0], State: state}); err != nil {
			return nil, err
		}
	}
	rows, err := r.rowsFor(ctx, u, found, state, func(e driven) []string { return []string{e.Path} })
	if err != nil {
		return nil, err
	}
	have := map[uuid.UUID]bool{}
	for _, row := range rows {
		have[row.ID] = true
	}
	more, err := rowsOf(ctx, u, slices.DeleteFunc(byPrefix, func(p projects.Project) bool { return have[p.ID] }), nil)
	if err != nil {
		return nil, err
	}
	rows = append(rows, more...)
	slices.SortFunc(rows, func(a, b ProjectRow) int {
		return cmp.Or(strings.Compare(a.Cursor[0], b.Cursor[0]), strings.Compare(a.ID.String(), b.ID.String()))
	})
	return rows[:min(len(rows), query.Limit)], nil
}

// runTerms walks the index of search words for the words of d, after the position of the query.
func runTerms(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, d driver, query ProjectQuery) ([]driven, error) {
	d.kind = "term"
	return runDriver(ctx, q, org, d, query)
}

// afterID is the id after which a page starts: the one of the cursor, or the last id when the cursor holds a path alone.
func afterID(query ProjectQuery) uuid.UUID {
	if query.AfterPath != "" && query.AfterID == uuid.Nil {
		return maxUUID()
	}
	return query.AfterID
}

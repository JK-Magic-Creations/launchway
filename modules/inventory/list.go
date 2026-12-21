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
	// Q is up to three words to find, each a whole word or its first two to twenty characters: a Project is found when it has every
	// word among the words of its path, its description, its support group, its tags and the name of its Product, or, for one word,
	// when its path starts with it. A word of one character or of more than forty, and a text with no letter or digit, are refused.
	Q string
	// AfterPath and AfterID are the position after which the page starts: the path of the last Project of the page before and, in a
	// list selected by facts or by words, its id; empty for the first page. Paths are compared by bytes everywhere.
	AfterPath string
	AfterID   uuid.UUID
	// Limit is the most rows returned. The caller asks for one more than a page, to know whether there is another.
	Limit int
}

// ProjectList is what a list returns: the rows, and where to resume when the walk stopped at its budget before the page was full.
type ProjectList struct {
	// Rows are the places of the page, in order; at most Limit.
	Rows []ProjectRow
	// Resume is the cursor after the last entry of the index the walk looked at, set when the walk looked at as many entries as its
	// budget allows and the page it found is still short: the list goes on after that entry, and the page may be empty. It is nil when
	// the page is full or the index ended.
	Resume []string
}

// ProjectRow is one place of a list: where it sorts, the cursor that continues after it, and the Project when the kernel still has one
// in the state asked for, read from the kernel with the path and the state it has now, not the copy the index sorted by. A row whose
// Project is gone, or in another state, is kept with no View so the page ends where the index ended; whoever shows the page skips it.
type ProjectRow struct {
	ID     uuid.UUID
	Cursor []string
	View   *ProjectView
}

// scanPerRow is how many entries of an index a walk may look at for each row asked for, when that is more than the Organization's
// setting (SettingMaxScan): the budget of a walk is the larger of the two.
const scanPerRow = 10

// scanBudget is the most entries of the index it walks that one call of a list looks at, whatever they match, so a list whose filters
// together select few or none costs this and no more: the Organization's setting, or ten for each row asked for when that is more.
func (r *Records) scanBudget(ctx context.Context, u *work.Unit, query ProjectQuery) (int, error) {
	most, err := r.settings.Int(ctx, u, SettingMaxScan)
	return max(int(most), scanPerRow*query.Limit), err
}

// listRowsMost is the most rows one call of the list returns: a page and the one more that tells there is another.
const listRowsMost = 5000

// readChunk is how many Projects one read of the kernel names: the page of a list is read from the kernel by id, in one read for any
// page the API serves.
const readChunk = 500

// ListProjects returns a page of the Projects of the unit's Organization in the order of their paths (by bytes), whatever the
// Organization holds: the kernel's index of paths for a list with no filter; the index of the kind of fact that selects the fewest
// Projects, in the order of the paths kept beside each fact, for a list selected by facts; and, for a search by itself, the index of
// the rarest word and the paths that start with the text, put in order together. A Project with no facts is listed all the same,
// under no Product. Every Project of the page is read from the kernel again, so the path and the state shown are the current ones
// and a Project that is gone is not shown; the order and the words come from the copies kept beside the facts, which can lag a
// rename (docs/architecture/inventory).
func (r *Records) ListProjects(ctx context.Context, u *work.Unit, query ProjectQuery) (ProjectList, error) {
	if query.Limit < 1 || query.Limit > listRowsMost {
		return ProjectList{}, refuse(ErrInvalid, "a page has 1 to %d rows", listRowsMost-1)
	}
	state, err := kernelState(query.State)
	if err != nil {
		return ProjectList{}, err
	}
	words, err := searchWords(query.Q)
	if err != nil {
		return ProjectList{}, err
	}
	who, query, err := r.whose(u, query)
	if err != nil {
		return ProjectList{}, err
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	d, err := driverOf(ctx, q, org, who, query, words)
	if err != nil {
		return ProjectList{}, err
	}
	if d.scan, err = r.scanBudget(ctx, u, query); err != nil {
		return ProjectList{}, err
	}
	switch {
	case d.kind == "" && len(d.words) == 0:
		rows, lerr := r.listByPath(ctx, u, query, state)
		return ProjectList{Rows: rows}, lerr
	case d.kind == "":
		return r.search(ctx, u, q, org, query, d, state)
	}
	return r.listByFacts(ctx, u, q, org, query, d, state)
}

// listByPath is the list with nothing to select by: the kernel's index of paths.
func (r *Records) listByPath(ctx context.Context, u *work.Unit, query ProjectQuery, state string) ([]ProjectRow, error) {
	ps, err := r.places.ListIn(ctx, u, projects.Filter{After: query.AfterPath, Limit: query.Limit, State: state})
	if err != nil {
		return nil, err
	}
	return rowsOf(ctx, u, ps)
}

// rowsOf makes the rows of Projects the kernel gave, with the facts of each. The kernel's paths are unique, so a path is a cursor.
func rowsOf(ctx context.Context, u *work.Unit, ps []projects.Project) ([]ProjectRow, error) {
	views, err := view(ctx, u, ps)
	if err != nil {
		return nil, err
	}
	out := make([]ProjectRow, 0, len(views))
	for i := range views {
		out = append(out, ProjectRow{ID: views[i].Project.ID, Cursor: []string{views[i].Project.Path}, View: &views[i]})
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

// cursorOf is the position after a place: its path and its id, so two Projects with one path (a copy that lags a rename) are told apart.
func cursorOf(e driven) []string { return []string{e.Path, e.ProjectID.String()} }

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
	words                   []string
	term1, term2, term3     string
	hasIdentifier, hasField bool
	// scan is the most entries of the index the walk looks at.
	scan int
}

// driverOf settles which index the list walks. A filter selects Projects through the index of its own kind (stars, identifiers,
// values of fields, the Product, the owner, tags, words); with two or more given, the one that selects the fewest is walked and the
// others are probed for each row it finds, so a rare Product with a common tag reads the rare Product's rows and not the tag's
// (selectivityBound). The words are put in order of rarity, the rarest first. No kind means the list is selected by nothing but the
// words, or by nothing.
func driverOf(ctx context.Context, q *inventorydb.Queries, org, who uuid.UUID, query ProjectQuery, words []string) (driver, error) {
	d := driver{who: who, product: query.Product, owner: query.Owner, tag: query.Tag, starred: query.Starred, words: words}
	d.setWords(words)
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
	return d, d.choose(ctx, q, org)
}

// setWords puts the words of a search where the statements read them.
func (d *driver) setWords(words []string) {
	d.words = words
	d.term1, d.term2, d.term3 = wordAt(words, 0), wordAt(words, 1), wordAt(words, 2)
}

// The kinds of index a list can walk, in the order that settles a tie.
const (
	kindStar       = "star"
	kindIdentifier = "identifier"
	kindField      = "field"
	kindProduct    = "product"
	kindOwner      = "owner"
	kindTag        = "tag"
	kindTerm       = "term"
)

// selectivityBound is how many entries of an index are counted to learn how many Projects a filter selects. A filter that selects
// more than this is "many", and among the many the order of the kinds settles which is walked: the cost of the choice is at most
// this many entries of each filter given, and nothing when only one is given.
const selectivityBound = 1000

// choose names the index to walk: the only filter given, or the one that selects the fewest Projects (counted up to
// selectivityBound), the order star, identifier, field, Product, owner, tag, word breaking a tie. It puts the rarest word first.
func (d *driver) choose(ctx context.Context, q *inventorydb.Queries, org uuid.UUID) error {
	type cand struct {
		kind string
		word int
	}
	var cands []cand
	for _, c := range []struct {
		kind string
		has  bool
	}{{kindStar, d.starred}, {kindIdentifier, d.hasIdentifier}, {kindField, d.hasField}, {kindProduct, d.product != uuid.Nil},
		{kindOwner, d.owner != uuid.Nil}, {kindTag, d.tag != ""}} {
		if c.has {
			cands = append(cands, cand{c.kind, 0})
		}
	}
	others := len(cands)
	for i := range d.words {
		cands = append(cands, cand{kindTerm, i})
	}
	switch len(cands) {
	case 0:
		return nil
	case 1:
		if others == 1 {
			d.kind = cands[0].kind
		}
		return nil
	}
	sizes, err := q.DriverSizes(ctx, inventorydb.DriverSizesParams{OrgID: org, Bound: selectivityBound,
		HasStar: d.starred, MemberID: d.who, HasIdentifier: d.hasIdentifier, SchemeID: d.scheme, IdentifierValue: d.identifierValue,
		HasField: d.hasField, DefinitionID: d.definition, FieldValue: d.fieldValue, HasProduct: d.product != uuid.Nil, ProductID: d.product,
		HasOwner: d.owner != uuid.Nil, OwnerID: d.owner, Tag: d.tag, Term1: d.term1, Term2: d.term2, Term3: d.term3})
	if err != nil {
		return err
	}
	size := map[cand]int64{}
	for _, c := range []struct {
		c cand
		n int64
	}{{cand{kindStar, 0}, sizes.Stars}, {cand{kindIdentifier, 0}, sizes.Identifiers}, {cand{kindField, 0}, sizes.Fields},
		{cand{kindProduct, 0}, sizes.Products}, {cand{kindOwner, 0}, sizes.Owners}, {cand{kindTag, 0}, sizes.Tags},
		{cand{kindTerm, 0}, sizes.Term1}, {cand{kindTerm, 1}, sizes.Term2}, {cand{kindTerm, 2}, sizes.Term3}} {
		size[c.c] = c.n
	}
	best := cands[0]
	for _, c := range cands[1:] {
		if size[c] < size[best] {
			best = c
		}
	}
	if best.kind == kindTerm {
		words := slices.Clone(d.words)
		words[0], words[best.word] = words[best.word], words[0]
		d.setWords(words)
		if others == 0 {
			return nil // a search by words alone is put together in search, from the rarest word
		}
	}
	d.kind = best.kind
	return nil
}

// listByFacts walks the index of the kind the driver names, a page after the position, and asks the kernel for the Projects it found.
func (r *Records) listByFacts(ctx context.Context, u *work.Unit, q *inventorydb.Queries, org uuid.UUID, query ProjectQuery, d driver, state string) (ProjectList, error) {
	walk, err := runDriver(ctx, q, org, d, query)
	if err != nil {
		return ProjectList{}, err
	}
	rows, err := r.rowsFor(ctx, u, walk.found, state)
	return ProjectList{Rows: rows, Resume: walk.resume}, err
}

// rowsFor asks the kernel for the Projects of the places found, as they are now and in the state asked for, in one read of at most
// readChunk ids at a time, and makes a row for each place, in the order of the index, once. A Project the kernel no longer has, or has
// in another state, makes a row with no View.
//
// SEAM(private-projects): when a Project can be private to some members, this read, the statement of the driver sizes (DriverSizes) and
// the prefix read of search are where the list must keep only what the person asking may see; the kernel read here is the one place a
// row is made, so the rule is held once, and the counts that choose the index must count the same Projects the page may show.
func (r *Records) rowsFor(ctx context.Context, u *work.Unit, found []driven, state string) ([]ProjectRow, error) {
	ids := make([]uuid.UUID, 0, len(found))
	for _, e := range found {
		ids = append(ids, e.ProjectID)
	}
	var ps []projects.Project
	for from := 0; from < len(ids); from += readChunk {
		chunk := ids[from:min(from+readChunk, len(ids))]
		got, err := r.places.ListIn(ctx, u, projects.Filter{Restrict: true, Within: chunk, State: state, Limit: len(chunk)})
		if err != nil {
			return nil, err
		}
		ps = append(ps, got...)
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
	seen := map[uuid.UUID]bool{}
	for _, e := range found {
		if !seen[e.ProjectID] {
			seen[e.ProjectID] = true
			out = append(out, ProjectRow{ID: e.ProjectID, Cursor: cursorOf(e), View: byID[e.ProjectID]})
		}
	}
	return out, nil
}

// search is a list selected by words alone: the places the rarest word finds (the others probed), and the Projects whose paths
// start with the text, put in one order by the bytes of the path and then the id. Each is a range of an index, so the cost is the page.
// When the walk of the word stopped at its budget, the page holds only what sorts at or before the last entry it looked at (the
// prefix read may have gone beyond), and resumes after that entry.
func (r *Records) search(ctx context.Context, u *work.Unit, q *inventorydb.Queries, org uuid.UUID, query ProjectQuery, d driver, state string) (ProjectList, error) {
	d.kind = kindTerm
	walk, err := runDriver(ctx, q, org, d, query)
	if err != nil {
		return ProjectList{}, err
	}
	var byPrefix []projects.Project // SEAM(private-projects): this kernel read of the paths that start with the text keeps only what the person may see
	if len(d.words) == 1 && pathText.MatchString(d.words[0]) {
		if byPrefix, err = r.places.ListIn(ctx, u, projects.Filter{After: query.AfterPath, Limit: query.Limit, Prefix: d.words[0], State: state}); err != nil {
			return ProjectList{}, err
		}
	}
	rows, err := r.rowsFor(ctx, u, walk.found, state)
	if err != nil {
		return ProjectList{}, err
	}
	have := map[uuid.UUID]bool{}
	for _, row := range rows {
		have[row.ID] = true
	}
	more, err := rowsOf(ctx, u, slices.DeleteFunc(byPrefix, func(p projects.Project) bool { return have[p.ID] }))
	if err != nil {
		return ProjectList{}, err
	}
	for i := range more {
		more[i].Cursor = append(more[i].Cursor, more[i].ID.String())
	}
	rows = append(rows, more...)
	if walk.resume != nil {
		rows = slices.DeleteFunc(rows, func(row ProjectRow) bool { return compareCursors(row.Cursor, walk.resume) > 0 })
	}
	slices.SortFunc(rows, func(a, b ProjectRow) int { return compareCursors(a.Cursor, b.Cursor) })
	if len(rows) >= query.Limit {
		return ProjectList{Rows: rows[:query.Limit]}, nil
	}
	return ProjectList{Rows: rows, Resume: walk.resume}, nil
}

// compareCursors orders two cursors of (path, id) by the bytes of the path and then the id.
func compareCursors(a, b []string) int {
	return cmp.Or(strings.Compare(a[0], b[0]), strings.Compare(a[1], b[1]))
}

// afterID is the id after which a page starts: the one of the cursor, or the last id when the cursor holds a path alone.
func afterID(query ProjectQuery) uuid.UUID {
	if query.AfterPath != "" && query.AfterID == uuid.Nil {
		return maxUUID()
	}
	return query.AfterID
}

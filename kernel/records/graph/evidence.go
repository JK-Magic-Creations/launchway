package graph

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

const (
	// ErrEvidenced means a direct write of a kind that holds by evidence, or evidence of a kind that does not.
	ErrEvidenced Err = "graph: the kind holds by evidence"
	// ErrStaleRun means a page of a run older than the newest the scope has seen: nothing is written.
	ErrStaleRun Err = "graph: an older run"
	// ErrOutOfOrder means a page that does not go on from where its run has come to, or whose items are not in order.
	ErrOutOfOrder Err = "graph: evidence out of order"
	// ErrScopeClosed means evidence of a scope that was dropped and not reopened.
	ErrScopeClosed Err = "graph: the scope is closed"
	// ErrScopeFull means a scope would hold more evidence than the setting MaxScopeRows allows, or more bytes of text than
	// MaxScopeBytes.
	ErrScopeFull Err = "graph: too much evidence in one scope"
	// ErrTooManyScopes means an Organization has the most open scopes it may (MaxScopes).
	ErrTooManyScopes Err = "graph: too many scopes"
)

// Limits of the names a scope and its evidence carry.
const (
	maxFileBytes    = 512
	maxCommitBytes  = 100
	maxFailureBytes = 500
)

// EvidenceScope is everything one source says about one thing: the manifests of a repository, say. Source is the writer's name, a
// dot and a name; About is the thing, a node of any kind, which need not hold.
type EvidenceScope struct {
	Source string
	About  Ref
}

// Evidence is one thing a source says, and where: a node (Node) or an edge (Edge, with Node left zero), seen in File (a path in what
// was looked at, empty when there is none). A node's properties belong to the evidence, not to the node, which is only its kind and
// key: two sources may say different things of one package. An edge has no properties.
type Evidence struct {
	Node  Ref
	Edge  *EdgeEnd
	File  string
	How   How
	Props map[string]any
}

// EvidenceCursor is where a run of a scope has come to. The zero value is its start.
type EvidenceCursor string

// EvidencePage is one page of what a source says about its scope. The pages of a run go through the whole scope in the order of
// SortEvidence: a page says that between After and its last item (to the end, when Last) the scope holds its items and nothing else.
type EvidencePage struct {
	Scope EvidenceScope
	// Run orders the runs of a scope: the number of the push looked at. A forced push and a new default branch are new pushes. A run
	// older than the newest the scope has seen is refused (ErrStaleRun); the same one may be said again.
	Run    int64
	Commit string
	// Total, on the first page of a run, is how many items the whole run has: a scope too large is refused before anything changes.
	Total int
	After EvidenceCursor
	Items []Evidence
	Last  bool
}

// EvidenceResult is what a page did: how many of its items were taken (the rest are said again from Next), where the run has come
// to, whether it is finished, and what changed in the graph.
type EvidenceResult struct {
	Taken int
	Next  EvidenceCursor
	Done  bool
	Graph Result
}

// EvidenceState says how much of a scope can be believed: what it holds is that of Commit (the last run that finished), with the
// parts a run under way (Updating) has already replaced. A run that failed says why, and changed nothing that the finished run had.
type EvidenceState struct {
	Commit   string
	Run      int64
	At       *time.Time
	Updating string
	Failed   string
	Failure  string
	Closed   bool
	Rows     int64
}

// evidenceRow is a piece of evidence as the table keeps it.
type evidenceRow struct {
	id                               uuid.UUID
	rank                             int16
	subject, fileID                  uuid.UUID
	file                             string
	kind, key                        string
	fromKind, fromKey, toKind, toKey string
	how                              string
	props                            []byte
	size                             int32
}

// sized is the row with the bytes of its text counted, which is what a scope's limit of bytes counts.
func (r evidenceRow) sized() evidenceRow {
	n := len(r.file) + len(r.kind) + len(r.key) + len(r.fromKind) + len(r.fromKey) + len(r.toKind) + len(r.toKey) + len(r.how) + len(r.props)
	r.size = int32(min(n, math.MaxInt32)) // every text of a row is bounded far below
	return r
}

func bytesOf(rows []evidenceRow) (n int64) {
	for _, r := range rows {
		n += int64(r.size)
	}
	return n
}

// position is the place of a row in a scope: nodes before edges, then by the ids of the thing and of the file.
type position struct {
	rank          int16
	subject, file uuid.UUID
}

func (r evidenceRow) pos() position { return position{r.rank, r.subject, r.fileID} }

func comparePositions(a, b position) int {
	return cmp.Or(cmp.Compare(a.rank, b.rank), bytes.Compare(a.subject[:], b.subject[:]), bytes.Compare(a.file[:], b.file[:]))
}

// scopeStart is before every row of a scope, scopeEnd after every one.
func scopeStart() position { return position{rank: -1} }

func scopeEnd() position { return position{rank: 2} }

func (p position) cursor() EvidenceCursor {
	return EvidenceCursor(fmt.Sprintf("%d/%s/%s", p.rank, p.subject, p.file))
}

func parseCursor(c EvidenceCursor) (position, error) {
	if c == "" {
		return scopeStart(), nil
	}
	rank, rest, ok := strings.Cut(string(c), "/")
	subjectText, fileText, ok2 := strings.Cut(rest, "/")
	subject, err := uuid.Parse(subjectText)
	file, ferr := uuid.Parse(fileText)
	if !ok || !ok2 || err != nil || ferr != nil || (rank != "0" && rank != "1") {
		return position{}, fmt.Errorf("%w: not a cursor", ErrOutOfOrder)
	}
	return position{rank: int16(rank[0] - '0'), subject: subject, file: file}, nil
}

// fileID orders the files of one thing, the same here and in the database whatever its collation.
func fileID(file string) uuid.UUID { return uuid.NewSHA1(namespace(), append([]byte{3}, file...)) }

// evidenceID is the id of the row of one thing a scope says at one file.
func evidenceID(scope uuid.UUID, r evidenceRow) uuid.UUID {
	// The subject differs for a node and an edge, so the rank need not be part of the name.
	name := append(append(append([]byte{4}, scope[:]...), r.subject[:]...), r.fileID[:]...)
	return uuid.NewSHA1(namespace(), name)
}

// edgeSubject is the id evidence of an edge is kept under.
func edgeSubject(org uuid.UUID, kind string, from, to uuid.UUID) uuid.UUID {
	name := append(append(append(append(append(org[:], 1), kind...), 0), from[:]...), to[:]...)
	return uuid.NewSHA1(namespace(), name)
}

func subjectOf(org uuid.UUID, e Evidence) (int16, uuid.UUID) {
	if e.Edge == nil {
		return 0, NodeID(org, e.Node.Kind, e.Node.Key)
	}
	return 1, edgeSubject(org, e.Edge.Kind, NodeID(org, e.Edge.From.Kind, e.Edge.From.Key), NodeID(org, e.Edge.To.Kind, e.Edge.To.Key))
}

// sortEvidence puts items in the order the pages of a run take them.
func sortEvidence(org uuid.UUID, items []Evidence) {
	at := func(e Evidence) position {
		rank, subject := subjectOf(org, e)
		return position{rank, subject, fileID(e.File)}
	}
	slices.SortStableFunc(items, func(a, b Evidence) int { return comparePositions(at(a), at(b)) })
}

// scopeID is the id of a scope: the same for the same writer, source and thing.
func scopeID(org uuid.UUID, writer string, s EvidenceScope) uuid.UUID {
	name := append(append([]byte{}, org[:]...), 2)
	for _, part := range []string{writer, s.Source, s.About.Kind, s.About.Key} {
		name = append(append(name, part...), 0)
	}
	return uuid.NewSHA1(namespace(), name)
}

// evidence is the work of one call on the evidence of a writer.
type evidence struct {
	g      *Graph
	q      *recordsdb.Queries
	org    uuid.UUID
	writer string
}

// checkScope says whether a writer may speak of a scope.
func (w evidence) checkScope(s EvidenceScope) error {
	name, ok := strings.CutPrefix(s.Source, w.writer+".")
	if !ok || !propName.MatchString(name) {
		return fmt.Errorf("%w: a source of %s is its name, a dot and a name", ErrBadWrite, w.writer)
	}
	if _, err := w.g.own(s.About.Kind, "", false); err != nil {
		return err
	}
	return w.g.key(s.About)
}

// row checks one item against the catalog and turns it into a row.
func (w evidence) row(e Evidence) (evidenceRow, error) {
	r := evidenceRow{file: e.File, fileID: fileID(e.File), how: string(e.How), props: []byte("{}")}
	if len(e.File) > maxFileBytes || !plainText(e.File) {
		return r, fmt.Errorf("%w: the file of evidence is text of at most %d bytes with no control character or direction mark", ErrBadWrite, maxFileBytes)
	}
	if err := how(e.How); err != nil {
		return r, err
	}
	r.rank, r.subject = subjectOf(w.org, e)
	if e.Edge == nil {
		d, err := w.g.own(e.Node.Kind, w.writer, true)
		if err != nil {
			return r, err
		}
		if !d.kind.Evidenced {
			return r, fmt.Errorf("%w: kind of node %s is written directly", ErrEvidenced, e.Node.Kind)
		}
		if err = w.g.key(e.Node); err != nil {
			return r, err
		}
		r.kind, r.key = e.Node.Kind, e.Node.Key
		r.props, err = w.g.props(e.Node.Kind, d.kind.Props, e.Props)
		return r, err
	}
	d, err := w.g.ownEdge(e.Edge.Kind, w.writer)
	if err != nil {
		return r, err
	}
	if !d.kind.Evidenced || len(e.Props) > 0 || e.Node != (Ref{}) {
		return r, fmt.Errorf("%w: evidence of an edge is of an evidenced kind %s and nothing else", ErrEvidenced, e.Edge.Kind)
	}
	if _, _, err = w.g.ends(d, e.Edge.From, e.Edge.To, w.org); err != nil {
		return r, err
	}
	r.kind, r.fromKind, r.fromKey, r.toKind, r.toKey = e.Edge.Kind, e.Edge.From.Kind, e.Edge.From.Key, e.Edge.To.Kind, e.Edge.To.Key
	return r, nil
}

// rows checks the items of a page: in order, after where the page starts, each once.
func (w evidence) rows(scope uuid.UUID, items []Evidence, after position) ([]evidenceRow, error) {
	if len(items) > w.g.set.MaxBatch {
		return nil, fmt.Errorf("%w: %d items, at most %d", ErrTooLarge, len(items), w.g.set.MaxBatch)
	}
	out := make([]evidenceRow, 0, len(items))
	last := after
	for _, e := range items {
		r, err := w.row(e)
		if err != nil {
			return nil, err
		}
		if comparePositions(r.pos(), last) <= 0 {
			return nil, fmt.Errorf("%w: items go up, each once, from where the page starts (SortEvidence)", ErrOutOfOrder)
		}
		last, r.id = r.pos(), evidenceID(scope, r)
		out = append(out, r.sized())
	}
	return out, nil
}

// lockScope makes the row of a scope when it has none, and locks it. It limits nothing: a failure and a drop are always
// recorded, and the limit is asked by what gives a scope something to hold (withinTheMostScopes). Another transaction may
// forget an empty row between the two statements, so a row not found is made and locked once more.
func (w evidence) lockScope(ctx context.Context, s EvidenceScope) (id uuid.UUID, row recordsdb.LockScopeRow, err error) {
	id = scopeID(w.org, w.writer, s)
	for try := 0; ; try++ {
		n, err := w.q.OpenScope(ctx, recordsdb.OpenScopeParams{OrgID: w.org, ID: id, Writer: w.writer, Source: s.Source, AboutKindName: s.About.Kind, AboutKey: s.About.Key, AboutID: NodeID(w.org, s.About.Kind, s.About.Key)})
		if err == nil && n > 0 {
			err = w.forgetEmptyScopes(ctx)
		}
		if err != nil {
			return id, row, err
		}
		row, err = w.q.LockScope(ctx, recordsdb.LockScopeParams{OrgID: w.org, ID: id})
		if try > 0 || !tenancy.IsNoRows(err) {
			return id, row, err
		}
	}
}

// forgotten is how many empty scopes, at most, a new scope looks at to remove.
const forgotten = 10

// forgetEmptyScopes removes rows of scopes that hold nothing, dropped or said empty, whose node has been gone for
// KeepClosedScopes, a few each time a scope is made, so the rows of what no longer is do not gather. One whose node still holds
// is put at the back of the line.
func (w evidence) forgetEmptyScopes(ctx context.Context) error {
	return w.q.ForgetEmptyScopes(ctx, recordsdb.ForgetEmptyScopesParams{OrgID: w.org, KeepSeconds: w.g.set.KeepClosedScopes.Seconds(), Most: forgotten})
}

// withinTheMostScopes refuses a scope past the most an Organization has that said something; the error undoes it with its transaction.
// Writers that open scopes at once may each count before the other's is there, so the limit can be passed by as many as they are.
func (w evidence) withinTheMostScopes(ctx context.Context) error {
	bound, err := int32Of(w.g.set.MaxScopes + 1)
	if err != nil {
		return err
	}
	n, err := w.q.CountScopes(ctx, recordsdb.CountScopesParams{OrgID: w.org, Bound: bound})
	if err == nil && n > int64(w.g.set.MaxScopes) {
		err = fmt.Errorf("%w: this Organization has the most it may, %d: drop one first", ErrTooManyScopes, w.g.set.MaxScopes)
	}
	return err
}

// finishPage keeps the scope as a page left it. A scope that says something for the first time is held to the most an
// Organization has. The node the scope is about is held against its removal when the scope held no evidence before the page (a
// first page, or one after it was said empty), so that a removal beside it waits and then sees the scope. The node is locked last:
// everywhere the order is the scope, the subjects, the nodes, so pages about one node do not lock each other out.
func (w evidence) finishPage(ctx context.Context, id uuid.UUID, row recordsdb.LockScopeRow, about Ref, done, neverSaid, heldNothing bool) error {
	if err := w.save(ctx, id, row, done); err != nil {
		return err
	}
	if neverSaid {
		if err := w.withinTheMostScopes(ctx); err != nil {
			return err
		}
	}
	if !heldNothing {
		return nil
	}
	_, err := missingNodes(ctx, w.q, w.org, []uuid.UUID{NodeID(w.org, about.Kind, about.Key)})
	return err
}

// saidSomething says whether a scope counts toward the most an Organization has: one a run has begun in or finished, or that
// holds evidence. A scope that only failed, or was dropped, does not.
func saidSomething(row recordsdb.LockScopeRow) bool {
	return row.IsRunning || row.DoneNumber > 0 || row.RowCount > 0
}

// within refuses a scope that holds more rows or bytes of text than it may: twice the most while a run goes on, since it holds
// what the run has said beside what it has not yet replaced, and the most once the run is finished.
func (g *Graph) within(rows, size int64, finished bool) error {
	times := int64(2)
	if finished {
		times = 1
	}
	switch {
	case rows > times*int64(g.set.MaxScopeRows):
		return fmt.Errorf("%w: more than %d pieces of evidence", ErrScopeFull, g.set.MaxScopeRows)
	case size > times*g.set.MaxScopeBytes:
		return fmt.Errorf("%w: more than %d bytes of text in its evidence", ErrScopeFull, g.set.MaxScopeBytes)
	}
	return nil
}

func (w evidence) save(ctx context.Context, id uuid.UUID, r recordsdb.LockScopeRow, finished bool) error {
	return w.q.SaveScope(ctx, recordsdb.SaveScopeParams{OrgID: w.org, ID: id, RunNumber: r.RunNumber, RunCommit: r.RunCommit, CursorRank: r.CursorRank, CursorSubject: r.CursorSubject,
		CursorFileID: r.CursorFileID, IsRunning: r.IsRunning, IsClosed: r.IsClosed, RowCount: r.RowCount, ByteCount: r.ByteCount, DoneNumber: r.DoneNumber, DoneCommit: r.DoneCommit, IsDoneNow: finished,
		FailedCommit: r.FailedCommit, Failure: r.Failure})
}

// begin holds a page to the order of the runs of its scope and starts its run when it is a new one.
func begin(row *recordsdb.LockScopeRow, p EvidencePage, after position) error {
	switch {
	case row.IsClosed:
		return ErrScopeClosed
	case p.Run < row.RunNumber || (p.Run == row.RunNumber && p.Commit != row.RunCommit):
		return fmt.Errorf("%w: the scope has seen run %d", ErrStaleRun, row.RunNumber)
	case p.Run > row.RunNumber || after == scopeStart():
		if after != scopeStart() {
			return fmt.Errorf("%w: a run starts at its start", ErrOutOfOrder)
		}
		row.RunNumber, row.RunCommit, row.IsRunning = p.Run, p.Commit, true
		row.CursorRank, row.CursorSubject, row.CursorFileID = scopeStart().rank, uuid.Nil, uuid.Nil
	case comparePositions(after, position{row.CursorRank, row.CursorSubject, row.CursorFileID}) > 0:
		return fmt.Errorf("%w: the run has not come that far", ErrOutOfOrder)
	}
	return nil
}

// held reads the evidence of a scope after a position and through another: at most MaxBatch rows, and whether there are more.
func (w evidence) held(ctx context.Context, id uuid.UUID, after, through position) (out []evidenceRow, more bool, err error) {
	most, err := int32Of(w.g.set.MaxBatch + 1)
	if err != nil {
		return nil, false, err
	}
	got, err := w.q.ListEvidenceRange(ctx, recordsdb.ListEvidenceRangeParams{OrgID: w.org, ScopeID: id, AfterRank: after.rank, AfterSubject: after.subject, AfterFile: after.file,
		ThroughRank: through.rank, ThroughSubject: through.subject, ThroughFile: through.file, Most: most})
	if err != nil {
		return nil, false, err
	}
	if len(got) > w.g.set.MaxBatch {
		got, more = got[:w.g.set.MaxBatch], true
	}
	for _, g := range got {
		out = append(out, evidenceRow{id: g.ID, rank: g.Rank, subject: g.SubjectID, fileID: g.FileID, file: g.File, kind: g.KindName, key: g.Key,
			fromKind: g.FromKindName, fromKey: g.FromKey, toKind: g.ToKindName, toKey: g.ToKey, how: g.How, props: []byte(g.Props), size: g.Size})
	}
	return out, more, nil
}

// difference splits what a range holds and what it is to hold into the rows to add, to keep (and change where they differ) and to
// take away. Both are in order.
func difference(held, said []evidenceRow) (added, kept, gone []evidenceRow) {
	i, j := 0, 0
	for i < len(held) && j < len(said) {
		switch c := comparePositions(held[i].pos(), said[j].pos()); {
		case c < 0:
			gone = append(gone, held[i])
			i++
		case c > 0:
			added = append(added, said[j])
			j++
		default:
			kept = append(kept, said[j])
			i, j = i+1, j+1
		}
	}
	return append(added, said[j:]...), kept, append(gone, held[i:]...)
}

// ends requires the scope to say the ends of the edges of a page that hold by evidence, so an edge never outlives the evidence of
// its ends. It looks after the page's changes: nodes go before edges in a run, so what the scope says of them is then final.
func (w evidence) ends(ctx context.Context, id uuid.UUID, said []evidenceRow) error {
	need := map[uuid.UUID]Ref{}
	for _, r := range said {
		if r.rank != 1 {
			continue
		}
		for _, end := range []Ref{{r.fromKind, r.fromKey}, {r.toKind, r.toKey}} {
			if d, ok := w.g.reg.node(end.Kind); ok && d.kind.Evidenced {
				need[NodeID(w.org, end.Kind, end.Key)] = end
			}
		}
	}
	if len(need) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(need))
	for n := range need {
		ids = append(ids, n)
	}
	says, err := w.q.ScopeSaysNodes(ctx, recordsdb.ScopeSaysNodesParams{OrgID: w.org, ScopeID: id, SubjectIds: ids})
	if err != nil {
		return err
	}
	for _, n := range says {
		delete(need, n)
	}
	for _, end := range need {
		return fmt.Errorf("%w: a scope that says an edge says its ends first: %s %q", ErrNoNode, end.Kind, end.Key)
	}
	return nil
}

// apply changes the evidence of a scope and, for each node and edge whose first evidence this is or whose last goes, the graph.
func (w evidence) apply(ctx context.Context, u *work.Unit, id uuid.UUID, added, kept, gone []evidenceRow) (Result, error) {
	if err := w.remove(ctx, gone); err != nil {
		return Result{}, err
	}
	if err := w.change(ctx, kept); err != nil {
		return Result{}, err
	}
	if err := w.add(ctx, id, added); err != nil {
		return Result{}, err
	}
	return w.count(ctx, u, added, gone)
}

func (w evidence) remove(ctx context.Context, rows []evidenceRow) error {
	if len(rows) == 0 {
		return nil
	}
	a := recordsdb.DeleteEvidenceParams{OrgID: w.org}
	for _, r := range rows {
		a.Ids = append(a.Ids, r.id)
	}
	_, err := w.q.DeleteEvidence(ctx, a)
	return err
}

func (w evidence) change(ctx context.Context, rows []evidenceRow) error {
	if len(rows) == 0 {
		return nil
	}
	a := recordsdb.UpdateEvidenceParams{OrgID: w.org}
	for _, r := range rows {
		a.Ids, a.Hows, a.Props, a.Sizes = append(a.Ids, r.id), append(a.Hows, r.how), append(a.Props, r.props), append(a.Sizes, r.size)
	}
	_, err := w.q.UpdateEvidence(ctx, a)
	return err
}

func (w evidence) add(ctx context.Context, scope uuid.UUID, rows []evidenceRow) error {
	if len(rows) == 0 {
		return nil
	}
	a := recordsdb.InsertEvidenceParams{OrgID: w.org, ScopeID: scope}
	for _, r := range rows {
		a.Ids, a.Ranks, a.SubjectIds = append(a.Ids, r.id), append(a.Ranks, r.rank), append(a.SubjectIds, r.subject)
		a.FileIds, a.Files, a.Kinds, a.Keys = append(a.FileIds, r.fileID), append(a.Files, r.file), append(a.Kinds, r.kind), append(a.Keys, r.key)
		a.FromKinds, a.FromKeys, a.ToKinds, a.ToKeys = append(a.FromKinds, r.fromKind), append(a.FromKeys, r.fromKey), append(a.ToKinds, r.toKind), append(a.ToKeys, r.toKey)
		a.Hows, a.Props, a.Sizes = append(a.Hows, r.how), append(a.Props, r.props), append(a.Sizes, r.size)
	}
	_, err := w.q.InsertEvidence(ctx, a)
	return err
}

// tally is what a page does to the counts of the things its rows say.
type tally struct {
	ids    []uuid.UUID // of the things whose count changes, in order
	deltas []int64
	delta  map[uuid.UUID]int64
	row    map[uuid.UUID]evidenceRow // a row that says each thing
}

func tallyOf(added, gone []evidenceRow) tally {
	t := tally{delta: map[uuid.UUID]int64{}, row: map[uuid.UUID]evidenceRow{}}
	for _, r := range added {
		t.delta[r.subject]++
		t.row[r.subject] = r
	}
	for _, r := range gone {
		t.delta[r.subject]--
		t.row[r.subject] = r
	}
	for id, d := range t.delta {
		if d != 0 {
			t.ids = append(t.ids, id)
		}
	}
	slices.SortFunc(t.ids, func(x, y uuid.UUID) int { return bytes.Compare(x[:], y[:]) })
	for _, id := range t.ids {
		t.deltas = append(t.deltas, t.delta[id])
	}
	return t
}

// graphChange is what counts that came and went mean for the graph: what begins, the edges that end and the nodes that end.
type graphChange struct {
	come, went Batch
	nodes      []uuid.UUID
}

// of adds a thing whose count is now holds to what changes in the graph, if it began or ended.
func (c *graphChange) of(t tally, id uuid.UUID, holds int64, gone bool) {
	r := t.row[id]
	from, to := Ref{r.fromKind, r.fromKey}, Ref{r.toKind, r.toKey}
	switch began := holds > 0 && holds == t.delta[id]; {
	case began && r.rank == 0:
		c.come.Nodes = append(c.come.Nodes, Node{Ref: Ref{r.kind, r.key}, How: Rule})
	case began:
		c.come.Edges = append(c.come.Edges, Edge{Kind: r.kind, From: from, To: to, How: Rule})
	case gone && r.rank == 0:
		c.nodes = append(c.nodes, id)
	case gone:
		c.went.Ends = append(c.went.Ends, EdgeEnd{Kind: r.kind, From: from, To: to})
	}
}

// count moves the counts of the things whose evidence grew or shrank, and writes the graph for those that came or went.
func (w evidence) count(ctx context.Context, u *work.Unit, added, gone []evidenceRow) (Result, error) {
	t := tallyOf(added, gone)
	if len(t.ids) == 0 {
		return Result{}, nil
	}
	if _, err := w.q.LockSubjects(ctx, recordsdb.LockSubjectsParams{OrgID: w.org, SubjectIds: t.ids}); err != nil {
		return Result{}, err
	}
	now, err := w.q.AddSubjects(ctx, recordsdb.AddSubjectsParams{OrgID: w.org, SubjectIds: t.ids, Deltas: t.deltas})
	if err != nil {
		return Result{}, err
	}
	var c graphChange
	for _, n := range now {
		c.of(t, n.SubjectID, n.Holds, n.IsGone)
	}
	if _, err = w.q.DropSubjects(ctx, recordsdb.DropSubjectsParams{OrgID: w.org, SubjectIds: t.ids}); err != nil {
		return Result{}, err
	}
	return w.record(ctx, u, c)
}

// record writes what began and ended to the graph.
func (w evidence) record(ctx context.Context, u *work.Unit, c graphChange) (Result, error) {
	var total Result
	for _, b := range []Batch{c.come, c.went} {
		res, err := w.g.write(ctx, u.Tx(), w.org, w.writer, u.Call(), b)
		if err != nil {
			return Result{}, err
		}
		total = total.plus(res)
	}
	if len(c.nodes) == 0 {
		return total, nil
	}
	return total, endNodes(ctx, w.q, w.org, w.writer, u.Call(), c.nodes, &total)
}

func (r Result) plus(o Result) Result {
	return Result{NodesBegun: r.NodesBegun + o.NodesBegun, NodesEnded: r.NodesEnded + o.NodesEnded, NodesChanged: r.NodesChanged + o.NodesChanged,
		EdgesBegun: r.EdgesBegun + o.EdgesBegun, EdgesEnded: r.EdgesEnded + o.EdgesEnded, EdgesChanged: r.EdgesChanged + o.EdgesChanged,
		EdgesAtLimit: r.EdgesAtLimit + o.EdgesAtLimit}
}

// writing begins a call that changes evidence in the unit's transaction.
func (u *Units) writing(unit *work.Unit, s EvidenceScope) (evidence, error) {
	g, err := u.begin(unit)
	if err != nil {
		return evidence{}, err
	}
	if unit.ReadOnly() {
		return evidence{}, ErrReadOnly
	}
	w := evidence{g: g, q: recordsdb.New(unit.Tx()), org: unit.Organization(), writer: unit.Module()}
	return w, w.checkScope(s)
}

// SortEvidence puts items in the order in which the pages of a run say them.
func (u *Units) SortEvidence(unit *work.Unit, items []Evidence) error {
	if _, err := u.begin(unit); err != nil {
		return err
	}
	sortEvidence(unit.Organization(), items)
	return nil
}

// SayIn takes one page of what a source says about its scope: it replaces what the scope held in the page's range with the page's
// items. A node or an edge begins with its first evidence of any scope and ends with its last. A page of at most MaxBatch items,
// that finds more than MaxBatch of the scope's rows in its range, takes the part of the range it can (Taken items of it) and
// answers where to go on. An unchanged page writes no evidence and no span. Saying a page again changes nothing. Cost: the rows
// of the page's range, and one probe for each node and edge that comes or goes and for each end of its edges that holds by evidence.
func (u *Units) SayIn(ctx context.Context, unit *work.Unit, p EvidencePage) (EvidenceResult, error) {
	w, err := u.writing(unit, p.Scope)
	if err != nil {
		return EvidenceResult{}, err
	}
	after, err := parseCursor(p.After)
	if err != nil {
		return EvidenceResult{}, err
	}
	if err = w.g.page(p); err != nil {
		return EvidenceResult{}, err
	}
	said, err := w.rows(scopeID(w.org, w.writer, p.Scope), p.Items, after)
	if err != nil {
		return EvidenceResult{}, err
	}
	id, row, err := w.lockScope(ctx, p.Scope)
	if err != nil {
		return EvidenceResult{}, err
	}
	neverSaid, heldNothing := !saidSomething(row), row.RowCount == 0
	if err = begin(&row, p, after); err != nil {
		return EvidenceResult{}, err
	}
	out, through, grew, err := w.replace(ctx, unit, id, after, said, p.Last)
	if err != nil {
		return EvidenceResult{}, err
	}
	row.RowCount, row.ByteCount = row.RowCount+grew.rows, row.ByteCount+grew.bytes
	// Whatever a source says its total is; the error undoes the page.
	if err = w.g.within(row.RowCount, row.ByteCount, out.Done); err != nil {
		return EvidenceResult{}, err
	}
	if comparePositions(through, position{row.CursorRank, row.CursorSubject, row.CursorFileID}) > 0 { // a page said again does not take the run back
		row.CursorRank, row.CursorSubject, row.CursorFileID = through.rank, through.subject, through.file
	}
	if out.Done {
		row.IsRunning, row.DoneNumber, row.DoneCommit, row.FailedCommit, row.Failure = false, p.Run, p.Commit, "", ""
	}
	return out, w.finishPage(ctx, id, row, p.Scope.About, out.Done, neverSaid, heldNothing)
}

// aRun says whether a number and a commit name a run.
func aRun(run int64, commit string) bool {
	return run >= 1 && commit != "" && len(commit) <= maxCommitBytes && plainText(commit)
}

// page holds a page to the bounds that need no look at its scope.
func (g *Graph) page(p EvidencePage) error {
	switch {
	case !aRun(p.Run, p.Commit):
		return fmt.Errorf("%w: a run has a number from one and a commit", ErrBadWrite)
	case p.After == "" && p.Total < len(p.Items):
		return fmt.Errorf("%w: the first page of a run says how many items the run has", ErrBadWrite)
	case p.Total > g.set.MaxScopeRows:
		return fmt.Errorf("%w: %d items, at most %d", ErrScopeFull, p.Total, g.set.MaxScopeRows)
	}
	return nil
}

// growth is by how much a page made a scope grow.
type growth struct{ rows, bytes int64 }

// replace puts the rows said in the place of what the scope holds after a position, through the last of them (to the end of the
// scope, when last): as far as MaxBatch held rows reach. It answers what the page did, how far it came and by how many rows the
// scope grew.
func (w evidence) replace(ctx context.Context, u *work.Unit, id uuid.UUID, after position, said []evidenceRow, last bool) (out EvidenceResult, through position, grew growth, err error) {
	through = after
	switch {
	case last:
		through = scopeEnd()
	case len(said) > 0:
		through = said[len(said)-1].pos()
	}
	held, more, err := w.held(ctx, id, after, through)
	if err != nil {
		return out, through, grew, err
	}
	if more {
		through = held[len(held)-1].pos()
		taken, found := slices.BinarySearchFunc(said, through, func(r evidenceRow, t position) int { return comparePositions(r.pos(), t) })
		if found {
			taken++
		}
		said = said[:taken]
	}
	added, kept, gone := difference(held, said)
	out = EvidenceResult{Taken: len(said), Done: last && !more}
	if !out.Done {
		out.Next = through.cursor()
	}
	if out.Graph, err = w.apply(ctx, u, id, added, kept, gone); err != nil {
		return out, through, grew, err
	}
	grew = growth{rows: int64(len(added)) - int64(len(gone)), bytes: bytesOf(said) - bytesOf(held)}
	return out, through, grew, w.ends(ctx, id, said) // an error undoes the page with its transaction
}

// FailIn records that a run could not be said, and why: what the scope holds is left as it is. A scope is refused for its size, and
// a source cuts a scan, before the first page, so what it holds is then that of the last finished run; a run that failed after it
// began to replace shows both (Updating and Failed) until a run finishes. A reason is cut to its first bytes.
func (u *Units) FailIn(ctx context.Context, unit *work.Unit, s EvidenceScope, run int64, commit, reason string) error {
	w, err := u.writing(unit, s)
	if err != nil {
		return err
	}
	if !aRun(run, commit) {
		return fmt.Errorf("%w: a run has a number from one and a commit", ErrBadWrite)
	}
	id, row, err := w.lockScope(ctx, s)
	switch {
	case err != nil:
		return err
	case row.IsClosed:
		return ErrScopeClosed
	case run < row.RunNumber || (run == row.RunNumber && commit != row.RunCommit):
		return fmt.Errorf("%w: the scope has seen run %d", ErrStaleRun, row.RunNumber)
	}
	reason = madePlain(reason, maxFailureBytes)
	if run > row.RunNumber { // the older run's pages are stale from here on
		row.CursorRank, row.CursorSubject, row.CursorFileID = scopeStart().rank, uuid.Nil, uuid.Nil
	}
	row.RunNumber, row.RunCommit, row.FailedCommit, row.Failure = run, commit, commit, reason
	return w.save(ctx, id, row, false)
}

// DropIn ends everything a scope said, a page at a time (more says to call again), and closes it: no page is taken until ReopenIn.
// It is for a source turned off, a repository deleted or put in the trash, and one moved away.
func (u *Units) DropIn(ctx context.Context, unit *work.Unit, s EvidenceScope) (changed Result, more bool, err error) {
	w, err := u.writing(unit, s)
	if err != nil {
		return Result{}, false, err
	}
	id, row, err := w.lockScope(ctx, s)
	if err != nil {
		return Result{}, false, err
	}
	// Edges first, then nodes: the graph never holds an edge to a node that this drop has ended.
	edges := position{rank: 1}
	held, more, err := w.held(ctx, id, edges, scopeEnd())
	switch {
	case err != nil:
	case len(held) > 0:
		more = true // the nodes are still to go
	default:
		held, more, err = w.held(ctx, id, scopeStart(), edges)
	}
	if err != nil {
		return Result{}, false, err
	}
	if changed, err = w.apply(ctx, unit, id, nil, nil, held); err != nil {
		return Result{}, false, err
	}
	row.IsClosed, row.IsRunning, row.RowCount, row.ByteCount = true, false, row.RowCount-int64(len(held)), row.ByteCount-bytesOf(held)
	row.CursorRank, row.CursorSubject, row.CursorFileID = scopeStart().rank, uuid.Nil, uuid.Nil
	if !more {
		row.DoneCommit, row.DoneNumber = "", 0
	}
	return changed, more, w.save(ctx, id, row, false)
}

// ReopenIn lets a dropped scope be said again, from a run no older than the newest it has seen.
func (u *Units) ReopenIn(ctx context.Context, unit *work.Unit, s EvidenceScope) error {
	w, err := u.writing(unit, s)
	if err != nil {
		return err
	}
	id, row, err := w.lockScope(ctx, s)
	if err != nil {
		return err
	}
	opens := row.IsClosed && saidSomething(row) // a drop under way left evidence: it counts again
	row.IsClosed = false
	if err = w.save(ctx, id, row, false); err != nil || !opens {
		return err
	}
	return w.withinTheMostScopes(ctx)
}

// EvidenceIn says how far a scope can be believed. A scope never said answers the zero state.
func (u *Units) EvidenceIn(ctx context.Context, unit *work.Unit, s EvidenceScope) (EvidenceState, error) {
	g, err := u.begin(unit)
	if err != nil {
		return EvidenceState{}, err
	}
	w := evidence{g: g, q: recordsdb.New(unit.Tx()), org: unit.Organization(), writer: unit.Module()}
	if err = w.checkScope(s); err != nil {
		return EvidenceState{}, err
	}
	row, err := w.q.ReadScope(ctx, recordsdb.ReadScopeParams{OrgID: w.org, ID: scopeID(w.org, w.writer, s)})
	switch {
	case tenancy.IsNoRows(err):
		return EvidenceState{}, nil
	case err != nil:
		return EvidenceState{}, err
	}
	out := EvidenceState{Commit: row.DoneCommit, Run: row.DoneNumber, At: row.DoneAt, Failed: row.FailedCommit, Failure: row.Failure, Closed: row.IsClosed, Rows: row.RowCount}
	if row.IsRunning {
		out.Updating = row.RunCommit
	}
	return out, nil
}

// ScopesIn lists the scopes of one of the module's sources, after a cursor (empty is the start), at most MaxPage: what is dropped
// when a source is turned off.
func (u *Units) ScopesIn(ctx context.Context, unit *work.Unit, source, after string) (scopes []EvidenceScope, next string, err error) {
	g, err := u.begin(unit)
	if err != nil {
		return nil, "", err
	}
	id := uuid.Nil
	if after != "" {
		if id, err = uuid.Parse(after); err != nil {
			return nil, "", fmt.Errorf("%w: not a cursor", ErrOutOfOrder)
		}
	}
	most, err := int32Of(g.set.MaxPage)
	if err != nil {
		return nil, "", err
	}
	rows, err := recordsdb.New(unit.Tx()).ListScopesOfSource(ctx, recordsdb.ListScopesOfSourceParams{OrgID: unit.Organization(), Writer: unit.Module(), Source: source, AfterID: id, PageSize: most})
	if err != nil {
		return nil, "", err
	}
	for _, r := range rows {
		scopes = append(scopes, EvidenceScope{Source: source, About: Ref{r.AboutKindName, r.AboutKey}})
	}
	if len(rows) == int(most) {
		next = rows[len(rows)-1].ID.String()
	}
	return scopes, next, nil
}

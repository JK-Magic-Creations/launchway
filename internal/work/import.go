package work

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// archiveHost is what the database gives the archive's statements: the Git hosting rows, which are in internal/store
// and act for an Organization, and the Organization of a context (the engine's Database does).
type archiveHost interface {
	ForgeRows() *store.Forge
	ScopeOf(ctx context.Context) store.Scope
}

// archiveRows are the imported issues and comments of the Organization the context is for.
func (s *Store) archiveRows(ctx context.Context) (*store.Forge, store.Scope, error) {
	h, ok := s.db.(archiveHost)
	if !ok {
		return nil, store.Scope{}, fmt.Errorf("the archive of imported issues is not reachable from this database")
	}
	return h.ForgeRows(), h.ScopeOf(ctx), nil
}

// MaxImportItems is the most items of one scope an import looks at when it links commits to them.
const MaxImportItems = 100000

// ImportReport says what an import did, or with Preview what it would do.
type ImportReport struct {
	Preview   bool     `json:"preview"`
	Created   int      `json:"created"`
	Existing  int      `json:"existing"` // already there from an earlier run: left alone
	Updated   int      `json:"updated"`
	Comments  int      `json:"comments"`
	Links     int      `json:"links"`
	Conflicts []string `json:"conflicts,omitempty"` // numbers or keys that could not be taken
	Warnings  []string `json:"warnings,omitempty"`
}

// bulkImport is how many created items make an import large enough to need the planner's statistics refreshed at once.
const bulkImport = 1000

// analyzeAfterBulk refreshes the statistics of the work tables after a large import: until autovacuum gets to them a
// filtered list over the new rows may take minutes (the plan joins two index scans row by row). It is best effort.
func (s *Store) analyzeAfterBulk(ctx context.Context, rep *ImportReport) {
	if rep.Preview || rep.Created < bulkImport {
		return
	}
	if err := s.env.WorkOf(s.baseOf(ctx)).AnalyzeItems(); err != nil {
		rep.Warnings = append(rep.Warnings, "the planner's statistics were not refreshed after the import: "+err.Error())
	}
}

func archiveKey(repoID string, n int) string { return fmt.Sprintf("archive:%s#%d", repoID, n) }

// PromoteArchive turns the read-only archive of a repository's imported issues
// into live items of the project: the numbers stay, authors stay as text,
// dates, comments, labels and state are kept, and pull requests the archive
// recorded link to the issues they named. Running it again changes nothing.
// With preview it only counts.
func (s *Store) PromoteArchive(ctx context.Context, c Caller, sc Scope, repoID, repoPath string, preview bool) (*ImportReport, error) {
	if sc.Kind != ScopeProject {
		return nil, invalid("an archive is promoted into a project")
	}
	if !c.canWrite(sc) || (!c.isMaintainer(sc) && c.Kind != KindSystem) {
		return nil, forbidden("only a maintainer promotes an archive into %s", sc)
	}
	rep := &ImportReport{Preview: preview}
	all, err := s.archivedIssues(ctx, repoID)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, notFound("this project has no imported issues to promote")
	}
	eff, err := s.Settings(ctx, sc)
	if err != nil {
		return nil, err
	}
	for _, x := range all {
		if err := s.promoteIssue(ctx, sc, repoID, x, eff, preview, rep); err != nil {
			return nil, err
		}
	}
	if err := s.promotePullLinks(ctx, sc, repoID, repoPath, preview, rep, all); err != nil {
		return nil, err
	}
	// Commits the issue texts name by hash.
	if !preview {
		rep.Links += s.linkArchiveCommits(ctx, sc, repoID, repoPath)
	}
	s.analyzeAfterBulk(ctx, rep)
	return rep, nil
}

// promoteIssue turns one archived issue into a live item, or counts it.
func (s *Store) promoteIssue(ctx context.Context, sc Scope, repoID string, x archIssue, eff *Effective, preview bool, rep *ImportReport) error {
	sys := System("import")
	done := eff.FirstOf(CatDone)
	todo := eff.FirstOf(CatTodo)
	key := archiveKey(repoID, x.n)
	if x.pull == 1 {
		return nil // pull requests become links below
	}
	existing, err := s.rd(ctx).W().ItemBySource(sc.Kind, sc.ID, key)
	if err == nil {
		rep.Existing++
		if !preview {
			n, err := s.topUpComments(ctx, repoID, x.n, existing)
			if err != nil {
				return err
			}
			rep.Comments += n
		}
		return nil
	}
	if !isNoRows(err) {
		return err
	}
	taken, err := s.rd(ctx).W().ItemNumberTaken(sc.Kind, sc.ID, x.n)
	if err != nil {
		return err
	}
	if taken > 0 {
		rep.Conflicts = append(rep.Conflicts, fmt.Sprintf("#%d: a live item already has that number", x.n))
		return nil
	}
	rep.Created++
	if preview {
		var nc int
		if rows, sc, err := s.archiveRows(ctx); err == nil {
			nc, _ = rows.ImportedCommentCount(sc, repoID, x.n)
		}
		rep.Comments += nc
		return nil
	}
	var labels, assignees []string
	_ = json.Unmarshal([]byte(x.labels), &labels)
	_ = json.Unmarshal([]byte(x.assigned), &assignees)
	typ := TypeIssue
	for _, l := range labels {
		if strings.EqualFold(l, "bug") {
			typ = TypeBug
		}
	}
	state := todo
	if x.state == "closed" {
		state = done
	}
	in := NewItem{Scope: sc, Type: typ, Title: x.title, Body: x.body, State: state, Labels: labels, Reporter: x.author, SourceKey: key, Number: x.n,
		CreatedAt: iso(x.created), ClosedAt: iso(x.closed)}
	if x.milestone != "" {
		if _, err := s.ensureMilestone(ctx, sc, x.milestone); err == nil {
			in.Milestone = x.milestone
		}
	}
	if in.Reporter == "" {
		in.Reporter = "unknown"
	}
	for _, a := range assignees {
		if a != "" {
			in.Assignees = append(in.Assignees, "person:"+a)
		}
	}
	in.Assignees = nil // assignees are kept as text below, never matched to accounts
	it, err := s.Create(ctx, sys, in)
	if err != nil {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("#%d: %v", x.n, err))
		rep.Created--
		return nil
	}
	if len(assignees) > 0 {
		for _, a := range assignees {
			_ = s.rd(ctx).W().AssigneeAddOnce(it.ID, a)
		}
	}
	if err := s.rd(ctx).W().ItemTouch(it.ID, x.updated); err != nil {
		return err
	}
	n, err := s.topUpComments(ctx, repoID, x.n, it.ID)
	if err != nil {
		return err
	}
	rep.Comments += n
	return nil
}

var shaPattern = regexp.MustCompile(`\b[0-9a-f]{40}\b`)

func (s *Store) linkArchiveCommits(ctx context.Context, sc Scope, repoID, repoPath string) int {
	type pair struct{ id, body string }
	rows, osc, err := s.archiveRows(ctx)
	if err != nil {
		return 0
	}
	issues, err := rows.ImportedIssuesOf(osc, repoID)
	if err != nil {
		return 0
	}
	bodies := map[string]string{}
	for _, is := range issues {
		bodies[archiveKey(repoID, is.Number)] = is.Body
	}
	var items []pair
	err = s.rd(ctx).W().ItemsBySourcePrefix(sc.Kind, sc.ID, strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace("archive:"+repoID+"#")+"%", MaxImportItems, func(r store.Row) error {
		var p pair
		if err := r.Scan(&p.id, &p.body); err != nil {
			return err
		}
		items = append(items, p)
		return nil
	})
	if err != nil {
		return 0
	}
	var ps []pair
	for _, it := range items {
		if body, ok := bodies[it.body]; ok { // it.body is the source key here
			ps = append(ps, pair{id: it.id, body: body})
		}
	}
	n := 0
	for _, p := range ps {
		for _, sha := range shaPattern.FindAllString(p.body, 5) {
			had, _ := s.rd(ctx).W().CodeLinkHas(p.id, CodeCommit, repoPath, sha)
			if !had {
				if _, err := s.LinkCode(ctx, System("import"), p.id, CodeLink{Kind: CodeCommit, Repo: repoPath, Ref: sha, Source: "archive"}); err == nil {
					n++
				}
			}
		}
	}
	return n
}

func (s *Store) ensureMilestone(ctx context.Context, sc Scope, title string) (string, error) {
	var id string
	err := s.rd(ctx).QueryRow(ctx, `SELECT id FROM work_milestones WHERE scope_kind = ? AND scope_id = ? AND title = ?`, sc.Kind, sc.ID, title).Scan(&id)
	if err == nil {
		return id, nil
	}
	m, err := s.CreateMilestone(ctx, System("import"), sc, MilestoneIn{Title: title})
	if err != nil {
		return "", err
	}
	return m.ID, nil
}

// topUpComments copies the archive's comments of an issue that the live item
// does not have yet (keeping author text and times).
func (s *Store) topUpComments(ctx context.Context, repoID string, number int, itemID string) (int, error) {
	type cm struct {
		pos          int
		author, body string
		created, upd int64
	}
	rows, osc, err := s.archiveRows(ctx)
	if err != nil {
		return 0, err
	}
	imported, err := rows.ImportedCommentsOf(osc, repoID, number)
	if err != nil {
		return 0, err
	}
	var cs []cm
	for _, c := range imported {
		cs = append(cs, cm{pos: c.Position, author: c.Author, body: c.Body, created: c.CreatedAt, upd: c.UpdatedAt})
	}
	n := 0
	for _, x := range cs {
		id := fmt.Sprintf("wcm_a%s_%d_%d", shortHash(repoID), number, x.pos)
		added, err := s.rd(ctx).W().CommentAddOnce(id, itemID, x.author, KindPerson, x.body, x.created, 0)
		if err != nil {
			return n, err
		}
		if added {
			n++
		}
	}
	return n, nil
}

func shortHash(s string) string { return hashToken(s)[:8] }

// ---- the story files ----

// StoryDoc is one object of a stories or epics JSON file.
type StoryDoc struct {
	Key       string   `json:"key"`
	Epic      string   `json:"epic"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	Labels    []string `json:"labels"`
	Milestone string   `json:"milestone"`
	DependsOn []string `json:"depends_on"`
	Rank      float64  `json:"rank"`
	Phase     string   `json:"phase"`
	Doc       string   `json:"doc"`
}

var criteriaHeading = regexp.MustCompile(`(?mi)^\*\*(acceptance criteria|acceptance|done when)\*\*\s*$`)
var checkbox = regexp.MustCompile(`^\s*- \[( |x|X)\] (.+)$`)

// parseCriteria reads the checklist under an "Acceptance criteria" heading.
func parseCriteria(body string) []string {
	loc := criteriaHeading.FindStringIndex(body)
	if loc == nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(body[loc[1]:], "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "**") {
			break
		}
		if m := checkbox.FindStringSubmatch(line); m != nil {
			out = append(out, strings.TrimSpace(m[2]))
		}
	}
	if len(out) > MaxCriteria {
		out = out[:MaxCriteria]
	}
	return out
}

// ImportStories loads the draft-story JSON shape: epics and stories with keys,
// bodies with acceptance criteria, labels, milestones and dependencies. It is
// idempotent by key: a key already imported is left alone (or updated, with
// update), so running the same file twice changes nothing.
func (s *Store) ImportStories(ctx context.Context, c Caller, sc Scope, docs []StoryDoc, preview, update bool) (*ImportReport, error) {
	if !c.canWrite(sc) || (!c.isMaintainer(sc) && c.Kind != KindSystem) {
		return nil, forbidden("only a maintainer imports work into %s", sc)
	}
	if len(docs) == 0 || len(docs) > 5000 {
		return nil, invalid("a file holds 1 to 5000 items")
	}
	rep := &ImportReport{Preview: preview}
	seen := map[string]bool{}
	for _, d := range docs {
		if d.Key == "" || d.Title == "" || seen[d.Key] {
			return nil, invalid("every item has a unique key and a title (problem at %q)", d.Key)
		}
		seen[d.Key] = true
	}
	// Epics first, so stories find their parents.
	ordered := make([]StoryDoc, len(docs))
	copy(ordered, docs)
	sort.SliceStable(ordered, func(i, j int) bool { return docType(ordered[i]) == TypeEpic && docType(ordered[j]) != TypeEpic })
	im := &storyImport{s: s, ctx: ctx, sc: sc, rep: rep, preview: preview, update: update, sys: System("import"), ids: map[string]string{}}
	for _, d := range ordered {
		im.importDoc(d)
	}
	for _, d := range docs {
		im.linkDependencies(d)
	}
	s.analyzeAfterBulk(ctx, rep)
	return rep, nil
}

// storyImport is the state of one ImportStories run.
type storyImport struct {
	s               *Store
	ctx             context.Context
	sc              Scope
	rep             *ImportReport
	preview, update bool
	sys             Caller
	ids             map[string]string
}

// find is the id of the item with a source key, or "".
func (im *storyImport) find(key string) string {
	if id, ok := im.ids[key]; ok {
		return id
	}
	id, err := im.s.rd(im.ctx).W().ItemBySource(im.sc.Kind, im.sc.ID, key)
	if err == nil {
		im.ids[key] = id
	}
	return id
}

// importDoc creates, updates or counts one story.
func (im *storyImport) importDoc(d StoryDoc) {
	rep, s, ctx, sc := im.rep, im.s, im.ctx, im.sc
	if existing := im.find(d.Key); existing != "" {
		rep.Existing++
		if im.update && !im.preview {
			if _, err := s.Update(ctx, im.sys, existing, Patch{Title: &d.Title, Body: &d.Body}); err != nil {
				rep.Warnings = append(rep.Warnings, d.Key+": "+err.Error())
			} else {
				rep.Updated++
			}
		}
		return
	}
	rep.Created++
	if im.preview {
		return
	}
	in := NewItem{Scope: sc, Type: docType(d), Title: truncate(d.Title, MaxTitle), Body: d.Body, Labels: limitLabels(d.Labels), SourceKey: d.Key, Criteria: parseCriteria(d.Body)}
	if d.Milestone != "" {
		if _, err := s.ensureMilestone(ctx, sc, d.Milestone); err == nil {
			in.Milestone = d.Milestone
		}
	}
	if d.Epic != "" {
		if pid := im.find(d.Epic); pid != "" {
			in.Parent = pid
		} else {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: its epic %s is not in the project or the file", d.Key, d.Epic))
		}
	}
	it, err := s.Create(ctx, im.sys, in)
	if err != nil {
		rep.Created--
		rep.Warnings = append(rep.Warnings, d.Key+": "+err.Error())
		return
	}
	im.ids[d.Key] = it.ID
}

// linkDependencies makes what a story depends on block it.
func (im *storyImport) linkDependencies(d StoryDoc) {
	rep := im.rep
	for _, dep := range d.DependsOn {
		from, to := im.find(dep), im.find(d.Key)
		if to == "" {
			continue
		}
		if from == "" {
			if !im.preview {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s depends on %s, which is not in the project or the file", d.Key, dep))
			}
			continue
		}
		if had, _ := im.s.rd(im.ctx).W().LinkHas(from, to, LinkBlocks); had {
			continue
		}
		rep.Links++
		if im.preview {
			continue
		}
		if _, err := im.s.AddLink(im.ctx, im.sys, from, LinkBlocks, to); err != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s depends on %s: %v", d.Key, dep, err))
			rep.Links--
		}
	}
}

func docType(d StoryDoc) string {
	switch {
	case d.Epic != "":
		return TypeStory
	case strings.HasPrefix(d.Key, "E") && len(d.Key) > 1 && d.Key[1] >= '0' && d.Key[1] <= '9':
		return TypeEpic
	case strings.HasPrefix(d.Key, "S") && len(d.Key) > 1 && d.Key[1] >= '0' && d.Key[1] <= '9':
		return TypeStory
	}
	return TypeIssue
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func limitLabels(in []string) []string {
	var out []string
	for _, l := range in {
		if cl, err := cleanLabel(l); err == nil {
			out = append(out, cl)
		}
		if len(out) >= MaxLabels {
			break
		}
	}
	return out
}

// archIssue is a row of the archive.
type archIssue struct {
	n                           int
	title, state, author, body  string
	labels, milestone, assigned string
	pull                        int
	created, updated, closed    int64
}

// promotePullLinks links the pull requests the archive recorded to the issues
// they named.
func (s *Store) promotePullLinks(ctx context.Context, sc Scope, repoID, repoPath string, preview bool, rep *ImportReport, all []archIssue) error {
	sys := System("import")
	for _, x := range all {
		if x.pull != 1 {
			continue
		}
		for _, r := range ParseReferences(x.title + "\n" + x.body) {
			if r.Repo != "" || r.Prefix != "" || r.Number <= 0 {
				continue
			}
			id, err := s.rd(ctx).W().ItemBySource(sc.Kind, sc.ID, archiveKey(repoID, r.Number))
			if err != nil {
				continue
			}
			if had, _ := s.rd(ctx).W().CodeLinkHas(id, CodePull, repoPath, fmt.Sprint(x.n)); had {
				continue
			}
			rep.Links++
			if preview {
				continue
			}
			st := "closed"
			if x.state == "open" {
				st = "open"
			}
			if _, err := s.LinkCode(ctx, sys, id, CodeLink{Kind: CodePull, Repo: repoPath, Ref: fmt.Sprint(x.n), Title: x.title, State: st, Closes: r.Closes, Source: "archive"}); err != nil {
				return err
			}
		}
	}
	return nil
}

// archivedIssues reads the imported issues of a repository as the promotion wants them.
func (s *Store) archivedIssues(ctx context.Context, repoID string) ([]archIssue, error) {
	rows, osc, err := s.archiveRows(ctx)
	if err != nil {
		return nil, err
	}
	got, err := rows.ImportedIssuesOf(osc, repoID)
	if err != nil {
		return nil, err
	}
	out := make([]archIssue, 0, len(got))
	for _, r := range got {
		x := archIssue{n: r.Number, title: r.Title, state: r.State, author: r.Author, body: r.Body, labels: r.Labels, milestone: r.Milestone, assigned: r.Assignees,
			created: r.CreatedAt, updated: r.UpdatedAt, closed: r.ClosedAt}
		if r.IsPull {
			x.pull = 1
		}
		out = append(out, x)
	}
	return out, nil
}

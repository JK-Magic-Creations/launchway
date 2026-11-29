package api

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// One meaning of "viewing", on the server. Every endpoint a dashboard widget reads takes the same query parameters
// (view, unit, project, application, environment, pipeline, days), turns them into a rowFilter with viewFilter, and
// applies the filter inside its query. The browser never filters by viewing.
//
//	Mine                  the person started the Flight or Launch, wrote its commit, or a Clearance waits on them
//	My Projects           the row's Repository is in a Project the person belongs to: a role binding names them (or a
//	                      group of theirs) on specific Repositories of the Project; a binding that covers every
//	                      Repository does not count
//	Everything I can see  anything the person may read
//
// All three narrow inside what the person may read: the filter never widens a list, and every endpoint still checks
// read rights as before. A named entity the person cannot read answers exactly as one that does not exist.

// Viewing choices, in the words of the API.
const (
	viewMine = "mine"
	viewTeam = "team"
	viewAll  = "all"
)

// hostedCap is the most hosted repository paths a filter adds.
const hostedCap = 5000

// errNoSuchEntity is the one answer for a Project, Repository, application or environment that does not exist and for
// one the person may not read.
var errNoSuchEntity = errors.New("no such thing here")

// dashContext is what a dashboard hands every endpoint its widgets read.
type dashContext struct {
	Viewing     string // mine, team or all
	Unit        string // Project (folder); the machine key is unit
	Repository  string // Repository; the machine key is project
	Application string
	Environment string
	Pipeline    string // a pipeline file of the Repository
	Days        int
}

// readDashContext reads the parameters of the design's section 2.6. Nothing is required.
func readDashContext(q url.Values, pipelineOK bool) (dashContext, error) {
	c := dashContext{Viewing: q.Get("view"), Unit: q.Get("unit"), Repository: q.Get("project"), Application: q.Get("application"),
		Environment: q.Get("environment"), Pipeline: q.Get("pipeline")}
	// The old spellings name nothing now; ignoring them would answer wider than asked, so they are refused.
	for old, now := range map[string]string{"scope": "level (the dashboard's level) or view (whose things)", "flight": "project", "squadron": "unit"} {
		if q.Has(old) {
			return c, errors.New(old + " is not a parameter any more: use " + now)
		}
	}
	if c.Pipeline != "" && !pipelineOK {
		return c, errors.New("pipeline does not narrow this answer: ask for it where the data has a pipeline (the Flights list and the findings summary)")
	}
	switch c.Viewing {
	case "":
		c.Viewing = viewAll
	case viewMine, viewTeam, viewAll:
	default:
		return c, errors.New("view is one of mine, team, all")
	}
	if c.Pipeline != "" && c.Repository == "" {
		return c, errors.New("pipeline needs project: the pipeline file is one of a Repository")
	}
	if v := q.Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 366 {
			return c, errors.New("days is a number from 1 to 366")
		}
		c.Days = n
	}
	for _, v := range []string{c.Unit, c.Repository, c.Application, c.Environment, c.Pipeline} {
		if len(v) > 200 {
			return c, errors.New("a name is at most 200 characters")
		}
	}
	return c, nil
}

// rowFilter is the viewing and the entity of a dashboard, worked out for one person: the Repositories rows may come
// from (nil: any the person may read, already checked by the endpoint) and, for Mine, whose rows.
type rowFilter struct {
	Context dashContext
	// Repos limits rows to these Repositories; nil says no limit beyond the person's own rights, empty says none.
	Repos []string
	// Mine limits rows to those the person started or wrote; User and Names say who that is.
	Mine  bool
	User  string
	Names []string
}

// None says no row can pass.
func (f rowFilter) None() bool { return f.Repos != nil && len(f.Repos) == 0 || f.Mine && f.User == "" }

// Keeps says whether a Repository's rows may pass (the Mine rule is a row's own and is checked apart).
func (f rowFilter) Keeps(repo string) bool { return f.Repos == nil || slices.Contains(f.Repos, repo) }

// RunCond is the filter as conditions on a runs table (aliased or not), to join with AND.
func (f rowFilter) RunCond(projectCol, actorCol, authorCol string) (string, []any) {
	var parts []string
	var args []any
	if f.Repos != nil {
		c, a := store.WhereIn(projectCol, f.Repos)
		parts, args = append(parts, c), append(args, a...)
	}
	if f.Mine {
		c, a := store.WhereMadeBy(actorCol, authorCol, f.User, f.Names)
		parts, args = append(parts, c), append(args, a...)
	}
	if len(parts) == 0 {
		return "", nil
	}
	return strings.Join(parts, " AND "), args
}

// verifiedAddresses are the addresses a commit's author may carry for the person: the address the provider gave, only when the
// provider vouched for it for this very person (the users table says so, and says it for one person only, so an address two
// people vouch for names neither). A display name never matches, so two people with the same name cannot match each other's rows,
// and a local account's address matches nothing. The commit author is self-asserted in Git: "Mine" is a view, never a permission.
func (s *Server) verifiedAddresses(id *identity) []string { return s.viewMemoOf(id).names }

func (s *Server) computeAddresses(id *identity) []string {
	e := strings.TrimSpace(id.Profile.Email)
	if e == "" || id.User == "" {
		return nil
	}
	who, err := s.Engine.Changes().PeopleByEmail(s.baseOf(id), []string{e})
	if err != nil || who[strings.ToLower(e)] != id.User {
		return nil
	}
	out := []string{e}
	if l := strings.ToLower(e); l != e && isASCIIText(e) {
		out = append(out, l)
	}
	return out
}

func (s *Server) baseOf(id *identity) store.Scope {
	if id.base.Valid() {
		return id.base
	}
	return s.Engine.LiveScope()
}

// viewMemo is what a viewing filter works out about a caller that does not change from one request to the next: the addresses
// that name them and the hosted repositories they may read. It is kept a few seconds per caller, so the several reads of one Home
// load do the work once.
type viewMemo struct {
	at     time.Time
	names  []string
	hosted []string // hosted repository paths this caller may read (at most hostedCap, in path order)
}

const (
	viewMemoTTL = 5 * time.Second
	viewMemoMax = 512
)

var viewMemos sync.Map // *Server -> *memoTable

type memoTable struct {
	mu sync.Mutex
	m  map[string]viewMemo
}

// callerKey tells callers apart by everything that can make their rights differ: who, in which Organization, how they
// authenticated, which token and what it is limited to. Callers with different limits never share an entry.
func callerKey(id *identity) string {
	return strings.Join([]string{id.User, string(id.base.ID()), id.Via, id.tokenID, id.tokenTag, strings.Join(id.scope, ","), id.capRole.String(), id.repoAccess, id.floor.String(), id.Profile.Email}, "\x00")
}

func (s *Server) viewMemoOf(id *identity) viewMemo {
	v, _ := viewMemos.LoadOrStore(s, &memoTable{m: map[string]viewMemo{}})
	t := v.(*memoTable)
	key, now := callerKey(id), s.Now()
	t.mu.Lock()
	if m, ok := t.m[key]; ok && now.Sub(m.at) < viewMemoTTL {
		t.mu.Unlock()
		return m
	}
	t.mu.Unlock()
	m := viewMemo{at: now, names: s.computeAddresses(id)}
	if s.Forge != nil {
		if paths, err := s.Engine.ForgeRows().RepositoryPaths(s.baseOf(id), hostedCap); err == nil {
			for _, p := range paths {
				if s.authorize(id, auth.Read, p) {
					m.hosted = append(m.hosted, p)
				}
			}
		}
	}
	t.mu.Lock()
	if len(t.m) >= viewMemoMax {
		t.m = map[string]viewMemo{}
	}
	t.m[key] = m
	t.mu.Unlock()
	return m
}

func isASCIIText(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// MadeBy is the one rule of "mine" for a Flight: the person started it, or its commit was written by an address of theirs.
func (f rowFilter) MadeBy(actor, author string) bool {
	if f.User == "" {
		return false
	}
	return actor == f.User || (author != "" && slices.Contains(f.Names, author))
}

// memberRepositories are the Repositories in Projects the person belongs to: a Project is the person's when a role
// binding names them (or a group of theirs) on specific Repositories of it. known is every Repository there is.
func (s *Server) memberRepositories(id *identity, known []string) []string {
	if id.User == "" || s.Auth == nil {
		return []string{}
	}
	unit, _ := s.unitOf()
	pol := s.policyOf(id)
	mine := map[string]bool{}
	for _, r := range known {
		if u := unit[r]; u != "" && !mine[u] && pol.NamedOn(id.User, id.Groups, r) {
			mine[u] = true
		}
	}
	out := []string{}
	for _, r := range known {
		if u := unit[r]; u != "" && mine[u] {
			out = append(out, r)
		}
	}
	return out
}

// viewFilter is the one function that says what a viewing and an entity mean for a person. It returns errNoSuchEntity
// for a named Project, Repository, application or environment that is unknown or that the person may not read.
func (s *Server) viewFilter(id *identity, c dashContext) (rowFilter, error) {
	f := rowFilter{Context: c, User: id.User, Names: s.viewMemoOf(id).names}
	readable, err := s.visibleProjects(id) // nil: everything
	if err != nil {
		return f, err
	}
	known, err := s.knownProjects()
	if err != nil {
		return f, err
	}
	// A hosted repository that has never had a Flight is known to nothing else: it is added (at most hostedCap of them, in path
	// order; the ones this caller may read, worked out once per caller, see viewMemo) so that naming it, and My Projects, count it.
	if hosted := s.viewMemoOf(id).hosted; len(hosted) > 0 {
		have := make(map[string]bool, len(known))
		for _, k := range known {
			have[k] = true
		}
		known = append([]string(nil), known...)
		var add []string
		for _, p := range hosted {
			if !have[p] {
				have[p] = true
				known = append(known, p)
				add = append(add, p)
			}
		}
		slices.Sort(known)
		if readable != nil && len(add) > 0 {
			readable = append(append([]string(nil), readable...), add...)
			slices.Sort(readable)
		}
	}
	// pool is what the person may read, as a sorted list; entities and the viewing only take away from it.
	pool := readable
	if pool == nil {
		pool = known
	}
	// restricted says some narrowing was made, so that "all of it" stays nil.
	restricted := readable != nil
	narrow := func(names []string) {
		restricted = true
		keep := map[string]bool{}
		for _, n := range names {
			keep[n] = true
		}
		out := []string{}
		for _, p := range pool {
			if keep[p] {
				out = append(out, p)
			}
		}
		pool = out
	}
	if c.Repository != "" {
		if !slices.Contains(pool, c.Repository) {
			return f, errNoSuchEntity
		}
		narrow([]string{c.Repository})
	}
	if c.Unit != "" {
		unit, _ := s.unitOf()
		var in []string
		for _, p := range pool {
			if unit[p] == c.Unit {
				in = append(in, p)
			}
		}
		if len(in) == 0 {
			return f, errNoSuchEntity
		}
		narrow(in)
	}
	if c.Application != "" || c.Environment != "" {
		repos, err := s.Engine.LaunchRepositories(c.Application, c.Environment, pool)
		if err != nil {
			return f, err
		}
		narrow(repos)
		if len(pool) == 0 {
			// Nothing the person may read launches there: said as it is said of a name that exists nowhere.
			return f, errNoSuchEntity
		}
	}
	switch c.Viewing {
	case viewTeam:
		narrow(s.memberRepositories(id, pool))
	case viewMine:
		f.Mine = true
	}
	if restricted {
		sort.Strings(pool)
		f.Repos = pool
	}
	return f, nil
}

// viewFilterOf reads the context of a request and works out its filter; on failure it has answered.
func (s *Server) viewFilterOf(w http.ResponseWriter, r *http.Request) (rowFilter, bool) {
	return s.viewFilterOrEmpty(w, r, false, false)
}

// viewFilterPipeline is viewFilterOf for the lists whose data has a pipeline (Flights and findings).
func (s *Server) viewFilterPipeline(w http.ResponseWriter, r *http.Request, emptyForUnknown bool) (rowFilter, bool) {
	return s.viewFilterOrEmpty(w, r, emptyForUnknown, true)
}

// viewFilterOrEmpty is viewFilterOf for the lists that have always answered an empty list, not a 404, for a Repository that is
// unknown or that the caller may not read (the Flights and Launches lists): the two cases still look the same.
func (s *Server) viewFilterOrEmpty(w http.ResponseWriter, r *http.Request, emptyForUnknown, pipelineOK bool) (rowFilter, bool) {
	c, err := readDashContext(r.URL.Query(), pipelineOK)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return rowFilter{}, false
	}
	f, err := s.viewFilter(identityFrom(r), c)
	switch {
	case errors.Is(err, errNoSuchEntity) && emptyForUnknown:
		return rowFilter{Context: c, Repos: []string{}}, true
	case errors.Is(err, errNoSuchEntity):
		writeErr(w, http.StatusNotFound, "there is no such Project, Repository, application or environment here")
		return f, false
	case err != nil:
		s.fail(w, err)
		return f, false
	}
	return f, true
}

// nz is a if it is not zero, else b.
func nz(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/source"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// GET /api/v1/repository-list: the Repositories list in one answer. One row for each Repository the caller may see:
// the ones made from a Git address (what Flights run for) joined with the repositories this server hosts when the
// address is a hosted one, and then the hosted repositories no Repository has been made from. It carries what the
// list shows without a call per row: the Project the Repository is filed in, the result of its last Flight on the
// default branch, open pull requests, the leading language when it is known, and whether the caller follows it.

func (s *Server) repoListRoutes() []route {
	return []route{{"GET /api/v1/repository-list", signedIn, "", s.repositoryList}}
}

type repoListLast struct {
	ID         string `json:"id"`
	Number     int    `json:"number"`
	Status     string `json:"status"`
	CreatedAt  int64  `json:"created_at"`
	FinishedAt int64  `json:"finished_at,omitempty"`
	Actor      string `json:"actor,omitempty"`
}

type repoListRow struct {
	// Name is the Repository's name (what its pages and Flights use); empty for a hosted repository nothing runs for.
	Name string `json:"name,omitempty"`
	// Path is OWNER/NAME when this server hosts the repository.
	Path          string `json:"path,omitempty"`
	URL           string `json:"url,omitempty"`
	Host          string `json:"host"` // "Launchway" for a hosted repository, else the Git host's name
	DefaultBranch string `json:"default_branch,omitempty"`
	Visibility    string `json:"visibility,omitempty"`
	Archived      bool   `json:"archived,omitempty"`
	Language      string `json:"language,omitempty"`
	Project       string `json:"project,omitempty"` // the Project (stored as unit) it is filed in
	// CMDBID, HomeProject and Projects come from the inventory (only for callers who may see the component): the CMDB
	// component id, the Project the component is at home in and every Project it belongs to (a Project that is not the
	// home one shares it).
	CMDBID      string        `json:"cmdb_id,omitempty"`
	HomeProject string        `json:"home_project,omitempty"`
	Projects    []string      `json:"projects,omitempty"`
	ProjectName string        `json:"project_name,omitempty"`
	Last        *repoListLast `json:"last,omitempty"`
	History     []string      `json:"history"`
	Running     int           `json:"running"`
	Needs       int           `json:"needs"`
	OpenPulls   int           `json:"open_pulls"`
	UpdatedAt   int64         `json:"updated_at"` // the newest of its last Flight and its last change, in milliseconds
	Mine        bool          `json:"mine"`
	Starred     bool          `json:"starred"`
	Error       string        `json:"error,omitempty"`
	// Description is what the Git host says the repository is for, when it says (a repository kept here has none yet).
	// Pipelines counts the pipelines that have run for it; FailedStep names the step that failed first in its last
	// Flight, when that Flight failed. Both are read for the page of rows only, in one query each.
	Description string `json:"description,omitempty"`
	Pipelines   int    `json:"pipelines"`
	FailedStep  string `json:"failed_step,omitempty"`
}

func hostOfAddress(addr string) string {
	if u, err := url.Parse(addr); err == nil && u.Host != "" {
		return u.Host
	}
	if _, rest, ok := strings.Cut(addr, "@"); ok {
		if h, _, ok := strings.Cut(rest, ":"); ok {
			return h
		}
	}
	return ""
}

const (
	repoListDefault = 200
	repoListMost    = 500
)

// rowKey is what the rows are ordered and paged by: the Repository's name, else the hosted path.
func rowKey(r repoListRow) string { return r.Name + "\x00" + r.Path }

func (s *Server) repositoryList(w http.ResponseWriter, r *http.Request) {
	limit := repoListDefault
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeErr(w, http.StatusBadRequest, "limit must be a positive number")
			return
		}
		limit = min(n, repoListMost)
	}
	only1 := r.URL.Query().Get("path") // one hosted repository's row, for its own pages
	id := identityFrom(r)
	only, err := s.visibleProjects(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	var hosted []forge.Repository
	if s.Forge != nil {
		page, err := s.Forge.Provider.Repositories().List(r.Context(), "")
		if err != nil {
			s.failForge(w, err)
			return
		}
		for _, x := range page.Items {
			if only1 != "" && x.Path != only1 {
				continue
			}
			if s.authorize(id, auth.Read, x.Path) && (!id.repoLimited() || id.repoIDMatches(x)) {
				hosted = append(hosted, x)
			}
		}
	}
	res, runs, err := s.attentionFor(id, only)
	if err != nil {
		s.fail(w, err)
		return
	}
	allowed := map[string]bool{}
	for _, n := range only {
		allowed[n] = true
	}
	defaults := map[string]string{}
	var names []string
	for _, b := range s.briefs() {
		if only == nil || allowed[b.Name] {
			defaults[b.Name] = b.DefaultBranch
			names = append(names, b.Name)
		}
	}
	by := aggregateRuns(runs, defaults, func(actor, _ string) bool { return id.User != "" && actor == id.User })
	needs := map[string]int{}
	for _, n := range res.Needs {
		needs[n.Project]++
	}
	unit, display := s.unitOf()
	prefs := s.prefsOf(id.User)
	fav := map[string]bool{}
	for _, f := range prefs.Favorites {
		fav[f] = true
	}
	pulls, _ := s.Engine.OpenPullCounts(r.Context())
	status := map[string]source.ProjectStatus{}
	for _, p := range s.projects() {
		status[p.Name] = p
	}
	sort.Strings(names)

	rows := []repoListRow{}
	claimed := map[string]bool{}
	hostedByPath := map[string]forge.Repository{}
	for _, h := range hosted {
		hostedByPath[h.Path] = h
	}
	comps := s.repoComponents(r)
	for _, n := range names {
		st := status[n]
		if only1 != "" && !addressIsRepo(st.URL, only1) {
			continue
		}
		row := repoListRow{Name: n, URL: st.URL, Host: hostOfAddress(st.URL), DefaultBranch: defaults[n], History: []string{}, Error: st.Error,
			Project: unit[n], Starred: fav["project:"+n]}
		if row.Project != "" {
			row.ProjectName = nzs(display[row.Project], row.Project)
		}
		if hp := hostedPathOf(st.URL, hostedByPath); hp != "" {
			fillHosted(&row, hostedByPath[hp], pulls)
			claimed[hp] = true
			row.Starred = row.Starred || fav["repository:"+hp]
		}
		if c, ok := comps[n]; ok {
			row.CMDBID, row.HomeProject, row.Projects = c.CMDBID, c.HomeProject, c.Projects
		}
		if row.Host == "" {
			row.Host = "local"
		}
		if a := by[n]; a != nil {
			row.Running, row.Mine = a.running, a.mine
			row.History = append(row.History, a.history...)
			if a.last != nil {
				row.Last = &repoListLast{ID: a.last.ID, Number: a.last.Number, Status: string(a.last.Status), CreatedAt: a.last.CreatedAt, FinishedAt: a.last.FinishedAt, Actor: a.last.Actor}
				row.UpdatedAt = nz64(a.last.FinishedAt, a.last.CreatedAt)
			}
		}
		row.Needs = needs[n]
		rows = append(rows, row)
	}
	for _, h := range hosted {
		if claimed[h.Path] {
			continue
		}
		row := repoListRow{History: []string{}, Starred: fav["repository:"+h.Path]}
		fillHosted(&row, h, pulls)
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rowKey(rows[i]) < rowKey(rows[j]) })
	if cur := r.URL.Query().Get("cursor"); cur != "" {
		i := sort.Search(len(rows), func(i int) bool { return rowKey(rows[i]) > cur })
		rows = rows[i:]
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = rowKey(rows[limit-1])
	}
	s.fillLanguages(r.Context(), rows, hosted)
	s.fillExtras(rows)
	writeJSON(w, http.StatusOK, map[string]any{"items": rows, "next": next})
}

func fillHosted(row *repoListRow, h forge.Repository, pulls map[string]int) {
	row.Path, row.Host, row.Visibility, row.Archived, row.OpenPulls = h.Path, "Launchway", string(h.Visibility), h.Archived, pulls[h.ID]
	if d, _ := h.Ext["description"].(string); d != "" {
		row.Description = d
	}
	if row.DefaultBranch == "" {
		row.DefaultBranch = h.DefaultBranch
	}
	if u := h.UpdatedAt.UnixMilli(); u > row.UpdatedAt {
		row.UpdatedAt = u
	}
}

// hostedPathOf is the hosted repository an address names, or "". The path of the address is looked up directly (the
// forms are OWNER/NAME after a host and an optional /git/), not matched against every hosted repository.
func hostedPathOf(addr string, byPath map[string]forge.Repository) string {
	path := addr
	if u, err := url.Parse(addr); err == nil && u.Host != "" {
		path = u.Path
	} else if _, after, ok := strings.Cut(addr, ":"); ok {
		path = after
	}
	parts := strings.Split(strings.Trim(strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git"), "/"), "/")
	for n := 2; n <= 3 && n <= len(parts); n++ {
		if p := strings.Join(parts[len(parts)-n:], "/"); byPath[p].Path != "" && addressIsRepo(addr, p) {
			return p
		}
	}
	return ""
}

// repoComponents are the inventory's repository components by the Repository's name, for what the caller may read; none
// when this server keeps no inventory.
func (s *Server) repoComponents(r *http.Request) map[string]store.Component {
	out := map[string]store.Component{}
	inv := s.Engine.Inventory()
	if inv == nil {
		return out
	}
	m := s.inventoryManager(r)
	list, err := m.Store.Components(m.Scope, "")
	if err != nil {
		return out
	}
	v, err := s.seenBy(r)
	if err != nil {
		return out
	}
	for _, c := range list {
		if c.Kind == "repository" && c.Flight != "" && v.mayRead(c) {
			out[c.Flight] = c
		}
	}
	return out
}

// fillLanguages sets the leading language of the hosted repositories from the answers the Overview cached, in one query;
// a repository nobody has opened has none yet, and the list says nothing rather than reading Git for every row.
func (s *Server) fillLanguages(ctx context.Context, rows []repoListRow, hosted []forge.Repository) {
	idOf := map[string]string{}
	var want []string
	for _, h := range hosted {
		idOf[h.Path] = h.ID
	}
	for _, r := range rows {
		if r.Path != "" {
			want = append(want, idOf[r.Path])
		}
	}
	data, err := s.Engine.LanguagesCachedMany(ctx, want)
	if err != nil {
		return
	}
	for i := range rows {
		d, ok := data[idOf[rows[i].Path]]
		if rows[i].Path == "" || !ok {
			continue
		}
		var rep struct {
			Languages []struct {
				Name string `json:"name"`
			} `json:"languages"`
		}
		if json.Unmarshal([]byte(d), &rep) == nil && len(rep.Languages) > 0 {
			rows[i].Language = rep.Languages[0].Name
		}
	}
}

// fillExtras sets the pipeline count and the step that failed, for the page of rows only and with one query for each,
// whatever the number of rows. A failed read leaves them out: the list is still right without them.
func (s *Server) fillExtras(rows []repoListRow) {
	var names, runs []string
	for _, r := range rows {
		if r.Name != "" {
			names = append(names, r.Name)
		}
		if r.Last != nil && r.Last.Status == "failed" {
			runs = append(runs, r.Last.ID)
		}
	}
	counts, _ := s.Engine.RepoPipelineCounts(names)
	failed, _ := s.Engine.FailedSteps(runs)
	for i := range rows {
		rows[i].Pipelines = counts[rows[i].Name]
		if rows[i].Last != nil {
			rows[i].FailedStep = failed[rows[i].Last.ID]
		}
	}
}

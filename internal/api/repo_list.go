package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/source"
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
	Path          string        `json:"path,omitempty"`
	URL           string        `json:"url,omitempty"`
	Host          string        `json:"host"` // "Launchway" for a hosted repository, else the Git host's name
	DefaultBranch string        `json:"default_branch,omitempty"`
	Visibility    string        `json:"visibility,omitempty"`
	Archived      bool          `json:"archived,omitempty"`
	Language      string        `json:"language,omitempty"`
	Project       string        `json:"project,omitempty"` // the Project (stored as unit) it is filed in
	ProjectName   string        `json:"project_name,omitempty"`
	Last          *repoListLast `json:"last,omitempty"`
	History       []string      `json:"history"`
	Running       int           `json:"running"`
	Needs         int           `json:"needs"`
	OpenPulls     int           `json:"open_pulls"`
	UpdatedAt     int64         `json:"updated_at"` // the newest of its last Flight and its last change, in milliseconds
	Mine          bool          `json:"mine"`
	Starred       bool          `json:"starred"`
	Error         string        `json:"error,omitempty"`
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

func (s *Server) repositoryList(w http.ResponseWriter, r *http.Request) {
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
	by := aggregateRuns(runs, defaults, id.User)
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
	for _, n := range names {
		st := status[n]
		row := repoListRow{Name: n, URL: st.URL, Host: hostOfAddress(st.URL), DefaultBranch: defaults[n], History: []string{}, Error: st.Error,
			Project: unit[n], Starred: fav["project:"+n]}
		if row.Project != "" {
			row.ProjectName = nzs(display[row.Project], row.Project)
		}
		for _, h := range hosted {
			if addressIsRepo(st.URL, h.Path) {
				fillHosted(&row, h, pulls)
				claimed[h.Path] = true
				row.Starred = row.Starred || fav["repository:"+h.Path]
				break
			}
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
	s.fillLanguages(r.Context(), rows, hosted)
	writeJSON(w, http.StatusOK, map[string]any{"items": rows})
}

func fillHosted(row *repoListRow, h forge.Repository, pulls map[string]int) {
	row.Path, row.Host, row.Visibility, row.Archived, row.OpenPulls = h.Path, "Launchway", string(h.Visibility), h.Archived, pulls[h.ID]
	if row.DefaultBranch == "" {
		row.DefaultBranch = h.DefaultBranch
	}
	if u := h.UpdatedAt.UnixMilli(); u > row.UpdatedAt {
		row.UpdatedAt = u
	}
}

// fillLanguages sets the leading language of a hosted repository from the answer the Overview cached; a repository
// nobody has opened has none yet, and the list says nothing rather than reading Git for every row.
func (s *Server) fillLanguages(ctx context.Context, rows []repoListRow, hosted []forge.Repository) {
	ids := map[string]string{}
	for _, h := range hosted {
		ids[h.Path] = h.ID
	}
	for i := range rows {
		if rows[i].Path == "" {
			continue
		}
		_, data, ok, err := s.Engine.LanguagesCached(ctx, ids[rows[i].Path])
		if err != nil || !ok {
			continue
		}
		var rep struct {
			Languages []struct {
				Name string `json:"name"`
			} `json:"languages"`
		}
		if json.Unmarshal([]byte(data), &rep) == nil && len(rep.Languages) > 0 {
			rows[i].Language = rep.Languages[0].Name
		}
	}
}

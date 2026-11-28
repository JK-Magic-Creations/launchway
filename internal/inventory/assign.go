package inventory

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// ServiceFilePath is where a repository says which application service it belongs to.
const ServiceFilePath = ".launchway/service.yaml"

// Declaration is the content of a repository's service file.
//
//	cmdb: SVC0010234        # the application service's id in the CMDB
//	component: CI0099231    # optional: this repository's own component id
//	topics: [payments, api] # optional: words the assignment rules can match
type Declaration struct {
	CMDB      string   `yaml:"cmdb"`
	Component string   `yaml:"component"`
	Topics    []string `yaml:"topics"`
}

// ParseDeclaration reads a service file. An empty file is an empty declaration; an unknown key is an error, so a
// misspelt one is not silently ignored.
func ParseDeclaration(data []byte) (Declaration, error) {
	var d Declaration
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&d); err != nil && !errors.Is(err, errEOF) {
		return d, fmt.Errorf("%s: %v", ServiceFilePath, err)
	}
	d.CMDB, d.Component = strings.TrimSpace(d.CMDB), strings.TrimSpace(d.Component)
	if len(d.CMDB) > 120 || len(d.Component) > 120 {
		return d, fmt.Errorf("%s: an id is longer than 120 characters", ServiceFilePath)
	}
	if len(d.Topics) > 50 {
		return d, fmt.Errorf("%s: more than 50 topics", ServiceFilePath)
	}
	return d, nil
}

// projectByCMDB finds the Project that is bound to an application service id.
func (m *Manager) projectByCMDB(services []store.Service, id string) string {
	if id == "" {
		return ""
	}
	for _, s := range services {
		if s.CMDBID == id {
			return s.Project
		}
	}
	return ""
}

// applyDeclarations reads each repository's service file: its component id is kept on the repository's component and
// its service id proposes the repository (with its pipelines) for the Project bound to that service: the link waits
// for the Project's owner or an administrator to confirm it.
func (m *Manager) applyDeclarations(_ context.Context, flights []FlightInfo, res *RefreshResult) (int, error) {
	services, err := m.Store.Services(m.Scope)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range flights {
		if len(f.Declaration) == 0 {
			continue
		}
		d, err := ParseDeclaration(f.Declaration)
		if err != nil {
			continue // a repository with a broken file is reported by its page, not by a refresh that stops
		}
		n++
		repo, err := m.Store.ComponentByRef(m.Scope, store.ComponentRepository, f.Name)
		if err != nil {
			continue
		}
		// A file is written by whoever can push to the repository, so it may name its own component only when the
		// repository has none yet and nothing else holds that id: it can never take over another component's.
		if d.Component != "" && repo.CMDBID == "" {
			if _, err := m.Store.ComponentByCMDB(m.Scope, d.Component); isNotFound(err) {
				repo.CMDBID = d.Component
				if err := m.Store.UpsertComponent(m.Scope, repo); err != nil {
					return n, err
				}
			} else if err != nil {
				return n, err
			}
		}
		project := m.projectByCMDB(services, d.CMDB)
		if project == "" {
			continue
		}
		for _, ref := range componentRefs(f) {
			c, err := m.Store.ComponentByRef(m.Scope, ref.kind, ref.ref)
			if err != nil {
				continue
			}
			if err := m.link(c.ID, project, "file", res); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}

type compRef struct{ kind, ref string }

// componentRefs are the components that come from one Repository: its repository and each pipeline file.
func componentRefs(f FlightInfo) []compRef {
	out := []compRef{{store.ComponentRepository, f.Name}}
	for _, k := range f.Pipelines {
		out = append(out, compRef{store.ComponentPipeline, f.Name + "/" + k})
	}
	return out
}

// Rule kinds.
const (
	RuleCMDB  = "cmdb"  // the repository's declared service id equals the pattern (a glob)
	RuleTopic = "topic" // one of the repository's topics matches the pattern
	RuleName  = "name"  // the repository's name matches the pattern
)

// Matches reports whether the rule fits the Repository.
func Matches(r store.Rule, f FlightInfo, declared Declaration) bool {
	ok := func(s string) bool { m, _ := path.Match(r.Pattern, s); return m }
	switch r.Kind {
	case RuleCMDB:
		return declared.CMDB != "" && ok(declared.CMDB)
	case RuleTopic:
		for _, t := range append(append([]string{}, f.Topics...), declared.Topics...) {
			if ok(t) {
				return true
			}
		}
	case RuleName:
		return ok(f.Name)
	}
	return false
}

// CheckRule refuses a rule that cannot work.
func CheckRule(r store.Rule) error {
	switch r.Kind {
	case RuleCMDB, RuleTopic, RuleName:
	default:
		return errors.New("a rule is by cmdb, topic or name")
	}
	if strings.TrimSpace(r.Pattern) == "" || len(r.Pattern) > 200 {
		return errors.New("give the pattern to match (up to 200 characters; * and ? work)")
	}
	if _, err := path.Match(r.Pattern, ""); err != nil {
		return fmt.Errorf("%q is not a valid pattern", r.Pattern)
	}
	if r.Project == "" {
		return errors.New("say which Project the rule puts them under")
	}
	return nil
}

// applyRules evaluates the assignment rules over every repository: one that matches is proposed for the rule's
// Project, with its pipelines.
func (m *Manager) applyRules(_ context.Context, flights []FlightInfo, res *RefreshResult) error {
	rules, err := m.Store.Rules(m.Scope)
	if err != nil || len(rules) == 0 {
		return err
	}
	for _, f := range flights {
		decl, _ := ParseDeclaration(f.Declaration)
		for _, r := range rules {
			if !Matches(r, f, decl) {
				continue
			}
			for _, ref := range componentRefs(f) {
				c, err := m.Store.ComponentByRef(m.Scope, ref.kind, ref.ref)
				if err != nil {
					continue
				}
				if err := m.link(c.ID, r.Project, "rule", res); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Assign puts a component under a Project by hand. With home it becomes the component's home Project.
func (m *Manager) Assign(componentID, project string, home bool) error {
	if project == "" {
		return errors.New("say which Project")
	}
	return m.Store.LinkComponent(m.Scope, componentID, project, "manual", home)
}

// Unassign takes a component out of a Project, and keeps rules and files from putting it back.
func (m *Manager) Unassign(componentID, project string) error {
	return m.Store.UnlinkComponent(m.Scope, componentID, project)
}

// Suggestion is a Project a component might belong to, and why.
type Suggestion struct {
	Project string `json:"project"`
	Score   int    `json:"score"`
	Why     string `json:"why"`
}

// Suggest ranks the Projects a component might belong to: the Project its service file names, the Projects whose
// rules fit it, the Project its Repository sits in, and Projects with a similar name. A Project it already belongs to is
// not suggested.
func (m *Manager) Suggest(ctx context.Context, componentID string) ([]Suggestion, error) {
	c, err := m.Store.Component(m.Scope, componentID)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, p := range c.Projects {
		have[p] = true
	}
	flights, err := m.Sources.Flights(ctx)
	if err != nil {
		return nil, err
	}
	var fi FlightInfo
	for _, f := range flights {
		if f.Name == c.Flight || (c.Kind == store.ComponentRepository && f.Name == c.Ref) {
			fi = f
		}
	}
	best := map[string]Suggestion{}
	add := func(p string, score int, why string) {
		if p == "" || have[p] || best[p].Score >= score {
			return
		}
		best[p] = Suggestion{Project: p, Score: score, Why: why}
	}
	decl, _ := ParseDeclaration(fi.Declaration)
	services, err := m.Store.Services(m.Scope)
	if err != nil {
		return nil, err
	}
	add(m.projectByCMDB(services, decl.CMDB), 100, "the repository's service file names this application service")
	rules, err := m.Store.Rules(m.Scope)
	if err != nil {
		return nil, err
	}
	for _, r := range rules {
		if Matches(r, fi, decl) {
			add(r.Project, 90, fmt.Sprintf("the rule %s %s fits", r.Kind, r.Pattern))
		}
	}
	add(fi.Unit, 80, "the repository already sits in this Project's Project")
	units, err := m.Sources.Units(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.ToLower(c.Name)
	for _, u := range units {
		lu := strings.ToLower(u)
		switch {
		case lu != "" && (strings.HasPrefix(name, lu+"-") || strings.HasPrefix(name, lu+" ") || name == lu):
			add(u, 60, "its name starts with the Project's name")
		case lu != "" && strings.Contains(name, lu):
			add(u, 40, "its name contains the Project's name")
		}
	}
	out := make([]Suggestion, 0, len(best))
	for _, s := range best {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Project < out[j].Project
	})
	return out, nil
}

// Confirm counts a proposed link: a repository's file or a rule said it belongs to the Project, and the Project's owner
// or an administrator agrees.
func (m *Manager) Confirm(componentID, project string) error {
	return m.Store.ConfirmLink(m.Scope, componentID, project)
}

// Pending lists the links waiting for confirmation, for one Project or for all.
func (m *Manager) Pending(project string) ([]store.PendingLink, error) {
	return m.Store.PendingLinks(m.Scope, project)
}

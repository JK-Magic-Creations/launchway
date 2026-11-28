package inventory

import (
	"context"
	"sort"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// RefreshResult says what a refresh did.
type RefreshResult struct {
	Components int `json:"components"` // components made or kept in step
	Linked     int `json:"linked"`     // links made
	Removed    int `json:"removed"`    // built-in components whose source is gone
	Declared   int `json:"declared"`   // repositories that carry a service file
}

// Refresh makes the built-in inventory: a component for every repository, pipeline file and image repository
// Launchway knows, linked to the Squadron its Flight sits in, then the declarations and rules put components under
// Squadrons. It changes nothing a person set: names, CMDB ids and links made by hand stay as they are, and a built-in
// component whose source is gone is removed only if no person or CMDB has touched it.
func (m *Manager) Refresh(ctx context.Context) (RefreshResult, error) {
	var res RefreshResult
	flights, err := m.Sources.Flights(ctx)
	if err != nil {
		return res, err
	}
	images, err := m.Sources.Images(ctx)
	if err != nil {
		return res, err
	}
	now := m.now()
	seen := map[string]bool{}
	put := func(kind, name, ref, flight string) (store.Component, error) {
		id := componentID(kind, ref)
		seen[id] = true
		c, err := m.Store.ComponentByRef(m.Scope, kind, ref)
		if err != nil && !isNotFound(err) {
			return c, err
		}
		if err != nil {
			c = store.Component{ID: id, Kind: kind, Ref: ref, Source: store.SourceBuiltin, Projects: []string{}, Allowed: []string{}}
		}
		c.Name, c.Flight, c.SeenAt, c.UpdatedAt = name, flight, now, now
		res.Components++
		return c, m.Store.UpsertComponent(m.Scope, c)
	}
	for _, f := range flights {
		repo, err := put(store.ComponentRepository, f.Name, f.Name, f.Name)
		if err != nil {
			return res, err
		}
		if f.Unit != "" {
			if err := m.link(repo.ID, f.Unit, "builtin", &res); err != nil {
				return res, err
			}
		}
		for _, key := range f.Pipelines {
			file := key
			if file == "" {
				file = "default"
			}
			p, err := put(store.ComponentPipeline, f.Name+" "+file, f.Name+"/"+key, f.Name)
			if err != nil {
				return res, err
			}
			if f.Unit != "" {
				if err := m.link(p.ID, f.Unit, "builtin", &res); err != nil {
					return res, err
				}
			}
		}
	}
	for _, img := range images {
		if _, err := put(store.ComponentImage, img, img, ""); err != nil {
			return res, err
		}
	}
	if err := m.sweep(seen, &res); err != nil {
		return res, err
	}
	d, err := m.applyDeclarations(ctx, flights, &res)
	res.Declared = d
	if err != nil {
		return res, err
	}
	return res, m.applyRules(ctx, flights, &res)
}

func (m *Manager) link(id, project, how string, res *RefreshResult) error {
	before, err := m.Store.HowLinked(m.Scope, id)
	if err != nil {
		return err
	}
	if _, had := before[project]; had {
		return nil
	}
	if err := m.Store.LinkComponent(m.Scope, id, project, how, false); err != nil {
		return err
	}
	res.Linked++
	return nil
}

// sweep removes built-in components nothing mentions any more, when nobody has linked them by hand or given them a
// CMDB id. A component that disappears for a moment (a repository being renamed) comes back at the next refresh.
func (m *Manager) sweep(seen map[string]bool, res *RefreshResult) error {
	all, err := m.Store.Components(m.Scope, "")
	if err != nil {
		return err
	}
	for _, c := range all {
		if seen[c.ID] || c.Source != store.SourceBuiltin || c.CMDBID != "" || len(c.Allowed) > 0 {
			continue
		}
		how, err := m.Store.HowLinked(m.Scope, c.ID)
		if err != nil {
			return err
		}
		manual := false
		for _, h := range how {
			manual = manual || h == "manual"
		}
		if manual {
			continue
		}
		if err := m.Store.DeleteComponent(m.Scope, c.ID); err != nil {
			return err
		}
		res.Removed++
	}
	return nil
}

// ProjectView is a Squadron with its inventory facts and components, for a page.
type ProjectView struct {
	Project    string            `json:"project"`
	Service    store.Service     `json:"service"`
	Components []store.Component `json:"components"`
	Counts     map[string]int    `json:"counts"`
}

// View assembles one Squadron's inventory.
func (m *Manager) View(project string) (ProjectView, error) {
	v := ProjectView{Project: project, Counts: map[string]int{}}
	s, err := m.Store.Service(m.Scope, project)
	if err != nil && !isNotFound(err) {
		return v, err
	}
	if err != nil {
		s = store.Service{Project: project, Source: store.SourceBuiltin}
	}
	v.Service = s
	if v.Components, err = m.Store.Components(m.Scope, project); err != nil {
		return v, err
	}
	for _, c := range v.Components {
		v.Counts[c.Kind]++
	}
	return v, nil
}

// Unassigned lists the components no Squadron holds, by name.
func (m *Manager) Unassigned() ([]store.Component, error) {
	all, err := m.Store.Components(m.Scope, "")
	if err != nil {
		return nil, err
	}
	out := []store.Component{}
	for _, c := range all {
		if len(c.Projects) == 0 {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

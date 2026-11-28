package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// SyncResult says what a sync did.
type SyncResult struct {
	Provider   string         `json:"provider"`
	Services   int            `json:"services"`            // application services read that a Project is bound to
	Available  int            `json:"available"`           // application services read that no Project is bound to yet
	Components int            `json:"components"`          // components read or kept in step
	Created    int            `json:"created"`             // components made from the CMDB's
	Pushed     int            `json:"pushed"`              // components Launchway made in the CMDB
	Conflicts  int            `json:"conflicts"`           // differences found and left alone
	Notes      []string       `json:"notes,omitempty"`     // what went wrong for one record without stopping the others
	Refreshed  *RefreshResult `json:"refreshed,omitempty"` // the built-in refresh that ran first

	same map[string]bool // lower-case names the CMDB holds that an unbound component here also has: not pushed again
}

// Sync brings the inventory in step with the provider in charge. With none (the built-in inventory) it only refreshes
// from what Launchway knows. With one it refreshes, reads application services and their components, and creates in
// the CMDB the components it lacks. It never overwrites a value a person set here or a value it finds changed there:
// the difference is recorded and shown.
func (m *Manager) Sync(ctx context.Context) (SyncResult, error) {
	conn, err := m.Store.Connection(m.Scope)
	if err != nil {
		return SyncResult{}, err
	}
	res := SyncResult{Provider: conn.Provider}
	ref, err := m.Refresh(ctx)
	res.Refreshed = &ref
	if err != nil {
		return res, m.finish(res, err)
	}
	if conn.Provider == "" || conn.Provider == "builtin" {
		return res, m.finish(res, nil)
	}
	if m.Provider == nil {
		return res, m.finish(res, errors.New("no CMDB provider is available on this server"))
	}
	p, err := m.Provider(ctx, conn)
	if err != nil {
		return res, m.finish(res, err)
	}
	remote, err := p.ListApplicationServices(ctx)
	if err != nil {
		return res, m.finish(res, err)
	}
	local, err := m.Store.Services(m.Scope)
	if err != nil {
		return res, m.finish(res, err)
	}
	byCMDB := map[string]store.Service{}
	for _, s := range local {
		if s.CMDBID != "" {
			byCMDB[s.CMDBID] = s
		}
	}
	for _, rs := range remote {
		ls, bound := byCMDB[rs.ID]
		if !bound {
			res.Available++
			continue
		}
		res.Services++
		if err := m.mergeService(ls, rs, &res); err != nil {
			res.Notes = append(res.Notes, fmt.Sprintf("%s: %v", ls.Project, err))
			continue
		}
		if err := m.pullComponents(ctx, p, ls.Project, rs.ID, &res); err != nil {
			res.Notes = append(res.Notes, fmt.Sprintf("%s: components: %v", ls.Project, err))
		}
	}
	m.push(ctx, p, byCMDB, &res)
	return res, m.finish(res, nil)
}

// finish records the outcome and returns err.
func (m *Manager) finish(res SyncResult, err error) error {
	status, text := "ok", ""
	if err != nil {
		status, text = "failed", err.Error()
	} else if len(res.Notes) > 0 || res.Conflicts > 0 {
		status = "partial"
	}
	counts, _ := json.Marshal(res)
	if e := m.Store.RecordSync(m.Scope, m.now(), status, text, string(counts)); e != nil && err == nil {
		return e
	}
	return err
}

func (m *Manager) conflict(entity, key, field, ours, theirs string, res *SyncResult) error {
	res.Conflicts++
	return m.Store.AddConflict(m.Scope, store.Conflict{ID: m.NewID("dif"), Entity: entity, Key: key, Field: field, Ours: ours, Theirs: theirs, FoundAt: m.now()})
}

// take decides one field: the CMDB's value is taken when the record is the CMDB's or has nothing there yet; a
// different value a person set stays, and the difference is recorded.
func (m *Manager) take(cur *string, theirs, entity, key, field string, mine bool, res *SyncResult) error {
	if *cur == theirs || theirs == "" {
		return nil
	}
	if mine && *cur != "" {
		return m.conflict(entity, key, field, *cur, theirs, res)
	}
	*cur = theirs
	return nil
}

func (m *Manager) mergeService(ls store.Service, rs AppService, res *SyncResult) error {
	mine := ls.Source != store.SourceCMDB
	next := ls
	for _, f := range []struct {
		cur    *string
		theirs string
		field  string
	}{{&next.Owner, rs.Owner, "owner"}, {&next.SupportGroup, rs.SupportGroup, "support_group"},
		{&next.BusinessApplication, rs.BusinessApplication, "business_application"}, {&next.Organization, rs.Organization, "organization"}} {
		if err := m.take(f.cur, f.theirs, "service", ls.Project, f.field, mine, res); err != nil {
			return err
		}
	}
	switch {
	case rs.PCIScope && !next.PCIScope:
		next.PCIScope = true // the stricter value wins without a person having to agree
	case !rs.PCIScope && next.PCIScope && !mine:
		next.PCIScope = false
	case !rs.PCIScope && next.PCIScope && mine:
		if err := m.conflict("service", ls.Project, "pci_scope", "true", "false", res); err != nil {
			return err
		}
	}
	if ls.Source == "" || ls.Source == store.SourceBuiltin {
		next.Source = store.SourceCMDB
	}
	if next != ls {
		next.UpdatedAt = m.now()
		if err := m.Store.UpsertService(m.Scope, next); err != nil {
			return err
		}
	}
	if rs.BusinessApplication != "" {
		return m.mergeBusinessApp(rs, res)
	}
	return nil
}

func (m *Manager) mergeBusinessApp(rs AppService, res *SyncResult) error {
	name := Slug(rs.BusinessApplication)
	if name == "" {
		return nil
	}
	apps, err := m.Store.BusinessApps(m.Scope)
	if err != nil {
		return err
	}
	cur := store.BusinessApp{Name: name, DisplayName: rs.BusinessApplication, Source: store.SourceCMDB}
	for _, a := range apps {
		if a.Name == name {
			cur = a
		}
	}
	mine := cur.Source != store.SourceCMDB
	before := cur
	if err := m.take(&cur.BusinessOwner, rs.BusinessOwner, "business_application", name, "business_owner", mine, res); err != nil {
		return err
	}
	if cur == before && before.UpdatedAt != 0 {
		return nil
	}
	cur.UpdatedAt = m.now()
	return m.Store.UpsertBusinessApp(m.Scope, cur)
}

func (m *Manager) pullComponents(ctx context.Context, p Provider, project, serviceID string, res *SyncResult) error {
	comps, err := p.ListComponents(ctx, serviceID)
	if err != nil {
		return err
	}
	all, err := m.Store.Components(m.Scope, "")
	if err != nil {
		return err
	}
	// A component here is matched to the CMDB's by the CMDB id and by nothing else: a name is no proof that two things
	// are one, and the name of a repository is chosen by whoever makes it.
	byCMDB, byName := map[string]store.Component{}, map[string]store.Component{}
	for _, c := range all {
		if c.CMDBID != "" {
			byCMDB[c.CMDBID] = c
		} else if c.Kind == store.ComponentRepository {
			byName[strings.ToLower(c.Name)] = c
		}
	}
	if res.same == nil {
		res.same = map[string]bool{}
	}
	for _, rc := range comps {
		res.Components++
		c, found := byCMDB[rc.ID]
		if !found {
			if local, ok := byName[strings.ToLower(rc.Name)]; ok {
				res.same[strings.ToLower(rc.Name)] = true
				if err := m.conflict("component", local.ID, "cmdb_id", "", rc.ID, res); err != nil {
					return err
				}
				continue // a person decides whether they are one thing, by giving the component the CMDB id
			}
		}
		if !found {
			kind := rc.Kind
			if kind != store.ComponentPipeline && kind != store.ComponentImage {
				kind = store.ComponentRepository
			}
			c = store.Component{ID: componentID(kind, "cmdb:"+rc.ID), Kind: kind, Name: rc.Name, Ref: "cmdb:" + rc.ID, Source: store.SourceCMDB, Projects: []string{}, Allowed: []string{}}
			res.Created++
		}
		c.CMDBID, c.UpdatedAt = rc.ID, m.now()
		if c.Name != rc.Name && rc.Name != "" {
			if c.Source == store.SourceCMDB {
				c.Name = rc.Name
			} else if err := m.conflict("component", c.ID, "name", c.Name, rc.Name, res); err != nil {
				return err
			}
		}
		if err := m.Store.UpsertComponent(m.Scope, c); err != nil {
			return err
		}
		if err := m.Store.LinkComponent(m.Scope, c.ID, project, "cmdb", false); err != nil {
			return err
		}
	}
	return nil
}

// push makes, in the CMDB, the components Launchway has under a bound Project and the CMDB lacks. It only adds, and it
// pushes only what is confirmed (counted under the Project) and not already there under another id.
func (m *Manager) push(ctx context.Context, p Provider, byCMDB map[string]store.Service, res *SyncResult) {
	for _, svc := range byCMDB {
		comps, err := m.Store.Components(m.Scope, svc.Project)
		if err != nil {
			res.Notes = append(res.Notes, "pushing: "+err.Error())
			continue
		}
		for _, c := range comps {
			if c.CMDBID != "" || c.Source == store.SourceCMDB || res.same[strings.ToLower(c.Name)] || c.HomeProject != svc.Project {
				continue
			}
			made, err := p.UpsertComponent(ctx, Comp{Name: c.Name, Kind: c.Kind, ServiceID: svc.CMDBID})
			if err == nil {
				err = p.Link(ctx, svc.CMDBID, made.ID)
			}
			if err != nil {
				res.Notes = append(res.Notes, fmt.Sprintf("pushing %s: %v", c.Name, err))
				continue
			}
			c.CMDBID, c.UpdatedAt = made.ID, m.now()
			if err := m.Store.UpsertComponent(m.Scope, c); err != nil {
				res.Notes = append(res.Notes, fmt.Sprintf("pushing %s: %v", c.Name, err))
				continue
			}
			res.Pushed++
		}
	}
}

// orderedHome lists a component's Projects with its home first.
func orderedHome(c store.Component) []string {
	out := []string{}
	if c.HomeProject != "" {
		out = append(out, c.HomeProject)
	}
	for _, p := range c.Projects {
		if p != c.HomeProject {
			out = append(out, p)
		}
	}
	return out
}

// ImportService makes a Project for an application service read from the CMDB and binds it. The Project's name is
// made from the service's name, or is the one given.
func (m *Manager) ImportService(ctx context.Context, cmdbID, name string) (string, error) {
	conn, err := m.Store.Connection(m.Scope)
	if err != nil {
		return "", err
	}
	if conn.Provider == "builtin" || conn.Provider == "" || m.Provider == nil {
		return "", errors.New("connect a CMDB first")
	}
	p, err := m.Provider(ctx, conn)
	if err != nil {
		return "", err
	}
	rs, err := p.GetApplicationService(ctx, cmdbID)
	if err != nil {
		return "", err
	}
	if rs == nil {
		return "", fmt.Errorf("the CMDB has no application service %s", cmdbID)
	}
	if name == "" {
		name = Slug(rs.Name)
	}
	if name == "" {
		return "", errors.New("give the Project a name: the service's name has no letters or digits")
	}
	local, err := m.Store.Services(m.Scope)
	if err != nil {
		return "", err
	}
	for _, s := range local {
		if s.CMDBID == cmdbID {
			return s.Project, nil // already bound
		}
	}
	if m.NewProject != nil {
		if err := m.NewProject(ctx, name, rs.Name); err != nil {
			return "", err
		}
	}
	s := store.Service{Project: name, Owner: rs.Owner, SupportGroup: rs.SupportGroup, BusinessApplication: rs.BusinessApplication,
		CMDBID: cmdbID, PCIScope: rs.PCIScope, Organization: rs.Organization, Source: store.SourceCMDB, UpdatedAt: m.now()}
	if err := m.Store.UpsertService(m.Scope, s); err != nil {
		return "", err
	}
	var res SyncResult
	if rs.BusinessApplication != "" {
		if err := m.mergeBusinessApp(*rs, &res); err != nil {
			return name, err
		}
	}
	return name, m.pullComponents(ctx, p, name, cmdbID, &res)
}

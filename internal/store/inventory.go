package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
)

// Inventory is the store of the inventory of Projects. Every method takes the Scope of the Base it is for.
type Inventory struct{ env *Env }

// NewInventory returns the inventory store on the environment.
func NewInventory(env *Env) *Inventory { return &Inventory{env: env} }

// ---- business applications ----

// UpsertBusinessApp adds or changes a business application.
func (i *Inventory) UpsertBusinessApp(sc Scope, a BusinessApp) error {
	return i.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO business_applications(base_id, name, display_name, business_owner, cmdb_id, source, updated_at) VALUES(?,?,?,?,?,?,?)
			ON CONFLICT (base_id, name) DO UPDATE SET display_name = excluded.display_name, business_owner = excluded.business_owner, cmdb_id = excluded.cmdb_id, source = excluded.source, updated_at = excluded.updated_at`,
			q.Base(), a.Name, a.DisplayName, a.BusinessOwner, a.CMDBID, a.Source, a.UpdatedAt)
		return err
	})
}

// BusinessApps lists the business applications by name.
func (i *Inventory) BusinessApps(sc Scope) ([]BusinessApp, error) {
	out := []BusinessApp{}
	err := i.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT name, display_name, business_owner, cmdb_id, source, updated_at FROM business_applications WHERE base_id = ? ORDER BY name`, q.Base())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a BusinessApp
			if err := rows.Scan(&a.Name, &a.DisplayName, &a.BusinessOwner, &a.CMDBID, &a.Source, &a.UpdatedAt); err != nil {
				return err
			}
			out = append(out, a)
		}
		return rows.Err()
	})
	return out, err
}

// ---- Projects as application services ----

// UpsertService writes the application-service facts of a Project.
func (i *Inventory) UpsertService(sc Scope, s Service) error {
	return i.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO project_services(base_id, project, owner, support_group, business_application, cmdb_id, pci_scope, organization, source, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT (base_id, project) DO UPDATE SET owner = excluded.owner, support_group = excluded.support_group, business_application = excluded.business_application,
			cmdb_id = excluded.cmdb_id, pci_scope = excluded.pci_scope, organization = excluded.organization, source = excluded.source, updated_at = excluded.updated_at`,
			q.Base(), s.Project, s.Owner, s.SupportGroup, s.BusinessApplication, s.CMDBID, b2i(s.PCIScope), s.Organization, s.Source, s.UpdatedAt)
		return err
	})
}

const serviceCols = `project, owner, support_group, business_application, cmdb_id, pci_scope, organization, source, updated_at`

func scanService(sc interface{ Scan(...any) error }) (Service, error) {
	var s Service
	var pci int
	err := sc.Scan(&s.Project, &s.Owner, &s.SupportGroup, &s.BusinessApplication, &s.CMDBID, &pci, &s.Organization, &s.Source, &s.UpdatedAt)
	s.PCIScope = pci != 0
	return s, err
}

// Services lists every Project that has application-service facts.
func (i *Inventory) Services(sc Scope) ([]Service, error) {
	out := []Service{}
	err := i.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+serviceCols+` FROM project_services WHERE base_id = ? ORDER BY project`, q.Base())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			s, err := scanService(rows)
			if err != nil {
				return err
			}
			out = append(out, s)
		}
		return rows.Err()
	})
	return out, err
}

// Service finds one Project's facts; ErrNotFound if none were written.
func (i *Inventory) Service(sc Scope, project string) (Service, error) {
	var s Service
	err := i.env.Do(sc, false, func(q *Q) error {
		var err error
		s, err = scanService(q.QueryRow(`SELECT `+serviceCols+` FROM project_services WHERE base_id = ? AND project = ?`, q.Base(), project))
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return s, notFound("project " + project)
	}
	return s, err
}

// ---- components ----

const componentCols = `id, kind, name, ref, flight, home_project, cmdb_id, source, seen_at, updated_at`

func scanComponent(sc interface{ Scan(...any) error }) (Component, error) {
	var c Component
	err := sc.Scan(&c.ID, &c.Kind, &c.Name, &c.Ref, &c.Flight, &c.HomeProject, &c.CMDBID, &c.Source, &c.SeenAt, &c.UpdatedAt)
	c.Projects, c.Allowed = []string{}, []string{}
	return c, err
}

// UpsertComponent adds a component, or changes the one with the same id.
func (i *Inventory) UpsertComponent(sc Scope, c Component) error {
	return i.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO components(base_id, id, kind, name, ref, flight, home_project, cmdb_id, source, seen_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT (base_id, id) DO UPDATE SET kind = excluded.kind, name = excluded.name, ref = excluded.ref, flight = excluded.flight, home_project = excluded.home_project,
			cmdb_id = excluded.cmdb_id, source = excluded.source, seen_at = excluded.seen_at, updated_at = excluded.updated_at`,
			q.Base(), c.ID, c.Kind, c.Name, c.Ref, c.Flight, c.HomeProject, c.CMDBID, c.Source, c.SeenAt, c.UpdatedAt)
		return err
	})
}

// Components lists the components with their Projects and allowed environments; project limits it to one Project.
func (i *Inventory) Components(sc Scope, project string) ([]Component, error) {
	out := []Component{}
	err := i.env.Do(sc, false, func(q *Q) error {
		query, args := `SELECT `+componentCols+` FROM components WHERE base_id = ? ORDER BY kind, name`, []any{q.Base()}
		if project != "" {
			query = `SELECT c.id, c.kind, c.name, c.ref, c.flight, c.home_project, c.cmdb_id, c.source, c.seen_at, c.updated_at FROM components c
				JOIN component_projects p ON p.base_id = c.base_id AND p.component_id = c.id WHERE c.base_id = ? AND p.project = ? AND p.how <> 'excluded' AND p.how NOT LIKE 'pending%' ORDER BY c.kind, c.name`
			args = append(args, project)
		}
		rows, err := q.Query(query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanComponent(rows)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return i.fillComponents(q, out)
	})
	return out, err
}

func (i *Inventory) fillComponents(q *Q, cs []Component) error {
	idx := map[string]int{}
	for n := range cs {
		idx[cs[n].ID] = n
	}
	pr, err := q.Query(`SELECT component_id, project FROM component_projects WHERE base_id = ? AND how <> 'excluded' AND how NOT LIKE 'pending%' ORDER BY project`, q.Base())
	if err != nil {
		return err
	}
	for pr.Next() {
		var id, p string
		if err := pr.Scan(&id, &p); err != nil {
			pr.Close()
			return err
		}
		if n, ok := idx[id]; ok {
			cs[n].Projects = append(cs[n].Projects, p)
		}
	}
	pr.Close()
	er, err := q.Query(`SELECT component_id, environment FROM component_environments WHERE base_id = ? ORDER BY environment`, q.Base())
	if err != nil {
		return err
	}
	defer er.Close()
	for er.Next() {
		var id, e string
		if err := er.Scan(&id, &e); err != nil {
			return err
		}
		if n, ok := idx[id]; ok {
			cs[n].Allowed = append(cs[n].Allowed, e)
		}
	}
	return er.Err()
}

// Component finds one by id.
func (i *Inventory) Component(sc Scope, id string) (Component, error) {
	var c Component
	err := i.env.Do(sc, false, func(q *Q) error {
		var err error
		c, err = scanComponent(q.QueryRow(`SELECT `+componentCols+` FROM components WHERE base_id = ? AND id = ?`, q.Base(), id))
		if err != nil {
			return err
		}
		one := []Component{c}
		if err := i.fillComponents(q, one); err != nil {
			return err
		}
		c = one[0]
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return c, notFound("component " + id)
	}
	return c, err
}

// ComponentByRef finds a component by kind and reference; ErrNotFound if there is none.
func (i *Inventory) ComponentByRef(sc Scope, kind, ref string) (Component, error) {
	var c Component
	err := i.env.Do(sc, false, func(q *Q) error {
		var err error
		c, err = scanComponent(q.QueryRow(`SELECT `+componentCols+` FROM components WHERE base_id = ? AND kind = ? AND ref = ?`, q.Base(), kind, ref))
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return c, notFound("component " + ref)
	}
	return c, err
}

// DeleteComponent removes a component with its links and rules.
func (i *Inventory) DeleteComponent(sc Scope, id string) error {
	return i.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`DELETE FROM components WHERE base_id = ? AND id = ?`, q.Base(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return notFound("component " + id)
		}
		for _, t := range []string{
			`DELETE FROM component_projects WHERE base_id = ? AND component_id = ?`,
			`DELETE FROM component_environments WHERE base_id = ? AND component_id = ?`,
		} {
			if _, err := q.Exec(t, q.Base(), id); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---- links between components and Projects ----

// LinkComponent puts a component under a Project; how says why. A person (manual) or a trusted source (builtin, from
// the Squadron layout an administrator made, or cmdb, from the provider in charge) is counted at once. A link a
// repository's own file or a rule makes (file, rule) is only proposed: it is kept as pending and counts nothing until
// ConfirmLink, because the file is written by whoever can push to the repository. With home, the Project becomes the
// component's home. A link that exists is kept as it is unless a person asks (how manual).
func (i *Inventory) LinkComponent(sc Scope, id, project, how string, home bool) error {
	if how == "file" || how == "rule" {
		how, home = "pending:"+how, false
	}
	return i.env.Do(sc, true, func(q *Q) error {
		var n int
		if err := q.QueryRow(`SELECT COUNT(*) FROM components WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return notFound("component " + id)
		}
		if _, err := q.Exec(`INSERT INTO component_projects(base_id, component_id, project, how) VALUES(?,?,?,?)
			ON CONFLICT (base_id, component_id, project) DO UPDATE SET how = CASE
				WHEN excluded.how = 'manual' THEN 'manual'
				WHEN excluded.how IN ('builtin', 'cmdb') AND component_projects.how LIKE 'pending%' THEN excluded.how
				ELSE component_projects.how END`,
			q.Base(), id, project, how); err != nil {
			return err
		}
		var now string
		if err := q.QueryRow(`SELECT how FROM component_projects WHERE base_id = ? AND component_id = ? AND project = ?`, q.Base(), id, project).Scan(&now); err != nil {
			return err
		}
		if now == "excluded" || strings.HasPrefix(now, "pending") {
			return nil
		}
		if home {
			_, err := q.Exec(`UPDATE components SET home_project = ? WHERE base_id = ? AND id = ?`, project, q.Base(), id)
			return err
		}
		_, err := q.Exec(`UPDATE components SET home_project = ? WHERE base_id = ? AND id = ? AND home_project = ''`, project, q.Base(), id)
		return err
	})
}

// ConfirmLink counts a proposed link: the Project's owner or an administrator agreed that the component is theirs.
func (i *Inventory) ConfirmLink(sc Scope, id, project string) error {
	return i.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE component_projects SET how = 'confirmed' WHERE base_id = ? AND component_id = ? AND project = ? AND how LIKE 'pending%'`, q.Base(), id, project)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return notFound("a proposed link of " + id + " to " + project)
		}
		_, err = q.Exec(`UPDATE components SET home_project = ? WHERE base_id = ? AND id = ? AND home_project = ''`, project, q.Base(), id)
		return err
	})
}

// PendingLink is a proposed link that waits for confirmation.
type PendingLink struct {
	Component Component `json:"component"`
	Project   string    `json:"project"`
	Why       string    `json:"why"` // file or rule
}

// PendingLinks lists the proposed links to a Project (every Project when it is empty).
func (i *Inventory) PendingLinks(sc Scope, project string) ([]PendingLink, error) {
	out := []PendingLink{}
	err := i.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT c.id, c.kind, c.name, c.ref, c.flight, c.home_project, c.cmdb_id, c.source, c.seen_at, c.updated_at, p.project, p.how FROM components c
			JOIN component_projects p ON p.base_id = c.base_id AND p.component_id = c.id WHERE c.base_id = ? AND p.how LIKE 'pending%' AND (? = '' OR p.project = ?) ORDER BY p.project, c.name`,
			q.Base(), project, project)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c Component
			var pl PendingLink
			var how string
			if err := rows.Scan(&c.ID, &c.Kind, &c.Name, &c.Ref, &c.Flight, &c.HomeProject, &c.CMDBID, &c.Source, &c.SeenAt, &c.UpdatedAt, &pl.Project, &how); err != nil {
				return err
			}
			c.Projects, c.Allowed = []string{}, []string{}
			pl.Component, pl.Why = c, strings.TrimPrefix(how, "pending:")
			out = append(out, pl)
		}
		return rows.Err()
	})
	return out, err
}

// ComponentByCMDB finds the component that holds a CMDB id; ErrNotFound if none does.
func (i *Inventory) ComponentByCMDB(sc Scope, cmdbID string) (Component, error) {
	var c Component
	err := i.env.Do(sc, false, func(q *Q) error {
		var err error
		c, err = scanComponent(q.QueryRow(`SELECT `+componentCols+` FROM components WHERE base_id = ? AND cmdb_id = ?`, q.Base(), cmdbID))
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return c, notFound("component with the CMDB id " + cmdbID)
	}
	return c, err
}

// UnlinkComponent takes a component out of a Project. The row stays, marked excluded, so that a rule or a file does not
// put it back; only a person linking it again does. If it was the home, the next Project (by name) becomes home, or none.
func (i *Inventory) UnlinkComponent(sc Scope, id, project string) error {
	return i.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`UPDATE component_projects SET how = 'excluded' WHERE base_id = ? AND component_id = ? AND project = ? AND how <> 'excluded'`, q.Base(), id, project)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return notFound("component " + id + " in project " + project)
		}
		var home string
		if err := q.QueryRow(`SELECT home_project FROM components WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&home); err != nil {
			return err
		}
		if home != project {
			return nil
		}
		var next sql.NullString
		err = q.QueryRow(`SELECT MIN(project) FROM component_projects WHERE base_id = ? AND component_id = ? AND how <> 'excluded' AND how NOT LIKE 'pending%'`, q.Base(), id).Scan(&next)
		if err != nil {
			return err
		}
		_, err = q.Exec(`UPDATE components SET home_project = ? WHERE base_id = ? AND id = ?`, next.String, q.Base(), id)
		return err
	})
}

// HowLinked says how a component came to be under each Project (manual, rule, file, cmdb, builtin).
func (i *Inventory) HowLinked(sc Scope, id string) (map[string]string, error) {
	out := map[string]string{}
	err := i.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT project, how FROM component_projects WHERE base_id = ? AND component_id = ?`, q.Base(), id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p, h string
			if err := rows.Scan(&p, &h); err != nil {
				return err
			}
			out[p] = h
		}
		return rows.Err()
	})
	return out, err
}

// ---- allowed-to-deploy ----

// SetAllowedEnvironments replaces the environments a component may deploy to; none removes the limit.
func (i *Inventory) SetAllowedEnvironments(sc Scope, id string, envs []string) error {
	return i.env.Do(sc, true, func(q *Q) error {
		var n int
		if err := q.QueryRow(`SELECT COUNT(*) FROM components WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return notFound("component " + id)
		}
		if _, err := q.Exec(`DELETE FROM component_environments WHERE base_id = ? AND component_id = ?`, q.Base(), id); err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, e := range envs {
			if e == "" || seen[e] {
				continue
			}
			seen[e] = true
			if _, err := q.Exec(`INSERT INTO component_environments(base_id, component_id, environment) VALUES(?,?,?)`, q.Base(), id, e); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeployRefusal says why a Launch of the Repository to the environment is not allowed, or "". Only components that have
// at least one rule are limited; with no rules in the Base it asks nothing more than one count.
func (i *Inventory) DeployRefusal(sc Scope, flight, environment string) (string, error) {
	var why string
	err := i.env.Do(sc, false, func(q *Q) error {
		var rules int
		if err := q.QueryRow(`SELECT COUNT(*) FROM component_environments WHERE base_id = ?`, q.Base()).Scan(&rules); err != nil || rules == 0 {
			return err
		}
		rows, err := q.Query(`SELECT c.name, c.kind, e.environment FROM components c JOIN component_environments e ON e.base_id = c.base_id AND e.component_id = c.id
			WHERE c.base_id = ? AND (c.flight = ? OR (c.kind = 'repository' AND c.ref = ?)) ORDER BY c.kind, c.name, e.environment`, q.Base(), flight, flight)
		if err != nil {
			return err
		}
		defer rows.Close()
		allowed, names := map[string][]string{}, []string{}
		for rows.Next() {
			var name, kind, env string
			if err := rows.Scan(&name, &kind, &env); err != nil {
				return err
			}
			key := kind + " " + name
			if _, ok := allowed[key]; !ok {
				names = append(names, key)
			}
			allowed[key] = append(allowed[key], env)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, k := range names {
			ok := false
			for _, e := range allowed[k] {
				if m, _ := path.Match(e, environment); m {
					ok = true
				}
			}
			if !ok {
				why = fmt.Sprintf("the %s may launch only to %s, and %s is not one of them; change the allowed environments in the Project's inventory to launch there",
					k, strings.Join(allowed[k], ", "), environment)
				return nil
			}
		}
		return nil
	})
	return why, err
}

// ---- assignment rules ----

// AddRule adds an assignment rule.
func (i *Inventory) AddRule(sc Scope, r Rule) error {
	return i.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO assignment_rules(base_id, id, kind, pattern, project, created_by, created_at) VALUES(?,?,?,?,?,?,?)`,
			q.Base(), r.ID, r.Kind, r.Pattern, r.Project, r.CreatedBy, r.CreatedAt)
		return err
	})
}

// Rules lists the assignment rules, oldest first.
func (i *Inventory) Rules(sc Scope) ([]Rule, error) {
	out := []Rule{}
	err := i.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT id, kind, pattern, project, created_by, created_at FROM assignment_rules WHERE base_id = ? ORDER BY created_at, id`, q.Base())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r Rule
			if err := rows.Scan(&r.ID, &r.Kind, &r.Pattern, &r.Project, &r.CreatedBy, &r.CreatedAt); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// DeleteRule removes a rule.
func (i *Inventory) DeleteRule(sc Scope, id string) error {
	return i.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`DELETE FROM assignment_rules WHERE base_id = ? AND id = ?`, q.Base(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return notFound("rule " + id)
		}
		return nil
	})
}

// SortedProjects returns the Projects that have facts or components, by name (the union).
func (i *Inventory) SortedProjects(sc Scope) ([]string, error) {
	set := map[string]bool{}
	err := i.env.Do(sc, false, func(q *Q) error {
		for _, t := range []string{
			`SELECT project FROM project_services WHERE base_id = ?`,
			`SELECT DISTINCT project FROM component_projects WHERE base_id = ? AND how <> 'excluded' AND how NOT LIKE 'pending%'`,
		} {
			rows, err := q.Query(t, q.Base())
			if err != nil {
				return err
			}
			for rows.Next() {
				var p string
				if err := rows.Scan(&p); err != nil {
					rows.Close()
					return err
				}
				set[p] = true
			}
			rows.Close()
		}
		return nil
	})
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, err
}

// FlightProject says which Project a Repository launches for, and which component stands for it: the home Project of
// the Repository's component, and "" if it sits under none. A Repository the inventory does not know answers "", "".
func (i *Inventory) FlightProject(sc Scope, flight string) (project, componentID string, err error) {
	err = i.env.Do(sc, false, func(q *Q) error {
		e := q.QueryRow(`SELECT id, home_project FROM components WHERE base_id = ? AND kind = 'repository' AND ref = ?`, q.Base(), flight).Scan(&componentID, &project)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		return e
	})
	return project, componentID, err
}

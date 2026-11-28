package store

import (
	"database/sql"
	"errors"
	"strings"
)

// Incident records (docs/guide/incidents.md). Every row belongs to one Base.

// The states of an incident, and where one came from.
const (
	IncidentOpen      = "open"
	IncidentMitigated = "mitigated"
	IncidentResolved  = "resolved"

	IncidentFromVerification = "verification"
	IncidentFromWatch        = "watch"
	IncidentFromAlert        = "alert"
	IncidentFromManual       = "manual"

	LinkSuggested = "suggested"
	LinkConfirmed = "confirmed"
	LinkDismissed = "dismissed"
)

// IncidentRecord is an incident.
type IncidentRecord struct {
	ID           string `json:"id"`
	ExternalID   string `json:"external_id,omitempty"`
	Provider     string `json:"provider"`
	Project      string `json:"project,omitempty"`
	Repository   string `json:"repository,omitempty"`
	ComponentID  string `json:"component_id,omitempty"`
	Environment  string `json:"environment,omitempty"`
	Service      string `json:"service,omitempty"`
	Title        string `json:"title"`
	Detail       string `json:"detail,omitempty"`
	Severity     string `json:"severity,omitempty"` // P1 to P4
	State        string `json:"state"`
	Draft        bool   `json:"draft"` // opened by a signal nobody has confirmed yet
	Source       string `json:"source"`
	RunID        string `json:"run_id,omitempty"`
	DeploymentID string `json:"deployment_id,omitempty"`
	ChangeID     string `json:"change_id,omitempty"` // the change a person (or the rules, for a verification's own incident) tied it to
	OpenedAt     int64  `json:"opened_at"`
	MitigatedAt  int64  `json:"mitigated_at,omitempty"`
	ResolvedAt   int64  `json:"resolved_at,omitempty"`
	UpdatedAt    int64  `json:"updated_at"`
	CreatedBy    string `json:"created_by,omitempty"`
}

// IncidentLink is a change suggested, or confirmed, as the cause of an incident.
type IncidentLink struct {
	ChangeID  string `json:"change_id"`
	Score     int    `json:"score"`
	Strong    bool   `json:"strong"`
	Reason    string `json:"reason"`
	State     string `json:"state"`
	DecidedBy string `json:"decided_by,omitempty"`
	DecidedAt int64  `json:"decided_at,omitempty"`
}

// IncidentFilter narrows a list of incidents; empty fields do not.
type IncidentFilter struct {
	Project      string
	Repositories []string // only these Repositories' (nil: any)
	State        string
	Open         bool // not resolved
	Drafts       bool // only drafts
	Since        int64
	Until        int64
	Limit        int
}

// Incidents is the store of incident records.
type Incidents struct{ env *Env }

// NewIncidents returns the incident store on the environment.
func NewIncidents(env *Env) *Incidents { return &Incidents{env: env} }

const incidentCols = `id, external_id, provider, project, repository, component_id, environment, service, title, detail, severity, state, draft, source,
	run_id, deployment_id, change_id, opened_at, mitigated_at, resolved_at, updated_at, created_by`

func scanIncident(r Row) (IncidentRecord, error) {
	var n IncidentRecord
	var draft int
	err := r.Scan(&n.ID, &n.ExternalID, &n.Provider, &n.Project, &n.Repository, &n.ComponentID, &n.Environment, &n.Service, &n.Title, &n.Detail, &n.Severity,
		&n.State, &draft, &n.Source, &n.RunID, &n.DeploymentID, &n.ChangeID, &n.OpenedAt, &n.MitigatedAt, &n.ResolvedAt, &n.UpdatedAt, &n.CreatedBy)
	n.Draft = draft != 0
	return n, err
}

func (n *IncidentRecord) defaults() {
	if n.Provider == "" {
		n.Provider = ChangeProviderBuiltin
	}
	if n.State == "" {
		n.State = IncidentOpen
	}
	if n.Source == "" {
		n.Source = IncidentFromManual
	}
	if n.UpdatedAt == 0 {
		n.UpdatedAt = n.OpenedAt
	}
}

// Insert adds an incident. It reports false, and changes nothing, when one with that id is already there.
func (s *Incidents) Insert(sc Scope, n IncidentRecord) (bool, error) {
	n.defaults()
	inserted := false
	err := s.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`INSERT INTO incidents(base_id, `+incidentCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT (base_id, id) DO NOTHING`,
			q.Base(), n.ID, n.ExternalID, n.Provider, n.Project, n.Repository, n.ComponentID, n.Environment, n.Service, n.Title, n.Detail, n.Severity, n.State,
			b2i(n.Draft), n.Source, n.RunID, n.DeploymentID, n.ChangeID, n.OpenedAt, n.MitigatedAt, n.ResolvedAt, n.UpdatedAt, n.CreatedBy)
		if err != nil {
			return err
		}
		c, _ := res.RowsAffected()
		inserted = c > 0
		return nil
	})
	return inserted, err
}

// Get returns one incident.
func (s *Incidents) Get(sc Scope, id string) (IncidentRecord, error) {
	var n IncidentRecord
	err := s.env.Do(sc, false, func(q *Q) error {
		var err error
		n, err = scanIncident(q.QueryRow(`SELECT `+incidentCols+` FROM incidents WHERE base_id = ? AND id = ?`, q.Base(), id))
		if errors.Is(err, sql.ErrNoRows) {
			return notFound("incident " + id)
		}
		return err
	})
	return n, err
}

// OpenForDeployment returns the incident of a deployment that is not resolved, newest first; ErrNotFound if none.
func (s *Incidents) OpenForDeployment(sc Scope, deploymentID string) (IncidentRecord, error) {
	var n IncidentRecord
	err := s.env.Do(sc, false, func(q *Q) error {
		var err error
		n, err = scanIncident(q.QueryRow(`SELECT `+incidentCols+` FROM incidents WHERE base_id = ? AND deployment_id = ? AND state <> 'resolved'
			ORDER BY opened_at, id LIMIT 1`, q.Base(), deploymentID))
		if errors.Is(err, sql.ErrNoRows) {
			return notFound("incident for " + deploymentID)
		}
		return err
	})
	return n, err
}

// List lists incidents, newest first.
func (s *Incidents) List(sc Scope, f IncidentFilter) ([]IncidentRecord, error) {
	out := []IncidentRecord{}
	err := s.env.Do(sc, false, func(q *Q) error {
		where, args := []string{}, []any{q.Base()}
		if f.Project != "" {
			where, args = append(where, "project = ?"), append(args, f.Project)
		}
		if f.Repositories != nil {
			if len(f.Repositories) == 0 {
				return nil
			}
			where = append(where, "repository IN ("+strings.TrimSuffix(strings.Repeat("?,", len(f.Repositories)), ",")+")")
			for _, r := range f.Repositories {
				args = append(args, r)
			}
		}
		if f.State != "" {
			where, args = append(where, "state = ?"), append(args, f.State)
		}
		if f.Open {
			where = append(where, "state <> 'resolved'")
		}
		if f.Drafts {
			where = append(where, "draft = 1")
		}
		if f.Since > 0 {
			where, args = append(where, "opened_at >= ?"), append(args, f.Since)
		}
		if f.Until > 0 {
			where, args = append(where, "opened_at < ?"), append(args, f.Until)
		}
		limit := f.Limit
		if limit <= 0 || limit > 1000 {
			limit = 200
		}
		extra := ""
		if len(where) > 0 {
			extra = " AND " + strings.Join(where, " AND ")
		}
		rows, err := q.Query(`SELECT `+incidentCols+` FROM incidents WHERE base_id = ?`+extra+` ORDER BY opened_at DESC, id LIMIT `+itoa(limit), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			n, err := scanIncident(rows)
			if err != nil {
				return err
			}
			out = append(out, n)
		}
		return rows.Err()
	})
	return out, err
}

// Update reads an incident, lets fn change it, and writes it back in one transaction. UpdatedAt becomes at.
func (s *Incidents) Update(sc Scope, id string, at int64, fn func(n *IncidentRecord) error) (IncidentRecord, error) {
	var out IncidentRecord
	err := s.env.Do(sc, true, func(q *Q) error {
		n, err := scanIncident(q.QueryRow(`SELECT `+incidentCols+` FROM incidents WHERE base_id = ? AND id = ?`, q.Base(), id))
		if errors.Is(err, sql.ErrNoRows) {
			return notFound("incident " + id)
		}
		if err != nil {
			return err
		}
		if err := fn(&n); err != nil {
			return err
		}
		n.UpdatedAt = at
		if _, err := q.Exec(`UPDATE incidents SET external_id = ?, project = ?, repository = ?, component_id = ?, environment = ?, service = ?, title = ?, detail = ?,
				severity = ?, state = ?, draft = ?, deployment_id = ?, change_id = ?, mitigated_at = ?, resolved_at = ?, updated_at = ?
			WHERE base_id = ? AND id = ?`,
			n.ExternalID, n.Project, n.Repository, n.ComponentID, n.Environment, n.Service, n.Title, n.Detail, n.Severity, n.State, b2i(n.Draft), n.DeploymentID,
			n.ChangeID, n.MitigatedAt, n.ResolvedAt, n.UpdatedAt, q.Base(), id); err != nil {
			return err
		}
		out = n
		return nil
	})
	return out, err
}

// AddEvent appends an entry to an incident's timeline.
func (s *Incidents) AddEvent(sc Scope, id string, ev ChangeEvent) error {
	for try := 0; ; try++ {
		err := s.env.Do(sc, true, func(q *Q) error {
			var seq int
			if err := q.QueryRow(`SELECT COALESCE(MAX(seq), 0) + 1 FROM incident_events WHERE base_id = ? AND incident_id = ?`, q.Base(), id).Scan(&seq); err != nil {
				return err
			}
			if seq > changeEventsMax {
				return nil
			}
			_, err := q.Exec(`INSERT INTO incident_events(base_id, incident_id, seq, at, kind, actor, detail) VALUES(?,?,?,?,?,?,?)`,
				q.Base(), id, seq, ev.At, ev.Kind, ev.Actor, clipText(ev.Detail, 2000))
			return err
		})
		if err != nil && IsConflict(err) && try < 3 {
			continue
		}
		return err
	}
}

// Events lists an incident's timeline in order.
func (s *Incidents) Events(sc Scope, id string) ([]ChangeEvent, error) {
	out := []ChangeEvent{}
	err := s.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT seq, at, kind, actor, detail FROM incident_events WHERE base_id = ? AND incident_id = ? ORDER BY seq`, q.Base(), id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e ChangeEvent
			if err := rows.Scan(&e.Seq, &e.At, &e.Kind, &e.Actor, &e.Detail); err != nil {
				return err
			}
			out = append(out, e)
		}
		return rows.Err()
	})
	return out, err
}

// SetLink adds or changes the link between an incident and a change.
func (s *Incidents) SetLink(sc Scope, incidentID string, l IncidentLink) error {
	return s.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO incident_changes(base_id, incident_id, change_id, score, strong, reason, state, decided_by, decided_at) VALUES(?,?,?,?,?,?,?,?,?)
			ON CONFLICT (base_id, incident_id, change_id) DO UPDATE SET score = excluded.score, strong = excluded.strong, reason = excluded.reason,
				state = excluded.state, decided_by = excluded.decided_by, decided_at = excluded.decided_at`,
			q.Base(), incidentID, l.ChangeID, l.Score, b2i(l.Strong), clipText(l.Reason, 500), l.State, l.DecidedBy, l.DecidedAt)
		return err
	})
}

// Suggest records suggested links without touching one a person has already decided on.
func (s *Incidents) Suggest(sc Scope, incidentID string, ls []IncidentLink) error {
	return s.env.Do(sc, true, func(q *Q) error {
		for _, l := range ls {
			if _, err := q.Exec(`INSERT INTO incident_changes(base_id, incident_id, change_id, score, strong, reason, state, decided_by, decided_at) VALUES(?,?,?,?,?,?,'suggested','',0)
				ON CONFLICT (base_id, incident_id, change_id) DO UPDATE SET score = excluded.score, strong = excluded.strong, reason = excluded.reason
				WHERE incident_changes.state = 'suggested'`,
				q.Base(), incidentID, l.ChangeID, l.Score, b2i(l.Strong), clipText(l.Reason, 500)); err != nil {
				return err
			}
		}
		return nil
	})
}

// Links lists an incident's suggested and decided links, best score first.
func (s *Incidents) Links(sc Scope, incidentID string) ([]IncidentLink, error) {
	out := []IncidentLink{}
	err := s.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT change_id, score, strong, reason, state, decided_by, decided_at FROM incident_changes WHERE base_id = ? AND incident_id = ?
			ORDER BY score DESC, change_id`, q.Base(), incidentID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l IncidentLink
			var strong int
			if err := rows.Scan(&l.ChangeID, &l.Score, &strong, &l.Reason, &l.State, &l.DecidedBy, &l.DecidedAt); err != nil {
				return err
			}
			l.Strong = strong != 0
			out = append(out, l)
		}
		return rows.Err()
	})
	return out, err
}

// RestoreTimes lists, for a Project's incidents (all, if the Project is empty) that were not drafts and opened since the time
// and have been resolved, how long each took to restore, in milliseconds.
func (s *Incidents) RestoreTimes(sc Scope, project string, since int64) ([]int64, error) {
	var out []int64
	err := s.env.Do(sc, false, func(q *Q) error {
		extra, args := "", []any{q.Base(), since}
		if project != "" {
			extra, args = " AND project = ?", append(args, project)
		}
		rows, err := q.Query(`SELECT resolved_at - opened_at FROM incidents WHERE base_id = ? AND draft = 0 AND resolved_at > 0 AND opened_at >= ?`+extra+` ORDER BY opened_at`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d int64
			if err := rows.Scan(&d); err != nil {
				return err
			}
			out = append(out, d)
		}
		return rows.Err()
	})
	return out, err
}

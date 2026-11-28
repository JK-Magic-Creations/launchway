package inventory

import (
	"context"
	"errors"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// provider returns the provider in charge, or nil when the built-in inventory is.
func (m *Manager) provider(ctx context.Context) (Provider, store.Connection, error) {
	conn, err := m.Store.Connection(m.Scope)
	if err != nil || conn.Provider == "" || conn.Provider == "builtin" || m.Provider == nil {
		return nil, conn, err
	}
	p, err := m.Provider(ctx, conn)
	return p, conn, err
}

// RecordChange ties a change record to a Squadron. With file set and a CMDB in charge, Launchway opens the change
// record in the CMDB first and keeps the number it is given; otherwise the number the person typed (or none) is kept.
func (m *Manager) RecordChange(ctx context.Context, c store.ChangeLink, file bool, req ChangeRequest) (store.ChangeLink, error) {
	if strings.TrimSpace(c.Project) == "" {
		return c, errors.New("say which Squadron the change is for")
	}
	if _, err := m.Store.Service(m.Scope, c.Project); err != nil && !isNotFound(err) {
		return c, err
	}
	c.ID, c.CreatedAt, c.Source = m.NewID("chg"), m.now(), store.SourceManual
	if file {
		p, conn, err := m.provider(ctx)
		if err != nil {
			return c, err
		}
		if p == nil {
			return c, errors.New("there is no CMDB to open the change record in: connect one, or give the number of the change record you made")
		}
		svc, err := m.Store.Service(m.Scope, c.Project)
		if err != nil || svc.CMDBID == "" {
			return c, errors.New("the Squadron is not bound to an application service in the CMDB yet")
		}
		req.ServiceID = svc.CMDBID
		if c.ComponentID != "" {
			if comp, err := m.Store.Component(m.Scope, c.ComponentID); err == nil {
				req.ComponentID = comp.CMDBID
			}
		}
		num, err := p.FileChange(ctx, req)
		if err != nil {
			return c, err
		}
		c.ExternalID, c.Source = num, conn.Provider
	}
	return c, m.Store.AddChange(m.Scope, c)
}

// RecordIncident ties an incident to a Squadron, in the same two ways as RecordChange.
func (m *Manager) RecordIncident(ctx context.Context, n store.Incident, file bool) (store.Incident, error) {
	if strings.TrimSpace(n.Project) == "" || strings.TrimSpace(n.Title) == "" {
		return n, errors.New("say which Squadron the incident is for and give it a title")
	}
	n.ID, n.Source = m.NewID("inc"), store.SourceManual
	if n.OpenedAt == 0 {
		n.OpenedAt = m.now()
	}
	if n.State == "" {
		n.State = "open"
	}
	if file {
		p, conn, err := m.provider(ctx)
		if err != nil {
			return n, err
		}
		if p == nil {
			return n, errors.New("there is no CMDB to open the incident in: connect one, or give the number of the incident you opened")
		}
		svc, err := m.Store.Service(m.Scope, n.Project)
		if err != nil || svc.CMDBID == "" {
			return n, errors.New("the Squadron is not bound to an application service in the CMDB yet")
		}
		req := IncidentRequest{ServiceID: svc.CMDBID, Title: n.Title, Severity: n.Severity, CausedBy: n.CausedBy}
		if n.ComponentID != "" {
			if comp, err := m.Store.Component(m.Scope, n.ComponentID); err == nil {
				req.ComponentID = comp.CMDBID
			}
		}
		num, err := p.FileIncident(ctx, req)
		if err != nil {
			return n, err
		}
		n.ExternalID, n.Source = num, conn.Provider
	}
	return n, m.Store.AddIncident(m.Scope, n)
}

// FailureRate is the share of a Squadron's changes that were followed by an incident the person tied to them, over the
// period: the incidents whose caused_by names a change of the Squadron, over the changes. It is a count of what was
// linked, so a Squadron that links nothing shows no rate rather than a good one.
type FailureRate struct {
	Changes   int     `json:"changes"`
	Caused    int     `json:"caused_incidents"`
	Rate      float64 `json:"rate"`
	Available bool    `json:"available"`
}

// ChangeFailure works the rate out from the linked changes and incidents.
func ChangeFailure(changes []store.ChangeLink, incidents []store.Incident) FailureRate {
	ids := map[string]bool{}
	for _, c := range changes {
		ids[c.ID], ids[c.ExternalID] = true, true
	}
	delete(ids, "")
	caused := map[string]bool{}
	for _, n := range incidents {
		if n.CausedBy != "" && ids[n.CausedBy] {
			caused[n.CausedBy] = true
		}
	}
	r := FailureRate{Changes: len(changes), Caused: len(caused)}
	if len(changes) > 0 {
		r.Available = true
		r.Rate = float64(len(caused)) / float64(len(changes))
	}
	return r
}

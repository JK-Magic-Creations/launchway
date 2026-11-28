package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/change"
	"github.com/jk-magic-creations/launchway/internal/ids"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Incidents (docs/guide/incidents.md): opened by a failed verification or a fault found after a Launch, or declared by a
// person; tied to the change likely to have caused them by a suggestion a person confirms; rolled back in one tap, never by
// themselves.

// Incidents is the store of incident records. Its methods take the scope InventoryScope gives.
func (e *Engine) Incidents() *store.Incidents { return store.NewIncidents(e.wall.env) }

func (e *Engine) incidentEvent(id string, at int64, kind, actor, detail string) {
	if err := e.Incidents().AddEvent(e.scope0(), id, store.ChangeEvent{At: at, Kind: kind, Actor: actor, Detail: detail}); err != nil {
		e.log.Error("adding to an incident's timeline", "incident", id, "err", err)
	}
}

// incidentID is the id of the incident a deployment's problem of one source opens: the same every time, so that a signal
// seen twice opens it once.
func incidentID(depID, source string) string {
	h := sha256.Sum256([]byte(depID + "/" + source))
	return "inc_" + hex.EncodeToString(h[:8])
}

// incidentFromChange opens the incident a change's own problem is: its verification failed, or a watch found a fault. It is
// a draft the first time, and a second signal for the same Launch (another source, or a person declaring one) makes it real.
// The incident is tied to the change at full score. Failures are logged: the change record has said it already.
func (e *Engine) incidentFromChange(ch store.Change, source, detail string, at int64) {
	if !e.knows(schemaIncidents) || ch.DeploymentID == "" {
		return
	}
	sc, is := e.scope0(), e.Incidents()
	id := incidentID(ch.DeploymentID, source)
	if prior, err := is.OpenForDeployment(sc, ch.DeploymentID); err == nil && prior.ID != id {
		// A second signal agrees with the first: the incident is real.
		if prior.Draft {
			if _, err := is.Update(sc, prior.ID, at, func(n *store.IncidentRecord) error { n.Draft = false; return nil }); err == nil {
				e.incidentEvent(prior.ID, at, "confirmed", "launchway", "a second signal agrees: "+source+": "+detail)
			}
		} else {
			e.incidentEvent(prior.ID, at, "signal", "launchway", source+": "+detail)
		}
		return
	}
	sev := "P3"
	if ch.Tier == change.TierProduction {
		sev = "P2"
	}
	what := "A fault was found after"
	if source == store.IncidentFromVerification {
		what = "The verification failed after"
	}
	n := store.IncidentRecord{ID: id, Project: ch.Project, Repository: ch.Repository, ComponentID: ch.ComponentID, Environment: ch.Environment, Service: ch.Service,
		Title: fmt.Sprintf("%s launching %s of %s to %s", what, ch.Version, nonEmpty(ch.Repository, ch.Project), ch.Environment), Detail: clipText(detail, 1000),
		Severity: sev, State: store.IncidentOpen, Draft: true, Source: source, RunID: ch.RunID, DeploymentID: ch.DeploymentID, ChangeID: ch.ID, OpenedAt: at,
		CreatedBy: "launchway"}
	fresh, err := is.Insert(sc, n)
	if err != nil {
		e.log.Error("opening an incident", "change", ch.ID, "err", err)
		return
	}
	if !fresh {
		return
	}
	if err := is.SetLink(sc, id, store.IncidentLink{ChangeID: ch.ID, Score: 100, Strong: true, Reason: "its own " + source + " opened this incident", State: store.LinkConfirmed,
		DecidedBy: "launchway", DecidedAt: at}); err != nil {
		e.log.Error("tying an incident to its change", "incident", id, "err", err)
	}
	e.incidentEvent(id, at, "opened", "launchway", n.Title+": "+detail)
}

// IncidentDeclaration is what a person says when they declare an incident.
type IncidentDeclaration struct {
	Project     string
	Repository  string
	Environment string
	Title       string
	Detail      string
	Severity    string // P1 to P4; P3 by default
	ComponentID string
	Actor       string
}

func validSeverity(s string) bool { return s == "P1" || s == "P2" || s == "P3" || s == "P4" }

// DeclareIncident opens an incident a person declared. Its likely cause is looked for at once: a strong suggestion is
// shown as the likely cause, and confirmed by itself only if the Organization has turned that on.
func (e *Engine) DeclareIncident(d IncidentDeclaration) (store.IncidentRecord, error) {
	d.Title, d.Actor = strings.TrimSpace(d.Title), strings.TrimSpace(d.Actor)
	if d.Severity == "" {
		d.Severity = "P3"
	}
	switch {
	case !e.knows(schemaIncidents):
		return store.IncidentRecord{}, fmt.Errorf("%w: this database has no incidents yet", ErrConflict)
	case d.Title == "" || len(d.Title) > 300:
		return store.IncidentRecord{}, fmt.Errorf("%w: an incident needs a title of at most 300 characters", ErrInvalid)
	case !validSeverity(d.Severity):
		return store.IncidentRecord{}, fmt.Errorf("%w: severity %q: write P1, P2, P3 or P4", ErrInvalid, d.Severity)
	case d.Project == "" && d.Repository == "":
		return store.IncidentRecord{}, fmt.Errorf("%w: say which Project or Repository it is about", ErrInvalid)
	case len(d.Detail) > 4000:
		return store.IncidentRecord{}, fmt.Errorf("%w: the detail is longer than 4000 characters", ErrInvalid)
	}
	if d.Project == "" && d.Repository != "" {
		d.Project, _, _ = e.wall.inventory.FlightProject(e.scope0(), d.Repository)
	}
	now := e.now().UnixMilli()
	n := store.IncidentRecord{ID: ids.New("inc"), Project: d.Project, Repository: d.Repository, ComponentID: d.ComponentID, Environment: d.Environment, Title: d.Title,
		Detail: d.Detail, Severity: d.Severity, State: store.IncidentOpen, Source: store.IncidentFromManual, OpenedAt: now, CreatedBy: d.Actor}
	if _, err := e.Incidents().Insert(e.scope0(), n); err != nil {
		return n, err
	}
	e.incidentEvent(n.ID, now, "declared", d.Actor, d.Title)
	if _, err := e.SuggestCauses(n.ID); err != nil {
		e.log.Error("looking for the cause of an incident", "incident", n.ID, "err", err)
	}
	return e.Incidents().Get(e.scope0(), n.ID)
}

// SuggestCauses looks for the changes that could have caused an incident, stores the suggestions (leaving those a person has
// decided on), and, if the Organization turned it on, confirms a strong one by itself. It returns every link of the incident.
func (e *Engine) SuggestCauses(id string) ([]store.IncidentLink, error) {
	n, err := e.loadIncident(id)
	if err != nil {
		return nil, err
	}
	sc, is := e.scope0(), e.Incidents()
	if n.Repository != "" || n.Project != "" {
		cs, err := e.Changes().List(sc, store.ChangeListFilter{Project: onlyIf(n.Repository == "", n.Project), Environment: n.Environment, Since: n.OpenedAt - int64(change.CandidatesWithin/time.Millisecond), Limit: 200})
		if err != nil {
			return nil, err
		}
		var cands []change.Candidate
		for _, c := range cs {
			if c.Source != store.ChangeSourceLaunch || c.DeploymentID == "" || (n.Repository != "" && c.Repository != n.Repository) {
				continue
			}
			cands = append(cands, change.Candidate{ID: c.ID, Repository: c.Repository, Environment: c.Environment, DeploymentID: c.DeploymentID, LaunchedAt: c.CreatedAt,
				Failed: c.State == store.ChangeClosedFailed || c.State == store.ChangeClosedRolledBack || c.Result == store.ChangeResultFailed || c.Result == store.ChangeResultCausedIssue})
		}
		repo := nonEmpty(n.Repository, firstRepository(cs))
		sugg := change.Suggest(change.IncidentFacts{Repository: repo, Environment: n.Environment, DeploymentID: n.DeploymentID, OpenedAt: n.OpenedAt}, cands)
		links := make([]store.IncidentLink, 0, len(sugg))
		for _, s := range sugg {
			links = append(links, store.IncidentLink{ChangeID: s.ChangeID, Score: s.Score, Strong: s.Strong, Reason: s.Reason})
		}
		if err := is.Suggest(sc, id, links); err != nil {
			return nil, err
		}
		pol, perr := e.changePolicy()
		if perr == nil && pol.AutoConfirmIncidents && n.ChangeID == "" {
			for _, s := range sugg {
				if s.Strong && !s.Own {
					if _, err := e.linkIncident(n, s.ChangeID, "launchway", "confirmed by itself: the Organization confirms a strong link without waiting ("+s.Reason+")", nil); err != nil {
						e.log.Error("confirming a strong link by itself", "incident", id, "err", err)
					}
					break
				}
			}
		}
	}
	return is.Links(sc, id)
}

func onlyIf(cond bool, s string) string {
	if cond {
		return s
	}
	return ""
}

func firstRepository(cs []store.Change) string {
	for _, c := range cs {
		if c.Repository != "" {
			return c.Repository
		}
	}
	return ""
}

func (e *Engine) loadIncident(id string) (store.IncidentRecord, error) {
	n, err := e.Incidents().Get(e.scope0(), id)
	if errors.Is(err, store.ErrNotFound) {
		return n, fmt.Errorf("%w: incident %s", ErrNotFound, id)
	}
	return n, err
}

// ConfirmIncident makes a draft incident real.
func (e *Engine) ConfirmIncident(id, actor string) (store.IncidentRecord, error) {
	now := e.now().UnixMilli()
	n, err := e.Incidents().Update(e.scope0(), id, now, func(n *store.IncidentRecord) error {
		if !n.Draft {
			return fmt.Errorf("%w: incident %s is not a draft", ErrConflict, id)
		}
		n.Draft = false
		return nil
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return n, fmt.Errorf("%w: incident %s", ErrNotFound, id)
		}
		return n, err
	}
	e.incidentEvent(id, now, "confirmed", actor, "a person confirmed the incident")
	return n, nil
}

// LinkIncident confirms a change as the likely cause of an incident (a person's decision, or the suggestion they accepted).
// The change must be of the same Repository as the incident, and launched before it opened. The change is marked as having
// caused an incident, and counts as a failure.
// canRead says whether the person may read a Repository: a change of one they may not read is answered as not found, so that
// an incident cannot be used to learn what was launched there. The rules' own confirmation passes nil.
func (e *Engine) LinkIncident(id, changeID, actor string, canRead func(repository string) bool) (store.IncidentRecord, error) {
	n, err := e.loadIncident(id)
	if err != nil {
		return n, err
	}
	return e.linkIncident(n, changeID, actor, "confirmed by "+actor, canRead)
}

func (e *Engine) linkIncident(n store.IncidentRecord, changeID, actor, why string, canRead func(string) bool) (store.IncidentRecord, error) {
	ch, err := e.loadChange(changeID)
	switch {
	case err != nil:
		return n, err
	case canRead != nil && !canRead(ch.Repository):
		return n, fmt.Errorf("%w: change %s", ErrNotFound, changeID)
	case n.Project != "" && ch.Project != n.Project:
		return n, fmt.Errorf("%w: change %s belongs to %s, not to the Project this incident is about", ErrConflict, changeID, nonEmpty(ch.Project, "no Project"))
	case ch.Source != store.ChangeSourceLaunch:
		return n, fmt.Errorf("%w: change %s is a link to a record kept elsewhere, not a Launch", ErrConflict, changeID)
	case n.Repository != "" && ch.Repository != n.Repository:
		return n, fmt.Errorf("%w: change %s is of %s, and the incident is about %s", ErrConflict, changeID, nonEmpty(ch.Repository, "another Repository"), n.Repository)
	case ch.CreatedAt > n.OpenedAt:
		return n, fmt.Errorf("%w: change %s was made after the incident opened, so it cannot have caused it", ErrConflict, changeID)
	}
	now := e.now().UnixMilli()
	score, strong := 0, false
	if links, err := e.Incidents().Links(e.scope0(), n.ID); err == nil {
		for _, l := range links {
			if l.ChangeID == changeID {
				score, strong = l.Score, l.Strong
			}
		}
	}
	if err := e.Incidents().SetLink(e.scope0(), n.ID, store.IncidentLink{ChangeID: changeID, Score: score, Strong: strong, Reason: why, State: store.LinkConfirmed, DecidedBy: actor, DecidedAt: now}); err != nil {
		return n, err
	}
	out, err := e.Incidents().Update(e.scope0(), n.ID, now, func(x *store.IncidentRecord) error {
		x.ChangeID = changeID
		if x.Repository == "" {
			x.Repository = ch.Repository
		}
		if x.Environment == "" {
			x.Environment, x.Service, x.DeploymentID = ch.Environment, ch.Service, ch.DeploymentID
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	e.markCaused(ch, "incident "+n.ID+": "+n.Title, now)
	e.incidentEvent(n.ID, now, "linked", actor, "change "+changeID+": "+why)
	return out, nil
}

// MitigateIncident says the harm has been stopped, though the fault is not gone.
func (e *Engine) MitigateIncident(id, actor string) (store.IncidentRecord, error) {
	now := e.now().UnixMilli()
	n, err := e.Incidents().Update(e.scope0(), id, now, func(n *store.IncidentRecord) error {
		if n.State != store.IncidentOpen {
			return fmt.Errorf("%w: incident %s is %s", ErrConflict, id, n.State)
		}
		n.State, n.MitigatedAt = store.IncidentMitigated, now
		return nil
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return n, fmt.Errorf("%w: incident %s", ErrNotFound, id)
		}
		return n, err
	}
	e.incidentEvent(id, now, "mitigated", actor, "")
	return n, nil
}

// ResolveIncident ends an incident: the time from its opening to now is its time to restore. A draft that is resolved was
// not an incident, and is left out of the measures.
func (e *Engine) ResolveIncident(id, actor, note string) (store.IncidentRecord, error) {
	now := e.now().UnixMilli()
	n, err := e.Incidents().Update(e.scope0(), id, now, func(n *store.IncidentRecord) error {
		if n.State == store.IncidentResolved {
			return fmt.Errorf("%w: incident %s is resolved already", ErrConflict, id)
		}
		n.State, n.ResolvedAt = store.IncidentResolved, now
		if n.MitigatedAt == 0 {
			n.MitigatedAt = now
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return n, fmt.Errorf("%w: incident %s", ErrNotFound, id)
		}
		return n, err
	}
	e.incidentEvent(id, now, "resolved", actor, clipText(note, 500))
	return n, nil
}

// IncidentRollbackOffer is what the incident page shows beside "Roll back": whether one tap would do it, and what it would do.
type IncidentRollbackOffer struct {
	Available   bool   `json:"available"`
	Why         string `json:"why,omitempty"` // when not
	Change      string `json:"change,omitempty"`
	Environment string `json:"environment,omitempty"`
	FromVersion string `json:"from_version,omitempty"`
	ToVersion   string `json:"to_version,omitempty"`
	Risk        string `json:"risk,omitempty"`
	To          string `json:"to,omitempty"` // the deployment it would return to
}

// IncidentRollback offers a rollback for an incident whose change is the one the Environment runs now: back to the Launch
// before it. It only offers; nothing is rolled back until a person asks (RollBackIncident).
func (e *Engine) IncidentRollback(n store.IncidentRecord) IncidentRollbackOffer {
	no := func(why string) IncidentRollbackOffer { return IncidentRollbackOffer{Why: why} }
	changeID := n.ChangeID
	if changeID == "" {
		links, err := e.Incidents().Links(e.scope0(), n.ID)
		if err != nil {
			return no("the incident's links could not be read just now")
		}
		for _, l := range links {
			if l.State != store.LinkDismissed && l.Strong {
				changeID = l.ChangeID
			}
		}
	}
	if changeID == "" {
		return no("no change is tied to this incident as its likely cause, so there is nothing to roll back")
	}
	ch, err := e.Changes().Get(e.scope0(), changeID)
	if err != nil || ch.DeploymentID == "" || ch.Repository == "" {
		return no("the change tied to this incident is not a Launch that can be rolled back")
	}
	plan, err := e.RollbackPlan(ch.Repository, ch.Environment, ch.Service)
	switch {
	case err != nil:
		return no(strings.TrimPrefix(err.Error(), ErrConflict.Error()+": "))
	case plan.Current == nil || plan.Current.Deployment != ch.DeploymentID:
		return no("that change is not what " + ch.Environment + " runs now, so rolling back would undo something else")
	case !plan.Action.Available && !plan.Action.Queueable:
		return no(plan.Action.Reason)
	case len(plan.Action.Targets) == 0:
		return no("there is no earlier successful Launch to return to")
	}
	t := plan.Action.Targets[0]
	return IncidentRollbackOffer{Available: plan.Action.Available, Why: onlyIf(!plan.Action.Available, plan.Action.Reason), Change: ch.ID, Environment: ch.Environment,
		FromVersion: plan.Current.Version, ToVersion: t.Version, Risk: t.Consequence, To: t.Deployment}
}

// RollBackIncident is the one tap: a rollback Flight back to the Launch before the change that caused the incident, with the
// incident as its reason. It is a person's act, never an automatic one, and it goes through the same checks as any rollback.
// may says whether the person may operate the Repository of the change in its Environment (the roles are the API's): a rollback
// of what the incident's own Repository is not is refused unless they may.
func (e *Engine) RollBackIncident(id, actor string, may func(repository, environment string) bool) (*RunSummary, error) {
	n, err := e.loadIncident(id)
	if err != nil {
		return nil, err
	}
	offer := e.IncidentRollback(n)
	if !offer.Available {
		return nil, fmt.Errorf("%w: %s", ErrConflict, nonEmpty(offer.Why, "this incident cannot be rolled back"))
	}
	ch, err := e.loadChange(offer.Change)
	if err != nil {
		return nil, err
	}
	if may == nil || !may(ch.Repository, ch.Environment) {
		return nil, fmt.Errorf("%w: you need the operator role on %s in %s to roll it back", ErrForbidden, ch.Repository, ch.Environment)
	}
	sum, err := e.RequestRollback(RollbackRequest{Project: ch.Repository, Environment: ch.Environment, Service: ch.Service, To: offer.To, Actor: actor,
		Reason: fmt.Sprintf("Incident %s: %s", n.ID, n.Title)})
	if err != nil {
		return nil, err
	}
	e.incidentEvent(id, e.now().UnixMilli(), "rollback_requested", actor, fmt.Sprintf("back to %s, Flight %s", offer.ToVersion, sum.ID))
	return sum, nil
}

// RestoreMeasures is the time to restore of a Project's resolved incidents over the last days.
func (e *Engine) RestoreMeasures(project string, days int) (change.Restore, error) {
	since := e.now().UnixMilli() - int64(days)*24*60*60*1000
	d, err := e.Incidents().RestoreTimes(e.scope0(), project, since)
	if err != nil {
		return change.Restore{}, err
	}
	return change.TimeToRestore(d), nil
}

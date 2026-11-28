// Package configstore does what is done with application configuration: it
// keeps the settings of an application (internal/appconfig is their model),
// changes them under the same safeguards as feature toggles (a Clearance in a
// protected environment for an advance, never for a retreat), keeps the
// history, issues the keys applications read live values with, and decides
// what must be delivered to each runtime. Nothing in it holds a secret:
// secrets are references.
package configstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/appconfig"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Env describes an environment of the engine for the safeguards.
type Env struct {
	Known        bool
	Protected    bool
	MinApprovals int
	// Target is the deploy target (the cluster or site) deliveries are made through.
	Target string
	// MayApprove, when set, limits who may approve a change there.
	MayApprove func(user string, groups []string) bool
}

// Actor is who does something, and how (api, cli, mcp, ui, import, retreat).
type Actor struct {
	User   string
	Groups []string
	Via    string
}

// ChangeInfo is what a change record needs to know about a change applied in a
// protected environment.
type ChangeInfo struct {
	Project, Service, Environment, Zone, Name string
	Action                                    string
	Retreat                                   bool
	Actor, Reason                             string
	ChangeID                                  int64
}

// ChangeRecorder is the hook through which a change applied in a protected
// environment becomes a change record (internal/api wires it to the change
// records of the Environment when that is on; nil means no record is made, and
// the history and the audit log still hold the change). It returns the
// reference of the record.
type ChangeRecorder func(ctx context.Context, c ChangeInfo) (string, error)

// Deps are what a Service is built from.
type Deps struct {
	Store       *store.AppConfig
	Scope       func() store.Scope
	Environment func(name string) Env
	// Environments lists the names of the installation's environments: a value
	// for "every environment" is held to the strictest of them.
	Environments func() []string
	// SelfApproval says whether the person who asked may approve (approvals.allow_self).
	SelfApproval func() bool
	Now          func() time.Time
	Recorder     ChangeRecorder
	// Toggles builds the toggle ruleset of a Repository's environment, for the
	// OpenFeature side; nil serves only live settings.
	Toggles ToggleSource
}

// Service is the configuration of an installation.
type Service struct{ d Deps }

// New returns the service.
func New(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Environment == nil {
		d.Environment = func(string) Env { return Env{} }
	}
	if d.SelfApproval == nil {
		d.SelfApproval = func() bool { return false }
	}
	return &Service{d: d}
}

// In returns the service acting in another Organization's Base: every read and
// write goes through that scope, and nothing of it is another's.
func (s *Service) In(sc store.Scope) *Service {
	c := *s
	c.d.Scope = func() store.Scope { return sc }
	return &c
}

// WithoutToggles returns the service without the toggle source: for an
// Organization whose toggles are not kept per Organization yet, so that only its
// own live settings are served.
func (s *Service) WithoutToggles() *Service {
	c := *s
	c.d.Toggles = nil
	return &c
}

func (s *Service) now() int64      { return s.d.Now().UnixMilli() }
func (s *Service) sc() store.Scope { return s.d.Scope() }

func invalid(f string, a ...any) error {
	return fmt.Errorf("%w: %s", engine.ErrInvalid, fmt.Sprintf(f, a...))
}
func conflict(f string, a ...any) error {
	return fmt.Errorf("%w: %s", engine.ErrConflict, fmt.Sprintf(f, a...))
}
func refused(f string, a ...any) error {
	return fmt.Errorf("%w: %s", engine.ErrForbidden, fmt.Sprintf(f, a...))
}

func mapErr(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return fmt.Errorf("%w: not found", engine.ErrNotFound)
	case errors.Is(err, store.ErrConflict):
		return conflict("it changed meanwhile: look again")
	}
	return err
}

// Place is an application in an environment (and a zone).
type Place struct {
	Project, Service, Environment, Zone string
}

func (p Place) check(needEnv bool) error {
	if p.Project == "" || p.Service == "" {
		return invalid("say the Repository and the application")
	}
	if needEnv && (p.Environment == "" || len(p.Environment) > 64) {
		return invalid("say which environment")
	}
	if len(p.Zone) > 64 || strings.ContainsAny(p.Zone, " ,/") {
		return invalid("a zone is a short name without spaces")
	}
	return nil
}

// ---- definitions ----

func defOf(c store.AppConfigDef) (appconfig.Def, error) {
	d := appconfig.Def{Name: c.Name, Type: appconfig.Type(c.Type), Mode: appconfig.Mode(c.Mode), Description: c.Description}
	if c.Rules != "" {
		if err := json.Unmarshal([]byte(c.Rules), &d.Rules); err != nil {
			return d, err
		}
	}
	if c.Safe != "" {
		if err := json.Unmarshal([]byte(c.Safe), &d.Safe); err != nil {
			return d, err
		}
	}
	return d, nil
}

// Setting is a definition with its version, as listed. A change of an existing
// definition that a protected environment's value depends on waits for approval:
// Waiting says so and Change is the waiting change.
type Setting struct {
	appconfig.Def
	Version   int     `json:"version"`
	UpdatedAt int64   `json:"updated_at"`
	UpdatedBy string  `json:"updated_by"`
	Waiting   bool    `json:"waiting,omitempty"`
	Change    *Change `json:"change,omitempty"`
}

func sameDef(a, b appconfig.Def) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// Define adds or changes a setting's definition. Changing the type of a setting
// that has values is refused unless every value still fits. Changing an
// existing definition (its safe value included, which is what a retreat goes
// back to) is held to the strictest protection of any environment that has a
// value of the setting: there it waits for approval like an advance.
func (s *Service) Define(ctx context.Context, who Actor, p Place, d appconfig.Def, reason string) (*Setting, error) {
	if err := p.check(false); err != nil {
		return nil, err
	}
	if err := d.Check(); err != nil {
		return nil, invalid("%v", err)
	}
	if d.Safe != nil {
		v, _ := d.Value(d.Safe)
		d.Safe = v
	}
	layers, err := s.d.Store.Layers(s.sc(), p.Project, p.Service, d.Name)
	if err != nil {
		return nil, err
	}
	if err := fitLayers(d, layers); err != nil {
		return nil, err
	}
	if cur, err := s.d.Store.Def(s.sc(), p.Project, p.Service, d.Name); err == nil {
		old, err := defOf(*cur)
		if err != nil {
			return nil, err
		}
		if !sameDef(old, d) {
			prot, need := false, 1
			for _, l := range layers {
				if pr, n := s.protected(l.Environment); pr {
					prot, need = true, max(need, n)
				}
			}
			if prot {
				return s.waitDefine(p, who, d, reason, need)
			}
		}
	}
	return s.putDef(ctx, who, p, d, reason, 0)
}

func fitLayers(d appconfig.Def, layers []store.AppConfigLayer) error {
	for _, l := range layers {
		var v any
		_ = json.Unmarshal([]byte(l.Value), &v)
		if _, err := d.Value(v); err != nil {
			return conflict("the value for %s no longer fits the definition (%v): change it first", placeText(l.Environment, l.Zone), err)
		}
	}
	return nil
}

func (s *Service) waitDefine(p Place, who Actor, d appconfig.Def, reason string, need int) (*Setting, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, invalid("say why: changing the definition of a setting with a value in a protected environment waits for approval")
	}
	full, _ := json.Marshal(d)
	b, _ := json.Marshal(ApprovalRecord{Need: need})
	ch := store.AppConfigChange{At: s.now(), Project: p.Project, Service: p.Service, Name: d.Name, Action: ActionDefine, New: string(full),
		Actor: who.User, Reason: reason, Via: who.Via, Status: StatusPending, Approvals: string(b)}
	id, err := s.d.Store.AddChange(s.sc(), ch)
	if err != nil {
		return nil, err
	}
	ch.ID = id
	c := changeOf(ch)
	return &Setting{Def: d, Waiting: true, Change: &c}, nil
}

// putDef keeps a definition and, unless it completes a waiting change
// (complete is its number), adds the line of history.
func (s *Service) putDef(ctx context.Context, who Actor, p Place, d appconfig.Def, reason string, complete int64) (*Setting, error) {
	rules, _ := json.Marshal(d.Rules)
	safe := ""
	if d.Safe != nil {
		b, _ := json.Marshal(d.Safe)
		safe = string(b)
	}
	now := s.now()
	v, err := s.d.Store.PutDef(s.sc(), store.AppConfigDef{Project: p.Project, Service: p.Service, Name: d.Name, Type: string(d.Type), Mode: string(d.Mode),
		Description: d.Description, Rules: string(rules), Safe: safe, UpdatedAt: now, UpdatedBy: who.User})
	if err != nil {
		return nil, err
	}
	if complete == 0 {
		_, err = s.d.Store.AddChange(s.sc(), store.AppConfigChange{At: now, Project: p.Project, Service: p.Service, Name: d.Name, Action: ActionDefine, Actor: who.User, Reason: reason,
			Via: who.Via, Status: StatusApplied, New: string(rules), DecidedBy: who.User, DecidedAt: now, Version: v, Approvals: "{}"})
		if err != nil {
			return nil, err
		}
	}
	if err := s.refreshDeliveries(ctx, p.Project, p.Service, ""); err != nil {
		return nil, err
	}
	return &Setting{Def: d, Version: v, UpdatedAt: now, UpdatedBy: who.User}, nil
}

// Settings lists an application's definitions.
func (s *Service) Settings(ctx context.Context, p Place) ([]Setting, error) {
	if err := p.check(false); err != nil {
		return nil, err
	}
	cs, err := s.d.Store.Defs(s.sc(), p.Project, p.Service)
	if err != nil {
		return nil, err
	}
	out := make([]Setting, 0, len(cs))
	for _, c := range cs {
		d, err := defOf(c)
		if err != nil {
			return nil, err
		}
		out = append(out, Setting{Def: d, Version: c.Version, UpdatedAt: c.UpdatedAt, UpdatedBy: c.UpdatedBy})
	}
	return out, nil
}

func (s *Service) def(p Place, name string) (*appconfig.Def, error) {
	d, _, err := s.defAt(p, name)
	return d, err
}

// defAt is def and the time the definition was last changed.
func (s *Service) defAt(p Place, name string) (*appconfig.Def, int64, error) {
	c, err := s.d.Store.Def(s.sc(), p.Project, p.Service, name)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %s has no setting %s: define it first", engine.ErrNotFound, p.Service, name)
	}
	d, err := defOf(*c)
	return &d, c.UpdatedAt, err
}

// Undefine removes a setting and every value of it. In a protected environment
// that has a value it is refused: unset the values there first, which asks for
// the approvals they need.
func (s *Service) Undefine(ctx context.Context, who Actor, p Place, name, reason string) error {
	if err := p.check(false); err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		return invalid("say why")
	}
	layers, err := s.d.Store.Layers(s.sc(), p.Project, p.Service, name)
	if err != nil {
		return err
	}
	for _, l := range layers {
		if l.Service == p.Service && l.Environment != "" && s.d.Environment(l.Environment).Protected {
			return refused("%s has a value in %s, a protected environment: unset it there first", name, l.Environment)
		}
	}
	if err := s.d.Store.DeleteDef(s.sc(), p.Project, p.Service, name); err != nil {
		return err
	}
	now := s.now()
	if _, err := s.d.Store.AddChange(s.sc(), store.AppConfigChange{At: now, Project: p.Project, Service: p.Service, Name: name, Action: ActionUndefine, Actor: who.User,
		Reason: reason, Via: who.Via, Status: StatusApplied, DecidedBy: who.User, DecidedAt: now, Approvals: "{}"}); err != nil {
		return err
	}
	return s.refreshDeliveries(ctx, p.Project, p.Service, "")
}

func placeText(env, zone string) string {
	switch {
	case env != "" && zone != "":
		return env + "/" + zone
	case env != "":
		return env
	case zone != "":
		return "zone " + zone
	}
	return "every environment"
}

// The statuses and actions of a change.
const (
	StatusPending   = "pending"
	StatusApplied   = "applied"
	StatusRejected  = "rejected"
	StatusWithdrawn = "withdrawn"

	ActionSet      = "set"
	ActionUnset    = "unset"
	ActionDefine   = "define"
	ActionUndefine = "undefine"
)

// Approval is one person's approval.
type Approval struct {
	User    string `json:"user"`
	At      int64  `json:"at"`
	Comment string `json:"comment,omitempty"`
}

// ApprovalRecord is the approvals a waiting change needs and has.
type ApprovalRecord struct {
	Need int        `json:"need,omitempty"`
	By   []Approval `json:"by,omitempty"`
}

// Change is a line of history, as served.
type Change struct {
	ID          int64          `json:"id"`
	At          int64          `json:"at"`
	Project     string         `json:"project"`
	Service     string         `json:"service"`
	Environment string         `json:"environment,omitempty"`
	Zone        string         `json:"zone,omitempty"`
	Name        string         `json:"name"`
	Owner       string         `json:"owner,omitempty"`
	Action      string         `json:"action"`
	Old         any            `json:"old,omitempty"`
	New         any            `json:"new,omitempty"`
	Actor       string         `json:"actor"`
	Reason      string         `json:"reason,omitempty"`
	Via         string         `json:"via,omitempty"`
	Status      string         `json:"status"`
	Retreat     bool           `json:"retreat,omitempty"`
	Approvals   ApprovalRecord `json:"approvals"`
	DecidedBy   string         `json:"decided_by,omitempty"`
	DecidedAt   int64          `json:"decided_at,omitempty"`
	Version     int            `json:"version,omitempty"`
	ChangeRef   string         `json:"change_record,omitempty"`
}

func changeOf(c store.AppConfigChange) Change {
	out := Change{ID: c.ID, At: c.At, Project: c.Project, Service: c.Service, Environment: c.Environment, Zone: c.Zone, Name: c.Name, Action: c.Action,
		Actor: c.Actor, Reason: c.Reason, Via: c.Via, Status: c.Status, Retreat: c.Retreat, DecidedBy: c.DecidedBy, DecidedAt: c.DecidedAt, Version: c.Version, ChangeRef: c.ChangeRef}
	if c.Old != "" {
		_ = json.Unmarshal([]byte(c.Old), &out.Old)
	}
	if c.New != "" {
		_ = json.Unmarshal([]byte(c.New), &out.New)
	}
	_ = json.Unmarshal([]byte(c.Approvals), &out.Approvals)
	return out
}

// owner is kept in the change's service column: empty is the Repository's.
func ownerOf(service string, c store.AppConfigChange) string {
	if c.Service == "" {
		return appconfig.OwnerRepository
	}
	return appconfig.OwnerApplication
}

// History lists the changes of an application, newest first; an environment or
// a name narrows them.
func (s *Service) History(ctx context.Context, p Place, name string, limit int) ([]Change, error) {
	if err := p.check(false); err != nil {
		return nil, err
	}
	cs, err := s.d.Store.Changes(s.sc(), store.ChangeFilter{Project: p.Project, Service: p.Service, Environment: p.Environment, Name: name, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]Change, 0, len(cs))
	for _, c := range cs {
		out = append(out, changeOf(c))
	}
	return out, nil
}

// Waiting lists the changes of a Repository that wait for approval.
func (s *Service) Waiting(ctx context.Context, project string) ([]Change, error) {
	cs, err := s.d.Store.Changes(s.sc(), store.ChangeFilter{Project: project, Status: StatusPending, Limit: 200})
	if err != nil {
		return nil, err
	}
	out := make([]Change, 0, len(cs))
	for _, c := range cs {
		out = append(out, changeOf(c))
	}
	return out, nil
}

// Change returns one change.
func (s *Service) Change(ctx context.Context, project string, id int64) (*Change, error) {
	c, err := s.d.Store.Change(s.sc(), id)
	if err != nil || c.Project != project {
		return nil, fmt.Errorf("%w: no such change", engine.ErrNotFound)
	}
	ch := changeOf(*c)
	return &ch, nil
}

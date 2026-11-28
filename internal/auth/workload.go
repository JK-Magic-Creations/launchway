package auth

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
)

// Access to running workloads (design: logs, events and describe, a
// port-forward, a shell, a debug container). Four permissions, all off
// until a grant turns them on for an Airfield:
//
//	access.view     logs, events and describe of the pods of a delivery
//	access.forward  open a pod's port in the browser or on a laptop
//	access.shell    an interactive shell in a pod
//	access.debug    a debug container next to a pod
//
// A grant names who (a group or one user), which permissions, and which
// Airfields (path.Match patterns). A production Airfield is stricter: a
// grant counts there only when it names that Airfield exactly, with no
// pattern, so a wide grant such as "*" never reaches it.

// Permissions of access to running workloads.
const (
	AccessView    = "access.view"
	AccessForward = "access.forward"
	AccessShell   = "access.shell"
	AccessDebug   = "access.debug"
)

// WorkloadPermissions lists them, in the order they are shown.
var WorkloadPermissions = []string{AccessView, AccessForward, AccessShell, AccessDebug}

// Defaults and bounds of a session.
const (
	DefaultSessionIdle   = 10 * time.Minute
	DefaultSessionMax    = time.Hour
	CeilingSessionMax    = 8 * time.Hour
	DefaultUserSessions  = 3
	DefaultForwardBytes  = 64 << 20
	CeilingForwardBytes  = 1 << 30
	DefaultForwardWindow = 30 * time.Minute
	DefaultRecordingKeep = 90 * 24 * time.Hour
)

// WorkloadGrant gives permissions on Airfields to one group or one user.
type WorkloadGrant struct {
	Group, User string
	Permissions []string
	Airfields   []string // path.Match patterns; a production Airfield needs its exact name
	Projects    []string // path.Match patterns; empty is every project
	// ReadOnly makes a shell this grant allows watch-only: the person sees
	// the terminal and cannot type.
	ReadOnly bool
}

// WorkloadLimits are what a session may use.
type WorkloadLimits struct {
	// Record keeps the terminal stream of shells and debug containers in the blob store.
	Record          bool
	Idle, Max       time.Duration
	SessionsPerUser int
	ForwardBytes    int64
	ForwardWindow   time.Duration
	// RecordingRetention is how long a recording is kept (default 90 days).
	RecordingRetention time.Duration
	// ForwardOrigin, when set (https://pods.example.com), is a separate origin that alone serves a pod's page in the browser.
	ForwardOrigin string
}

// WorkloadPolicy is the grants and limits. A nil policy grants nothing.
type WorkloadPolicy struct {
	grants []WorkloadGrant
	Limits WorkloadLimits
}

// NewWorkloadPolicy checks the grants and fills in the default limits
// (zero values are the defaults).
func NewWorkloadPolicy(gs []WorkloadGrant, l WorkloadLimits) (*WorkloadPolicy, error) {
	var errs []string
	for i, g := range gs {
		where := fmt.Sprintf("workload_access.grants[%d]", i)
		if (g.Group == "") == (g.User == "") {
			errs = append(errs, where+": give exactly one of group or user")
		}
		if len(g.Permissions) == 0 {
			errs = append(errs, where+": say which permissions: access.view, access.forward, access.shell, access.debug")
		}
		for _, p := range g.Permissions {
			if !slices.Contains(WorkloadPermissions, p) {
				errs = append(errs, fmt.Sprintf("%s: %q is not a permission (access.view, access.forward, access.shell, access.debug)", where, p))
			}
		}
		if len(g.Airfields) == 0 {
			errs = append(errs, where+": name the environments it covers; a grant with none grants nothing")
		}
		for _, a := range append(slices.Clone(g.Airfields), g.Projects...) {
			if _, err := path.Match(a, ""); err != nil || a == "" {
				errs = append(errs, fmt.Sprintf("%s: pattern %q is not valid", where, a))
			}
		}
	}
	if l.RecordingRetention < 0 || l.Idle < 0 || l.Max < 0 || l.SessionsPerUser < 0 || l.ForwardBytes < 0 || l.ForwardWindow < 0 {
		errs = append(errs, "workload_access: a limit may not be negative")
	}
	if l.Max > CeilingSessionMax {
		errs = append(errs, fmt.Sprintf("workload_access.max_duration is at most %s", CeilingSessionMax))
	}
	if l.ForwardBytes > CeilingForwardBytes {
		errs = append(errs, fmt.Sprintf("workload_access.forward_bytes is at most %d", CeilingForwardBytes))
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	if l.Idle == 0 {
		l.Idle = DefaultSessionIdle
	}
	if l.Max == 0 {
		l.Max = DefaultSessionMax
	}
	l.Idle = min(l.Idle, l.Max)
	if l.SessionsPerUser == 0 {
		l.SessionsPerUser = DefaultUserSessions
	}
	if l.ForwardBytes == 0 {
		l.ForwardBytes = DefaultForwardBytes
	}
	if l.ForwardWindow == 0 {
		l.ForwardWindow = DefaultForwardWindow
	}
	l.ForwardWindow = min(l.ForwardWindow, l.Max)
	if l.RecordingRetention == 0 {
		l.RecordingRetention = DefaultRecordingKeep
	}
	return &WorkloadPolicy{grants: slices.Clone(gs), Limits: l}, nil
}

// Grants returns a copy of the grants, for an administrator's page.
func (p *WorkloadPolicy) Grants() []WorkloadGrant {
	if p == nil {
		return nil
	}
	return slices.Clone(p.grants)
}

// IsPattern says whether an Airfield in a grant is a pattern: a pattern never reaches a production Airfield.
func IsPattern(s string) bool { return isPattern(s) }

// IsProduction says whether an Airfield is treated as production: one the
// installation marks protected, or whose name says so.
func IsProduction(airfield string, protected bool) bool {
	return protected || strings.Contains(strings.ToLower(airfield), "prod")
}

func isPattern(s string) bool { return strings.ContainsAny(s, `*?[\`) }

// WorkloadDecision is the answer to "may this person do this here".
type WorkloadDecision struct {
	Allowed  bool
	Why      string // when not allowed: what would be needed, in words
	ReadOnly bool   // the grant that allows it allows watching only
}

// Allow decides one permission for a person on a project's Airfield.
// Permission is one of the Access constants. Nothing is allowed without a
// grant, and on a production Airfield forward, shell and debug need a grant
// that names the Airfield.
func (p *WorkloadPolicy) Allow(user string, groups []string, project, airfield string, protected bool, permission string) WorkloadDecision {
	if !slices.Contains(WorkloadPermissions, permission) {
		return WorkloadDecision{Why: "unknown permission " + permission}
	}
	prod := IsProduction(airfield, protected)
	needsName := prod && permission != AccessView
	var found, writable bool
	if p != nil {
		for i := range p.grants {
			g := &p.grants[i]
			if !slices.Contains(g.Permissions, permission) || !grantApplies(g, user, groups) || !grantCovers(g, project) {
				continue
			}
			if !grantNames(g, airfield, needsName) {
				continue
			}
			found = true
			writable = writable || !g.ReadOnly
		}
	}
	if found {
		return WorkloadDecision{Allowed: true, ReadOnly: !writable}
	}
	why := fmt.Sprintf("%s is off for you on environment %s: an administrator grants it in workload_access.grants", permission, airfield)
	if needsName {
		why = fmt.Sprintf("%s on environment %s, a production environment, needs a grant that names %s exactly; a pattern does not reach it", permission, airfield, airfield)
	}
	return WorkloadDecision{Why: why}
}

func grantApplies(g *WorkloadGrant, user string, groups []string) bool {
	if g.User != "" {
		return user != "" && g.User == user
	}
	return slices.Contains(groups, g.Group)
}

func grantCovers(g *WorkloadGrant, project string) bool {
	if len(g.Projects) == 0 {
		return true
	}
	for _, pat := range g.Projects {
		if ok, _ := path.Match(pat, project); ok {
			return true
		}
	}
	return false
}

func grantNames(g *WorkloadGrant, airfield string, exact bool) bool {
	for _, pat := range g.Airfields {
		if exact {
			if !isPattern(pat) && pat == airfield {
				return true
			}
			continue
		}
		if ok, _ := path.Match(pat, airfield); ok {
			return true
		}
	}
	return false
}

// LimitsOrDefault returns the limits in force: the defaults for a nil policy.
func (p *WorkloadPolicy) LimitsOrDefault() WorkloadLimits {
	if p != nil {
		return p.Limits
	}
	q, _ := NewWorkloadPolicy(nil, WorkloadLimits{Record: true})
	return q.Limits
}

// AnyGrant says whether any grant is for this person at all.
func (p *WorkloadPolicy) AnyGrant(user string, groups []string) bool {
	if p == nil {
		return false
	}
	for i := range p.grants {
		if grantApplies(&p.grants[i], user, groups) {
			return true
		}
	}
	return false
}

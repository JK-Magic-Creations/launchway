package projects

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Errors of the part. Each says what the caller can do; none says anything of another Organization.
var (
	// ErrNotFound: no such Project, path or resource in the Organization.
	ErrNotFound = errors.New("projects: not found")
	// ErrTaken: another Project has the path, or the resource is placed already.
	ErrTaken = errors.New("projects: the path or the resource is taken")
	// ErrName: a name or a path outside the grammar.
	ErrName = errors.New("projects: the name is not in the grammar of a slug")
	// ErrDepth: the Project, or one below it, would nest deeper than the Organization allows.
	ErrDepth = errors.New("projects: deeper than the Organization allows")
	// ErrLimit: the Organization has as many Projects as it may, or a recursive deletion would remove more than one may.
	ErrLimit = errors.New("projects: past a limit")
	// ErrCycle: a Project cannot be moved below itself.
	ErrCycle = errors.New("projects: a Project cannot be moved below itself")
	// ErrNotEmpty: the Project holds a resource, or a child and the deletion is not recursive.
	ErrNotEmpty = errors.New("projects: the Project is not empty")
	// ErrDefault: the default Project cannot be deleted, archived or moved below another.
	ErrDefault = errors.New("projects: the default Project stays")
	// ErrArchived: the Project, or one above it, is archived, which freezes it.
	ErrArchived = errors.New("projects: archived")
	// ErrVersion: the Project changed since the version the caller read, or a resource is no longer in the Project it was read in
	// because another change moved it first.
	ErrVersion = errors.New("projects: changed since it was read")
	// ErrKind: the kind of resource is not declared, or not the caller's module's.
	ErrKind = errors.New("projects: the kind of resource is not declared by the module")
	// ErrVisibility: a visibility that is none of the three, or public where the Organization does not allow it.
	ErrVisibility = errors.New("projects: the visibility is not allowed")
	// ErrSetting: a setting outside what the installation allows.
	ErrSetting = errors.New("projects: the setting is outside what the installation allows")
	// ErrConfig: the part cannot be made from its configuration.
	ErrConfig = errors.New("projects: the part cannot be made")
)

// The states of a Project.
const (
	StateActive   = "active"
	StateArchived = "archived"
)

// The visibilities of a resource: who may read it beyond what is granted to them.
const (
	// VisibilityPrivate: only those granted a right to it.
	VisibilityPrivate = "private"
	// VisibilityOrganization: every member of the Organization may read it.
	VisibilityOrganization = "organization"
	// VisibilityPublic: anyone may read it, where the Organization allows it (Settings.AllowPublic).
	VisibilityPublic = "public"
)

// Project is a folder of an Organization, as a caller sees it.
type Project struct {
	ID uuid.UUID
	// Parent is the Project above, or the zero id at the top.
	Parent uuid.UUID
	Name   string
	Path   string
	// Ancestors are the ids from the top Project down to this one.
	Ancestors []uuid.UUID
	Depth     int
	Default   bool
	// State is the Project's own state; Frozen says it or a Project above it is archived.
	State  string
	Frozen bool
	// Version grows with every change; zero for the default Project before it is made.
	Version   int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// KindDecl declares a kind of resource a module places in Projects. Its full name is the module's name, a dot and Name.
type KindDecl struct {
	// Name is lower-case letters, digits and '_', starting with a letter, at most 40.
	Name string
	// Explain is one sentence that says what a resource of the kind is.
	Explain string
	// Read is the permission that reading a resource of the kind takes, besides reading Projects. A caller without it is shown none
	// of them in a Project, as if there were none. Empty means reading Projects is enough.
	Read string
}

// kindName is the grammar of KindDecl.Name; the migration holds the full kind to the same (resources_kind_check).
var kindName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// CheckKinds checks the kinds of resource one module declares: each named in the grammar, explained, and declared once.
func CheckKinds(decls []KindDecl) error {
	seen := map[string]bool{}
	for _, d := range decls {
		switch {
		case !kindName.MatchString(d.Name):
			return fmt.Errorf("the kind of resource %q is not a lower-case name of at most 40", d.Name)
		case strings.TrimSpace(d.Explain) == "":
			return fmt.Errorf("the kind of resource %s says nothing of what it is", d.Name)
		case seen[d.Name]:
			return fmt.Errorf("the kind of resource %s is declared twice", d.Name)
		}
		seen[d.Name] = true
	}
	return nil
}

// FullKind is the name of a module's kind of resource as the register keeps it.
func FullKind(module, name string) string { return module + "." + name }

// Config is what the part is made from. The limits are the installation's settings; zero takes the default named.
type Config struct {
	// Recorder writes the entries in the Organization's ledger, in the transaction of the change.
	Recorder entry.Recorder
	// Clock tells the time of a change.
	Clock clock.Clock
	// Kinds are the kinds of resource the modules declare, by module.
	Kinds map[string][]KindDecl
	// DepthCeiling is the deepest an Organization may let its Projects nest (DefaultDepthCeiling, at most HardDepth).
	DepthCeiling int
	// Depth is how deep Projects nest in an Organization that set nothing (DefaultDepth), at most DepthCeiling.
	Depth int
	// ProjectLimit is how many Projects one Organization may have (DefaultProjectLimit).
	ProjectLimit int
	// AliasLimit is how many old paths one Organization keeps; past it the oldest are dropped (DefaultAliasLimit).
	AliasLimit int
	// SubtreeLimit is the most Projects one move rewrites or one recursive deletion removes, the Project itself included
	// (DefaultSubtreeLimit).
	SubtreeLimit int
	// PageLimit is the most Projects or resources one list returns (DefaultPageLimit).
	PageLimit int
	// Hooks are what the modules hear of the Projects (Hooks), by module.
	Hooks []NamedHooks
	// HookBatch is the most Projects one call of a hook is given (DefaultHookBatch).
	HookBatch int
	// HookTimeout is how long each statement of a hook call may run, and (a margin later) the call itself (DefaultHookTimeout).
	HookTimeout time.Duration
	// SettleDelay is how long after the walk of the catch-up (of the graph, or of a module's hooks) reached its end the job looks
	// again at the Projects made since the walk began, which a build still running during a rollout may have made without telling
	// it (DefaultSettleDelay).
	SettleDelay time.Duration
	// Graph, when set, is the software graph the part writes each Project and each resource's home into, in the transaction of the
	// change (see graphwrite.go). Nil writes none.
	Graph *graph.Graph
}

// The defaults of the limits.
const (
	DefaultDepthCeiling = 16
	HardDepth           = 64
	DefaultDepth        = 8
	DefaultProjectLimit = 10000
	DefaultAliasLimit   = 10000
	DefaultSubtreeLimit = 1000
	DefaultPageLimit    = 1000
	// DefaultSettleDelay is longer than a rollout of the server takes.
	DefaultSettleDelay = 10 * time.Minute
)

// Service is the part on one server.
type Service struct {
	rec   entry.Recorder
	clock clock.Clock
	kinds map[string]map[string]bool
	// reads is the permission that reading each kind takes, for those that take one.
	reads map[string]string
	lim   Config
	hooks []NamedHooks
	graph *graph.Graph
	// backfill starts the backfill of an Organization's graph (jobs.go).
	backfill backfills
}

// New makes the part.
func New(cfg Config) (*Service, error) {
	if cfg.Recorder == nil || cfg.Clock == nil {
		return nil, ErrConfig
	}
	lim := cfg
	defaults := []struct {
		v   *int
		def int
	}{{&lim.DepthCeiling, DefaultDepthCeiling}, {&lim.Depth, DefaultDepth}, {&lim.ProjectLimit, DefaultProjectLimit},
		{&lim.AliasLimit, DefaultAliasLimit}, {&lim.SubtreeLimit, DefaultSubtreeLimit}, {&lim.PageLimit, DefaultPageLimit}, {&lim.HookBatch, DefaultHookBatch}}
	for _, d := range defaults {
		if *d.v == 0 {
			*d.v = d.def
		}
		if *d.v < 1 {
			return nil, fmt.Errorf("%w: a limit is below one", ErrConfig)
		}
	}
	if err := lim.timesAndHooks(); err != nil {
		return nil, err
	}
	if lim.DepthCeiling > HardDepth || lim.Depth > lim.DepthCeiling {
		return nil, fmt.Errorf("%w: the depth is above its ceiling", ErrConfig)
	}
	kinds, reads := map[string]map[string]bool{}, map[string]string{}
	for module, decls := range cfg.Kinds {
		if err := CheckKinds(decls); err != nil {
			return nil, fmt.Errorf("%w: module %s: %w", ErrConfig, module, err)
		}
		kinds[module] = map[string]bool{}
		for _, d := range decls {
			kinds[module][FullKind(module, d.Name)] = true
			if d.Read != "" {
				reads[FullKind(module, d.Name)] = d.Read
			}
		}
	}
	return &Service{rec: cfg.Recorder, clock: cfg.Clock, kinds: kinds, reads: reads, lim: lim, hooks: ordered(cfg.Hooks), graph: cfg.Graph}, nil
}

// timesAndHooks gives the times of the configuration their defaults and refuses what cannot be: a time below zero, and hooks under the
// name of the graph's mark.
func (c *Config) timesAndHooks() error {
	if c.HookTimeout == 0 {
		c.HookTimeout = DefaultHookTimeout
	}
	if c.SettleDelay == 0 {
		c.SettleDelay = DefaultSettleDelay
	}
	if c.HookTimeout < 0 || c.SettleDelay < 0 {
		return fmt.Errorf("%w: the hook timeout or the settle delay is below zero", ErrConfig)
	}
	if slices.ContainsFunc(c.Hooks, func(h NamedHooks) bool { return h.Module == graphMark || h.Module == endedMark }) {
		return fmt.Errorf("%w: %s and %s are names of marks of the graph, not of modules", ErrConfig, graphMark, endedMark)
	}
	return nil
}

// Limits returns the installation's limits the part was made with.
func (s *Service) Limits() Config { return s.lim }

// Kinds returns the full names of the kinds of resource every module declared, sorted.
func (s *Service) Kinds() []string {
	var out []string
	for _, m := range s.kinds {
		for k := range m {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// owns says whether module declared the kind.
func (s *Service) owns(module, kind string) bool { return s.kinds[module][kind] }

// record writes an entry in the transaction.
func (s *Service) record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind entry.Kind, target entry.Ref, facts map[string]any) error {
	return s.rec.Record(ctx, tx, scope, entry.Entry{Kind: kind, Target: target, Facts: facts})
}

// projectRef names a Project as the target of an entry.
func projectRef(id uuid.UUID) entry.Ref { return entry.Ref{Kind: "project", ID: id} }

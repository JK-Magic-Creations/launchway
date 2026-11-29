package engine

import (
	"fmt"
	"math"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// ---- the policy ----

// CachePolicy is the configuration of caches: whether they are kept at all,
// and how much. It is held in the database, as the installation's default
// and as an override for a project, and an administrator changes it.
type CachePolicy struct {
	Enabled bool `json:"enabled"`
	// MaxProjectGiB is how much one project's entries may add up to, and
	// MaxEntryGiB the most one entry may hold. They are GiB, and may be
	// fractions (0.05 is about 51 MiB).
	MaxProjectGiB float64 `json:"max_project_gib"`
	MaxEntryGiB   float64 `json:"max_entry_gib"`
	// IdleDays is how long an entry nobody restored is kept.
	IdleDays int `json:"idle_days"`
	// MaxAgeDays is how old an entry may be, from when its contents were
	// started from scratch, before a restore treats it as missing; a cache's
	// own max_age may be shorter, never longer.
	MaxAgeDays int `json:"max_age_days"`
}

// The policy as compiled in: what an installation has until an
// administrator sets one.
var defaultCachePolicy = CachePolicy{Enabled: true, MaxProjectGiB: 10, MaxEntryGiB: 2, IdleDays: 7, MaxAgeDays: 7}

// CachePolicyView is a policy with where it comes from.
type CachePolicyView struct {
	CachePolicy
	// Source is project (this project's own), installation (set for every
	// project) or default (nothing was ever set: the values compiled in).
	Source string `json:"source"`
	// Project is the project an override is for; empty for the installation's.
	Project   string `json:"project,omitempty"`
	UpdatedAt int64  `json:"updated_at,omitempty"`
	UpdatedBy string `json:"updated_by,omitempty"`
}

// cacheLimits is a policy in bytes.
type cacheLimits struct {
	enabled         bool
	maxProject      int64
	maxEntry        int64
	idle            time.Duration
	maxAge          time.Duration
	source, project string
	updatedAt       int64
	updatedBy       string
}

const gib = float64(1 << 30)

func (l cacheLimits) view() CachePolicyView {
	return CachePolicyView{CachePolicy: CachePolicy{Enabled: l.enabled, MaxProjectGiB: float64(l.maxProject) / gib,
		MaxEntryGiB: float64(l.maxEntry) / gib, IdleDays: int(l.idle / (24 * time.Hour)), MaxAgeDays: int(l.maxAge / (24 * time.Hour))},
		Source: l.source, Project: l.project, UpdatedAt: l.updatedAt, UpdatedBy: l.updatedBy}
}

func limitsOf(p CachePolicy) cacheLimits {
	if p.MaxAgeDays == 0 {
		p.MaxAgeDays = defaultCachePolicy.MaxAgeDays
	}
	return cacheLimits{enabled: p.Enabled, maxProject: int64(math.Round(p.MaxProjectGiB * gib)),
		maxEntry: int64(math.Round(p.MaxEntryGiB * gib)), idle: time.Duration(p.IdleDays) * 24 * time.Hour, maxAge: time.Duration(p.MaxAgeDays) * 24 * time.Hour}
}

// CheckCachePolicy returns why a policy cannot be used, or nil.
func CheckCachePolicy(p CachePolicy) error {
	switch {
	case math.IsNaN(p.MaxProjectGiB) || math.IsInf(p.MaxProjectGiB, 0) || p.MaxProjectGiB < 1.0/1024 || p.MaxProjectGiB > 1<<20:
		return fmt.Errorf("%w: max_project_gib is between 0.001 (about 1 MiB) and 1048576", ErrInvalid)
	case math.IsNaN(p.MaxEntryGiB) || math.IsInf(p.MaxEntryGiB, 0) || p.MaxEntryGiB < 1.0/1024 || p.MaxEntryGiB > 1<<10:
		return fmt.Errorf("%w: max_entry_gib is between 0.001 (about 1 MiB) and 1024", ErrInvalid)
	case p.MaxEntryGiB > p.MaxProjectGiB:
		return fmt.Errorf("%w: max_entry_gib (%g) is more than max_project_gib (%g): an entry could never be kept", ErrInvalid, p.MaxEntryGiB, p.MaxProjectGiB)
	case p.IdleDays < 1 || p.IdleDays > 3650:
		return fmt.Errorf("%w: idle_days is between 1 and 3650", ErrInvalid)
	case p.MaxAgeDays < 0 || p.MaxAgeDays > 3650:
		return fmt.Errorf("%w: max_age_days is between 1 and 3650 (0 is the built-in 7)", ErrInvalid)
	}
	return nil
}

// readCacheLimits reads the policy that applies to a project of the Organization: its own, or the Organization's default
// (the row of the project ""), or the built-in one.
func (e *Engine) readCacheLimits(ct *store.CacheTx, project string) (cacheLimits, error) {
	for _, row := range []struct{ project, source string }{{project, "project"}, {"", "installation"}} {
		if row.project == "" && row.source == "project" {
			continue
		}
		var l cacheLimits
		// max_age_days is schema 35's; against an older database the column
		// is not there (and a failed statement would abort a PostgreSQL
		// transaction).
		p, ok, err := ct.ReadPolicy(row.project, e.knows(schemaCacheTrust))
		if err != nil {
			return l, err
		}
		if !ok {
			continue
		}
		l.maxProject, l.maxEntry, l.updatedAt, l.updatedBy = p.MaxProject, p.MaxEntry, p.UpdatedAt, p.UpdatedBy
		ageDays := p.MaxAgeDays
		if ageDays == 0 {
			ageDays = defaultCachePolicy.MaxAgeDays // a policy written before max age existed
		}
		l.enabled, l.idle, l.maxAge, l.source = p.Enabled, time.Duration(p.IdleDays)*24*time.Hour, time.Duration(ageDays)*24*time.Hour, row.source
		if row.source == "project" {
			l.project = project
		}
		return l, nil
	}
	l := limitsOf(defaultCachePolicy)
	l.source = "default"
	return l, nil
}

// cacheLimitsOf reads a project's policy on a transaction of the store's own.
func (e *Engine) cacheLimitsOf(sc store.Scope, project string) (l cacheLimits, err error) {
	err = e.cacheDo(sc, false, func(ct *store.CacheTx) error {
		l, err = e.readCacheLimits(ct, project)
		return err
	})
	return l, err
}

// CachePolicyFor returns the policy that applies to a project of the Organization: its own, or the Organization's.
func (e *Engine) CachePolicyFor(project string) (CachePolicyView, error) {
	return e.CachePolicyForOf(e.scope0(), project)
}

// CachePolicyForOf is CachePolicyFor for one Organization.
func (e *Engine) CachePolicyForOf(sc store.Scope, project string) (CachePolicyView, error) {
	if !e.knows(schemaCache) {
		return CachePolicyView{}, fmt.Errorf("%w: this server does not know build caches (schema %d)", ErrConflict, schemaCache)
	}
	l, err := e.cacheLimitsOf(sc, project)
	return l.view(), err
}

// CachePolicyInstallation returns the Organization's default policy.
func (e *Engine) CachePolicyInstallation() (CachePolicyView, error) {
	return e.CachePolicyInstallationOf(e.scope0())
}

// CachePolicyInstallationOf is CachePolicyInstallation for one Organization.
func (e *Engine) CachePolicyInstallationOf(sc store.Scope) (CachePolicyView, error) {
	if !e.knows(schemaCache) {
		return CachePolicyView{}, fmt.Errorf("%w: this server does not know build caches (schema %d)", ErrConflict, schemaCache)
	}
	l, err := e.cacheLimitsOf(sc, "")
	return l.view(), err
}

// SetCachePolicy replaces the Organization's default policy (project empty) or a project's override. It returns the
// policy that applied before and after.
func (e *Engine) SetCachePolicy(project string, p CachePolicy, actor string) (before, after CachePolicyView, err error) {
	return e.SetCachePolicyOf(e.scope0(), project, p, actor)
}

// SetCachePolicyOf is SetCachePolicy for one Organization.
func (e *Engine) SetCachePolicyOf(sc store.Scope, project string, p CachePolicy, actor string) (before, after CachePolicyView, err error) {
	if !e.knows(schemaCache) {
		return before, after, fmt.Errorf("%w: this server does not know build caches (schema %d)", ErrConflict, schemaCache)
	}
	if err := CheckCachePolicy(p); err != nil {
		return before, after, err
	}
	l := limitsOf(p)
	err = e.cacheDo(sc, true, func(ct *store.CacheTx) error {
		b, err := e.readCacheLimits(ct, project)
		if err != nil {
			return err
		}
		before = b.view()
		if err := ct.SetPolicy(project, store.CachePolicyRow{Enabled: l.enabled, MaxProject: l.maxProject, MaxEntry: l.maxEntry, IdleDays: p.IdleDays,
			MaxAgeDays: int(l.maxAge / (24 * time.Hour)), UpdatedAt: e.now().UnixMilli(), UpdatedBy: actor}); err != nil {
			return err
		}
		a, err := e.readCacheLimits(ct, project)
		after = a.view()
		return err
	})
	return before, after, err
}

// ClearCachePolicy removes a project's override, so the Organization's default policy applies to it again.
func (e *Engine) ClearCachePolicy(project, actor string) (before, after CachePolicyView, err error) {
	return e.ClearCachePolicyOf(e.scope0(), project, actor)
}

// ClearCachePolicyOf is ClearCachePolicy for one Organization.
func (e *Engine) ClearCachePolicyOf(sc store.Scope, project, actor string) (before, after CachePolicyView, err error) {
	if !e.knows(schemaCache) {
		return before, after, fmt.Errorf("%w: this server does not know build caches (schema %d)", ErrConflict, schemaCache)
	}
	if project == "" {
		return before, after, fmt.Errorf("%w: the installation's policy cannot be removed, only changed", ErrInvalid)
	}
	err = e.cacheDo(sc, true, func(ct *store.CacheTx) error {
		b, err := e.readCacheLimits(ct, project)
		if err != nil {
			return err
		}
		before = b.view()
		if err := ct.ClearPolicy(project); err != nil {
			return err
		}
		a, err := e.readCacheLimits(ct, project)
		after = a.view()
		return err
	})
	return before, after, err
}

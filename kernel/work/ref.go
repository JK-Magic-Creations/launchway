package work

import (
	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Ref names a job whose handler works outside any transaction (the long form): its Organization, its id, its kind and which
// attempt this is. It opens nothing and writes nothing: what the handler found is written by the short unit it returns, which the
// jobs server runs in a transaction of its own.
type Ref struct {
	scope   tenancy.Scope
	job     uuid.UUID
	kind    string
	attempt int
}

// NewRef makes the Ref of a job. Only the jobs server makes one (rule work-mint).
func NewRef(scope tenancy.Scope, job uuid.UUID, kind string, attempt int) Ref {
	return Ref{scope: scope, job: job, kind: kind, attempt: attempt}
}

// Organization is the id of the job's Organization.
func (r Ref) Organization() uuid.UUID { return r.scope.Organization().ID() }

// Job is the job's id.
func (r Ref) Job() uuid.UUID { return r.job }

// Kind is the job's kind.
func (r Ref) Kind() string { return r.kind }

// Attempt is which try of the job this is, from one.
func (r Ref) Attempt() int { return r.attempt }

// RefScope is the Organization of the job as the kernel names it, for a part of the kernel that does its own work for the job
// (blob storage). Only those parts call it (rule ref-scope), and a module can hold no value of the type (rule scope-type).
func RefScope(r Ref) tenancy.Scope { return r.scope }

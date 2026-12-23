package pipelines

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// DecidePush is decidePush, for the tests of the matching that stand outside the package.
var DecidePush = decidePush

// PushHeldBackoffMax is the longest wait between two looks at a start held at a limit.
const PushHeldBackoffMax = pushHeldBackoffMax

// GrantCovers is Grant.covers, for the tests of what a grant covers; SecretRef is the reference it is asked about.
func GrantCovers(g Grant, ref SecretRef) bool { return g.covers(ref) }

// SecretRef is a secret reference, as the kernel names it.
type SecretRef = keys.SecretRef

// TimesOfRefs is timesOfRefs, for a pipeline that names the refs of had and stores the times of since.
func TimesOfRefs(had []string, since []byte, refs []string, now time.Time) ([]byte, error) {
	return timesOfRefs(pipelinesdb.PipelinesPipeline{SecretRefs: had, SecretRefsSince: since}, refs, now)
}

// ByteStore and ObjectRead are the module's view of the bytes of its steps, for the tests that stand a store of their own in place of the
// kernel's.
type (
	ByteStore  = byteStore
	ObjectRead = objectRead
)

// ModuleWith is the module with a store of its own for the bytes of its steps.
func ModuleWith(s ByteStore) Module { return Module{store: s} }

// ModuleWithCheck is the module with a reading of definitions of its own.
func ModuleWithCheck(check func(ctx context.Context, definition, path, pipeline string) (Checked, error)) Module {
	return Module{check: check}
}

// UseByteStore gives the work on Flights a store of its own for the bytes of its steps.
func (f *Flights) UseByteStore(s ByteStore) *Flights {
	f.blobs = s
	return f
}

// MessageSealer is what seals and opens the messages of tests.
type MessageSealer = messageSealer

// UseSealer gives the work on Flights what seals the messages of tests, as the kit does.
func (f *Flights) UseSealer(s MessageSealer) *Flights {
	f.sealer = s
	return f
}

// SetReleaseBatch sets how many objects one step of a removal lets go of.
func (r *Records) SetReleaseBatch(n int) { r.releaseBatch = n }

// FileBound is the longest definition file, and Check the planner's own check of the result a Station reports, for the tests of the one
// bound the planner and the check of a text share.
func FileBound() int { return fileBound() }

// Check says whether the result is one the planner accepts.
func (r PlanResult) Check() error { return r.check() }

// ExplainStep is what the API says of a step in words.
func ExplainStep(s Step) string { return s.explain() }

// StepAsShown is a step as the API answers it.
func StepAsShown(s Step) StepBody { return stepBodyOf(s) }

// FlightAsShown is a Flight as the API answers it.
func FlightAsShown(f Flight) FlightBody { return flightBodyOf(f) }

// WithheldForEvent is why a Flight that an event started, and that has nothing kept about its secrets, is given none.
func WithheldForEvent(event string) string {
	return WithheldOn(event, "main", "refs/heads/*")
}

// WithheldOn is why a Flight at a ref, which is its full name, is given no secret by a pipeline whose patterns are these, when nothing was kept
// about its secrets. It is empty when it is given them.
func WithheldOn(event, ref string, patterns ...string) string {
	repository, kind := uuid.New(), RefPull
	return secretsWithheldFor(pipelinesdb.PipelinesPipeline{RepositoryID: &repository, SecretRefs: patterns},
		pipelinesdb.PipelinesFlight{Event: &event, Ref: ref, RefKind: &kind, CreatedAt: time.Unix(1, 0)}, defaultBranch{name: "main"})
}

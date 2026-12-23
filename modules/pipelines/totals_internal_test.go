package pipelines

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

type kindsQueued []string

func (q *kindsQueued) EnqueueFor(_ context.Context, _ *work.Unit, kind string, _ any, _ ...jobs.Option) (jobs.JobID, error) {
	*q = append(*q, kind)
	return jobs.JobID{}, nil
}

// Whether the default branch is failing is counted again when another branch becomes the default one, and only then.
func TestAnotherDefaultBranchHasTheFlightsCountedAgain(t *testing.T) {
	var queued kindsQueued
	r := &Records{register: register{places: &projects.Units{}}, queue: &queued}
	for _, is := range []Pipeline{{DefaultBranch: "main"}, {DefaultBranch: "release"}} {
		if err := r.afterChange(t.Context(), nil, uuid.New(), Pipeline{DefaultBranch: "main"}, is); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(queued, kindsQueued{KindCount}) {
		t.Errorf("queued %q, want one count", []string(queued))
	}
}

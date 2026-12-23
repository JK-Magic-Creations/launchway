package pipelines

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A star of secret_refs stays within one name of the ref, two of them too, as the Station and the documentation say.
func TestAStarOfSecretRefsNeverCrossesASlashOnTheServer(t *testing.T) {
	linked, branch := uuid.New(), RefBranch
	for ref, want := range map[string]string{"main": "", "release/1": "", "release/1/try": WithheldRef} {
		pr := pipelinesdb.PipelinesPipeline{RepositoryID: &linked, SecretRefs: []string{"refs/heads/release/**"}}
		fl := pipelinesdb.PipelinesFlight{Ref: ref, TriggerRefKind: &branch, CreatedAt: time.Now()}
		if got := secretsWithheldFor(pr, fl, defaultBranch{name: "main"}); got != want {
			t.Errorf("the branch %s: withheld %q, want %q", ref, got, want)
		}
	}
}

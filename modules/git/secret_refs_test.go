package git_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// secretsAt makes the pipeline deploy use its secrets at the refs given.
func (w *judgeWorld) secretsAt(refs ...string) {
	w.h.SetSecretsReachForTest(func(_ context.Context, _ *work.Unit, repo uuid.UUID, _ string, asked []string) (map[string]string, map[string]bool, error) {
		out := map[string]string{}
		for _, ref := range asked {
			if repo == w.repo && slices.Contains(refs, ref) {
				out[ref] = "deploy"
			}
		}
		return out, nil, nil
	})
}

// holding answers that the caller holds these permissions and no other.
func (w *judgeWorld) holding(permissions ...string) {
	w.h.SetHoldsForTest(func(_ context.Context, _ entry.Actor, _, permission string) (bool, error) {
		return slices.Contains(permissions, permission), nil
	})
}

// A ref a pipeline may use its secrets at is held as the default branch is: it is made and moved by one who holds the right to the default
// branch, and anyone who may push deletes it. The switch that opens the default branch does not open it. The pipeline is named to one who may
// read pipelines and to nobody else.
func TestARefThatMayUseSecretsAsksForTheRightToTheDefaultBranch(t *testing.T) {
	w := newJudgeWorld(t)
	w.secretsAt("refs/heads/live", "refs/tags/v1")
	w.openDefault(t, git.DefaultPushOpen)
	for name, c := range map[string]struct {
		holds []string
		names bool
	}{"one who may not read pipelines": {nil, false}, "one who may": {[]string{"pipelines.read"}, true}} {
		w.holding(c.holds...)
		for _, change := range []api.RefChange{update("refs/heads/live"), make1("refs/heads/live"), make1("refs/tags/v1")} {
			_, err := w.judge(t, uuid.New(), update("refs/heads/topic"), change)
			said := refused(t, err)
			if !strings.Contains(said, change.Ref+": it is a ref that may use secrets") || !strings.Contains(said, "open a pull request") || strings.Contains(said, "topic:") {
				t.Errorf("%s: %s", name, said)
			}
			if strings.Contains(said, "deploy") != c.names {
				t.Errorf("%s: whether the pipeline is named: %s", name, said)
			}
		}
	}
	w.holding()
	if _, err := w.judge(t, uuid.New(), del("refs/heads/live"), update("refs/heads/trunk"), update("refs/heads/topic")); err != nil {
		t.Errorf("a deletion, the open default branch and a free branch: %v", err)
	}
	w.holding("git.push_default")
	if _, err := w.judge(t, uuid.New(), update("refs/heads/live"), make1("refs/tags/v1")); err != nil {
		t.Errorf("one who holds the right: %v", err)
	}
}

// When it cannot be told which refs may use secrets the push is refused, with no words of a rule.
func TestSecretRefsThatCannotBeReadRefuseThePush(t *testing.T) {
	w := newJudgeWorld(t)
	w.h.SetSecretsReachForTest(func(context.Context, *work.Unit, uuid.UUID, string, []string) (map[string]string, map[string]bool, error) {
		return nil, nil, errors.New("no answer")
	})
	_, err := w.judge(t, uuid.New(), update("refs/heads/topic"))
	var r *api.RefusedPush
	if err == nil || errors.As(err, &r) {
		t.Errorf("answered %v", err)
	}
}

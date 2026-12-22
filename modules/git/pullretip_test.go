package git_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// A job whose payload names no repository, no pull request or is no payload at all fails at once with a plain error, whatever the job is.
func TestAJobWhosePayloadIsNotOneFailsAtOnce(t *testing.T) {
	w := newMirrorWorld(t)
	ctx := t.Context()
	org := w.scope.Organization().ID()
	for name, run := range map[string]func([]byte) error{
		"retip":  func(p []byte) error { _, err := w.h.RetipPull(ctx, org, p); return err },
		"read":   func(p []byte) error { _, err := w.h.ReadPulls(ctx, org, p); return err },
		"branch": func(p []byte) error { _, err := w.h.SettleBranch(ctx, org, p); return err },
		"purge": func(p []byte) error {
			var err error
			w.do(t, func(ctx context.Context, u *work.Unit) error { err = w.h.PurgeStep(ctx, u, p); return nil })
			return err
		},
	} {
		for _, payload := range []string{`not json`, `{"repository":"nobody"}`} {
			if err := run([]byte(payload)); err == nil {
				t.Errorf("%s with the payload %q: no error", name, payload)
			}
		}
	}
	if _, err := w.h.RetipPull(ctx, org, []byte(`{"repository":"`+uuid.NewString()+`","pull_request":"nobody"}`)); err == nil {
		t.Error("a retip that names no pull request: no error")
	}
	for _, rest := range []string{`"branch":"","push_order":1`, `"branch":"topic","push_order":0`} {
		if _, err := w.h.SettleBranch(ctx, org, []byte(`{"repository":"`+uuid.NewString()+`",`+rest+`}`)); err == nil {
			t.Errorf("a read of a branch that names no branch or no push (%s): no error", rest)
		}
	}
}

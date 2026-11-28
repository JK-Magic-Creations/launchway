package gitea

import (
	"testing"

	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/forge/forgetest"
)

func TestHookAdmin(t *testing.T) {
	f := newFixture(t, forge.KindGitea)
	forgetest.RunHooks(t, forgetest.HookHarness{Admin: f.p, Repo: f.repo,
		Count: func() int { return len(f.h.Hooks.Snapshot()) },
		Secret: func(url string) string {
			for _, h := range f.h.Hooks.Snapshot() {
				if h.URL == url {
					return h.Secret
				}
			}
			return ""
		},
		Pings: func() int {
			return func() int {
				n := 0
				for _, h := range f.h.Hooks.Snapshot() {
					n += h.Pings
				}
				return n
			}()
		},
	})
	f.noViolations(t)
}

func TestHookAdminAnswersARefusal(t *testing.T) {
	f := newFixture(t, forge.KindGitea)
	f.h.Hooks.Refuse = 403
	if _, err := f.p.CreateHook(t.Context(), f.repo, forge.HookSpec{URL: "https://x.example.com/h", Secret: "abcdefghijklmnop", Events: forge.HookEvents}); err == nil {
		t.Fatal("a host that refuses hook administration must give an error")
	}
}

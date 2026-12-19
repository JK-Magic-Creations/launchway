package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

const advertise = "/info/refs?service=git-upload-pack"

// advertiseFixture lets the fake Git answer an advertisement.
func (w *gitDoorWorld) advertiseFixture() {
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, err := io.WriteString(p.Stdout, "0000")
		return err
	})
}

// One server answers at the bare address and, when the deployment says so, at the /git form its addresses were written with: the
// same repository fetches at both, and with only the bare form the /git form is not found.
func TestTheSameRepositoryAnswersAtTheBareAddressAndAtTheGitFormWhenBothAreConfigured(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	w.advertiseFixture()
	bare := host + "/acme/open.git" + advertise
	old := host + "/git/acme/open.git" + advertise
	only := w.handler(t)
	if status, _ := transportRequest(t, only, http.MethodGet, old, "", nil); status != http.StatusNotFound {
		t.Errorf("the /git form with only the bare form configured: %d, want 404", status)
	}
	if status, _ := transportRequest(t, only, http.MethodGet, bare, "", nil); status != http.StatusOK {
		t.Errorf("the bare form: %d, want 200", status)
	}
	w.parts.prefixes = []string{"", "/git"}
	both := w.handler(t)
	for _, target := range []string{bare, old} {
		if status, body := transportRequest(t, both, http.MethodGet, target, "", nil); status != http.StatusOK || !strings.Contains(body, "# service=git-upload-pack") {
			t.Errorf("%s with both configured: %d %q", target, status, body)
		}
	}
}

// A repository that was renamed still fetches at its old name: the record leads the old name to the repository, and the
// transport serves it by the id the record gave.
func TestAnOldNameStillFetchesAfterARename(t *testing.T) {
	w := newGitDoorWorld(t)
	made := w.create(t, "open", gitmodule.Public)
	w.advertiseFixture()
	units := worktest.Units{Module: gitmodule.Name, Recorder: w.rec, Checker: w.units}
	renamed := "opened"
	if err := units.Do(actortest.User(t.Context(), uuid.New(), uuid.New()), w.scope, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.hosting.Update(ctx, u, made.ID, made.Version, gitmodule.Change{Name: &renamed})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h := w.handler(t)
	for _, name := range []string{"opened", "open"} {
		if status, body := transportRequest(t, h, http.MethodGet, host+"/acme/"+name+".git"+advertise, "", nil); status != http.StatusOK || !strings.Contains(body, "# service=git-upload-pack") {
			t.Errorf("%s: %d %q", name, status, body)
		}
	}
}

// The server does not make a door whose extra prefix begins with a word an Organization can hold: the start is refused, and the
// reason names the word.
func TestAPrefixAnOrganizationCouldHoldRefusesTheDoorAtStart(t *testing.T) {
	w := newGitDoorWorld(t)
	var refused error
	w.serverWith(t, func(srv *role.Server) (http.Handler, error) {
		bad := w.parts
		bad.prefixes = []string{"", "/acme"}
		_, refused = makeGitDoor(bad, nil, api.DenyAll(), w.clk, srv)
		return makeGitDoor(w.parts, nil, api.DenyAll(), w.clk, srv)
	})
	if refused == nil || !strings.Contains(refused.Error(), `"acme"`) {
		t.Errorf("a prefix an Organization may take: %v, want a refusal that names the word", refused)
	}
}

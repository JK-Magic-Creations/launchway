package flight

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
)

const heldRead = "lwj_test-only-not-a-credential"

func holds(t *testing.T, dir, text string) bool {
	t.Helper()
	found := false
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	if err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return werr
		}
		raw, rerr := fs.ReadFile(root.FS(), path)
		found = found || bytes.Contains(raw, []byte(text))
		return rerr
	}); err != nil {
		t.Fatal(err)
	}
	return found
}

// The plan is read with the token the server made for the item, and no store or ceiling is asked for it.
func TestThePlanOfAHostedRepositoryIsReadWithTheItemsToken(t *testing.T) {
	m := &fakeModule{plan: `{"repository_url":"https://git.example.invalid/acme/payments.git","clone_token":"` + heldRead + `","ref":"main","definition_path":"a.yaml"}`}
	g := &fakeGit{ref: git.FileRef{Commit: commitID, Kind: git.RefBranch}}
	if _, err := (&PlanHandler{Git: g, Caller: callerOfModule(m)}).Handle(t.Context(), work(t, 1)); err != nil {
		t.Fatal(err)
	}
	if len(g.sources) != 1 || g.sources[0].Auth.Token != heldRead || g.sources[0].Auth.Credential != "" || g.sources[0].URL != "https://git.example.invalid/acme/payments.git" {
		t.Fatalf("the sources read: %+v", g.sources)
	}
	if strings.Contains(m.allBodies(), heldRead) {
		t.Error("the token was sent back to the server")
	}
}

// The step's clone uses the token and the step itself is given nothing of it: not its environment, not its notes, not its log or its
// workspace, not the Station's log, and nothing sent to the server. A Station that reads no secrets is enough.
func TestTheStepOfAHostedRepositoryNeverSeesTheItemsToken(t *testing.T) {
	var seen agent.Step
	r := newRig(t, func(w *stepWork) { w.Credential, w.CloneToken = nil, heldRead }, func(out io.Writer, s agent.Step) (agent.Outcome, error) {
		seen = s
		_, err := io.WriteString(out, strings.Join(s.Env, "\n"))
		return agent.Outcome{}, err
	})
	var logged bytes.Buffer
	r.h.Log = slog.New(slog.NewTextHandler(&logged, nil))
	if _, sent, err := r.handle(work(t, 1)); err != nil || sent.Outcome != "succeeded" {
		t.Fatalf("%+v, %v", sent, err)
	}
	if len(r.g.sources) != 1 || r.g.sources[0].Auth.Token != heldRead {
		t.Fatalf("the clone: %+v", r.g.sources)
	}
	for name, text := range map[string]string{"the environment": strings.Join(seen.Env, "\n"), "the notes": strings.Join(seen.Notes, "\n"),
		"the commands": strings.Join(seen.Commands, "\n"), "the masked values": strings.Join(seen.Secrets, "\n"), "the Station's log": logged.String(), "what was sent": r.m.allBodies()} {
		if strings.Contains(text, heldRead) {
			t.Errorf("%s holds the token", name)
		}
	}
	if holds(t, r.dirs.logs, heldRead) || holds(t, r.dirs.ws, heldRead) {
		t.Error("a file of the step holds the token")
	}
}

// A repository the Station could not read is reported by its reason, and the Station says one line of it that names no address and no
// credential.
func TestARepositoryThatCannotBeReadIsReportedByItsReason(t *testing.T) {
	for reason, said := range map[string]string{"credential_refused": "fatal: Authentication failed for 'https://***@h/r'", "unreachable": "fatal: unable to access 'https://h/r': Failed to connect to h port 443"} {
		failure := &git.CommandError{Op: "fetch", Output: said}
		var logged bytes.Buffer
		log := slog.New(slog.NewTextHandler(&logged, nil))

		m := &fakeModule{plan: `{"repository_url":"https://git.example.invalid/acme/payments.git","clone_token":"` + heldRead + `","ref":"main","definition_path":"a.yaml"}`}
		if _, err := (&PlanHandler{Git: &fakeGit{fetchEr: failure}, Caller: callerOfModule(m), Log: log}).Handle(t.Context(), work(t, 1)); err != nil {
			t.Fatal(err)
		}
		var plan planResult
		if err := json.Unmarshal([]byte(m.last(t).body), &plan); err != nil || plan.Code != reason {
			t.Errorf("the plan result of %s: %+v %v", reason, plan, err)
		}

		r := newRig(t, func(w *stepWork) { w.Credential, w.CloneToken, w.Flight = nil, heldRead, uuid.NewString() }, nil)
		r.g.cloneEr, r.h.Log = failure, log
		if _, sent, err := r.handle(work(t, 1)); err != nil || sent.Code != reason || r.e.pulls != 0 {
			t.Errorf("the step result of %s: %+v %v", reason, sent, err)
		}
		if got := strings.Count(logged.String(), "could not read the repository"); got != 2 || strings.Count(logged.String(), "reason="+reason) != 2 {
			t.Errorf("the Station's log of %s: %s", reason, logged.String())
		}
		if strings.Contains(logged.String(), heldRead) || strings.Contains(logged.String(), "https://") {
			t.Errorf("the log says too much: %s", logged.String())
		}
	}
}

// A repository that is not there is said as that, and a server from before the code is told the one it knows.
func TestARepositoryThatIsNotThere(t *testing.T) {
	failure := &git.CommandError{Op: "fetch", Output: "fatal: repository 'https://***@h/r/' not found"}
	for name, c := range map[string]struct {
		refusal error
		want    string
	}{"a server that knows the code": {want: "no_repository"}, "an older server": {refusal: &client.Error{Status: http.StatusUnprocessableEntity}, want: "git_failed"}} {
		m := &fakeModule{plan: `{"repository_url":"https://git.example.invalid/acme/payments.git","clone_token":"` + heldRead + `","ref":"main","definition_path":"a.yaml"}`}
		if c.refusal != nil {
			m.failure = map[string]error{"plan-result": c.refusal}
		}
		_, err := (&PlanHandler{Git: &fakeGit{fetchEr: failure}, Caller: callerOfModule(m)}).Handle(t.Context(), work(t, 1))
		var plan planResult
		if (err != nil) != (c.refusal != nil) || json.Unmarshal([]byte(m.last(t).body), &plan) != nil || plan.Code != c.want {
			t.Errorf("%s: %+v %v", name, plan, err)
		}
	}
}

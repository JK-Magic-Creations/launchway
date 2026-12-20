package role

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// sshRun serves one command through ServeSSH as the connection of a key would, with the client's bytes given up front, and returns the
// status, what the server answered and what the person would read.
func (h *harness) sshRun(service string, org, repo uuid.UUID, protocol string, in []byte) (int, string, string) {
	h.t.Helper()
	var out, errOut bytes.Buffer
	status := h.srv.ServeSSH(h.t.Context(), SSHRequest{Service: service, Organization: org, Repository: repo, Client: netip.MustParseAddr("192.0.2.7"),
		Protocol: protocol, In: bytes.NewReader(in), Out: &out, Err: &errOut, Interrupt: func() {}})
	return status, out.String(), errOut.String()
}

func TestAFetchOverSSHIsServedByGitAndEndsWithTheClientsFlush(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{readers: people("")})
	status, out, said := h.sshRun("git-upload-pack", org, repo, "", []byte("0000"))
	if status != 0 || !strings.Contains(out, "version 1") && !strings.Contains(out, "capabilities") && !strings.Contains(out, "agent=") {
		t.Fatalf("a fetch: %d %q %q", status, out, said)
	}
	if status, out, _ = h.sshRun("git-upload-pack", org, repo, "version=2", []byte("0000")); status != 0 || !strings.Contains(out, "version 2") {
		t.Fatalf("a fetch with protocol version 2: %d %q", status, out)
	}
	if got := h.rec.observed(); len(got) == 0 || got[len(got)-1].Transport != TransportSSH || got[len(got)-1].Outcome != OutcomeOK {
		t.Errorf("the observation: %+v", got)
	}
}

func TestAPushOverSSHIsJudgedAndMovesTheRefAndIsNoticed(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("")})
	c := h.client("")
	work := c.workdir("unused")
	id := c.commit(work, "a.txt", "one\n", "first")
	zero := strings.Repeat("0", 40)
	body := pushBody(t, c, work, pushCommand{zero, id, "refs/heads/main", "report-status side-band-64k"})
	status, out, said := h.sshRun("git-receive-pack", org, repo, "", body)
	if status != 0 || !strings.Contains(out, "unpack ok") {
		t.Fatalf("a push: %d %q %q", status, out, said)
	}
	if !strings.Contains(h.refsOf(t, org, repo), id) {
		t.Errorf("the ref did not move: %s", h.refsOf(t, org, repo))
	}
	h.rec.until(t, 5e9, "the notice of the push", func(pushes, _ int) bool { return pushes == 1 })
	if got := h.rec.received(); got[0].Updates[0].Ref != "refs/heads/main" || got[0].State != PushDone {
		t.Errorf("the notice: %+v", got)
	}
	// A flush alone is a push of nothing.
	if status, _, _ = h.sshRun("git-receive-pack", org, repo, "", []byte("0000")); status != 0 {
		t.Errorf("a push of nothing: %d", status)
	}
}

func TestAPushOverSSHRefusedByTheGateOrTheCallersRightChangesNothing(t *testing.T) {
	zero := strings.Repeat("0", 40)
	h := newHarness(t, func(c *Config) { c.Gate = refusing("refs/heads/main") })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("")})
	c := h.client("")
	work := c.workdir("unused")
	id := c.commit(work, "a.txt", "one\n", "first")
	body := pushBody(t, c, work, pushCommand{zero, id, "refs/heads/main", "report-status"})
	status, _, said := h.sshRun("git-receive-pack", org, repo, "", body)
	if status == 0 || !strings.Contains(said, "protected") || strings.Contains(h.refsOf(t, org, repo), id) {
		t.Errorf("a protected ref: %d %q", status, said)
	}
	// A reader may fetch and is told it may not push; nothing is said of a repository the caller may not read.
	reader, other := newID(t), newID(t)
	h.repository(org, reader, "main", policy{readers: people("")})
	if status, _, said = h.sshRun("git-receive-pack", org, reader, "", body); status == 0 || !strings.Contains(said, "not push") {
		t.Errorf("a reader's push: %d %q", status, said)
	}
	h.repository(org, other, "main", policy{})
	_, _, hidden := h.sshRun("git-upload-pack", org, other, "", []byte("0000"))
	_, _, missing := h.sshRun("git-upload-pack", org, newID(t), "", []byte("0000"))
	if hidden != missing || hidden == "" {
		t.Errorf("a private repository is told apart from a missing one: %q and %q", hidden, missing)
	}
}

func TestACommandOverSSHThatIsNotWellFormedIsRefused(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("")})
	if status, _, _ := h.sshRun("git-upload-pack", org, repo, "", nil); status == 0 {
		t.Error("a fetch the client never answered ended well")
	}
	if status, _, _ := h.sshRun("git-receive-pack", org, repo, "", []byte("00xx")); status == 0 {
		t.Error("a push of garbage ended well")
	}
	if _, err := CheckProtocol("version=2"); err != nil {
		t.Error(err)
	}
	if _, err := CheckProtocol(strings.Repeat("x", 100)); err == nil {
		t.Error("a protocol value of 100 bytes was accepted")
	}
	_ = io.EOF
}

// A command whose credential is no longer accepted (a key removed since the connection signed in) is refused with a sentence and logged
// at Info, as the refusal it is; any other failure of the Authorizer is an error of the server, logged as one.
func TestACommandWithACredentialThatIsNoLongerAcceptedIsRefusedAndNotLoggedAsAFailure(t *testing.T) {
	var logged bytes.Buffer
	h := newHarness(t, func(c *Config) { c.Logger = slog.New(slog.NewTextHandler(&logged, nil)) })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true})
	h.auth.err = CredentialRefused{}
	status, out, said := h.sshRun("git-upload-pack", org, repo, "", []byte("0000"))
	if status == 0 || out != "" || !strings.Contains(said, "key is no longer accepted") || strings.Contains(said, "could not be checked") {
		t.Errorf("a refused credential: %d %q %q", status, out, said)
	}
	if strings.Contains(logged.String(), "level=ERROR") {
		t.Errorf("a refused credential was logged as an error: %s", logged.String())
	}
	if !strings.Contains(logged.String(), "level=INFO") {
		t.Errorf("a refused credential was not logged at all: %s", logged.String())
	}
	logged.Reset()
	h.auth.err = errors.New("the control plane is unreachable")
	if _, _, said = h.sshRun("git-upload-pack", org, repo, "", []byte("0000")); !strings.Contains(said, "could not be checked") || !strings.Contains(logged.String(), "level=ERROR") {
		t.Errorf("a failure of the Authorizer: %q %s", said, logged.String())
	}
}

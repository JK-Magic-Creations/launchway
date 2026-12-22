package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// deployWorld is the SSH world with the identity part's own Authorizer, the repositories payments and ledger, and the Organization's
// Owner, who adds deploy keys by the API.
type deployWorld struct {
	*sshWorld
	payments, ledger string // the ids of the repositories
}

func startDeployWorld(t *testing.T) *deployWorld {
	t.Helper()
	w := &deployWorld{sshWorld: startSSHWorldWith(t, new(atomic.Bool), nil)}
	w.waitRepository()
	w.payments = w.repositoryID("payments")
	status, body := w.call("POST", "/v1/organizations/acme/git/repositories", map[string]string{"name": "ledger"}, "Idempotency-Key", "make-ledger")
	if status != 201 {
		t.Fatalf("make the second repository: %d %s", status, body)
	}
	w.ledger = w.repositoryID("ledger")
	// The repository's directory is made by a job: until it is there nothing, a key that reaches the repository included, can fetch.
	probe, found := context.WithTimeout(t.Context(), 30*time.Second)
	defer found()
	var last error
	err := wait.Every(probe, 200*time.Millisecond, func(ctx context.Context) {
		if _, last = w.gitIn(ctx, w.home, w.keyFile, "ls-remote", w.url("acme/ledger.git")); last == nil {
			found()
		}
	})
	if last != nil {
		t.Fatalf("the second repository never appeared on disk: %v (%v)", last, err)
	}
	return w
}

func (w *deployWorld) repositoryID(name string) string {
	w.t.Helper()
	status, body := w.call("GET", "/v1/organizations/acme/git/repositories/"+name, nil)
	var got struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &got); status != 200 || err != nil || got.ID == "" {
		w.t.Fatalf("read the repository %s: %d %s", name, status, body)
	}
	return got.ID
}

// addDeployKey makes a key file and adds its public half as a deploy key of acme, and returns the file and the key's id.
func (w *deployWorld) addDeployKey(name string, write bool, repositories ...string) (string, string) {
	w.t.Helper()
	file, line := ownerKey(w.t, w.home, name)
	body := map[string]any{"name": name, "public_key": line, "repositories": repositories}
	if write {
		body["access"] = "write"
	}
	status, answer := w.call("POST", "/v1/organizations/acme/deploy-keys", body)
	var added struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(answer, &added); status != 201 || err != nil {
		w.t.Fatalf("add the deploy key: %d %s", status, answer)
	}
	return file, added.ID
}

// A deploy key reads the repositories it names over real SSH and no others, a read key cannot push, a write key pushes to the repository it
// names and to no other, a rename of a repository changes nothing about the key, and a removed key is refused at once.
func TestADeployKeyReachesOnlyItsRepositoriesOverRealSSH(t *testing.T) {
	w := startDeployWorld(t)
	reader, readerID := w.addDeployKey("reader", false, w.payments)
	writer, _ := w.addDeployKey("writer", true, w.payments)

	// A repository that is not one of the Organization's is refused when the key is added, by name.
	stray := "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a92"
	status, answer := w.call("POST", "/v1/organizations/acme/deploy-keys", map[string]any{"name": "stray", "public_key": strayLine(t, w.home), "repositories": []string{w.payments, stray}})
	if status != 422 || !strings.Contains(string(answer), stray) {
		t.Errorf("a key naming a repository that is not there: %d %s", status, answer)
	}
	if out, err := w.git(w.home, reader, "ls-remote", w.url("acme/payments.git")); err != nil {
		t.Fatalf("a read key could not fetch the repository it names: %v\n%s", err, out)
	}
	for _, name := range []string{"acme/ledger.git", "acme/missing.git", "beta/payments.git"} {
		if out, err := w.git(w.home, reader, "ls-remote", w.url(name)); err == nil {
			t.Errorf("a key reached %s outside its set: %s", name, out)
		}
	}
	work := t.TempDir()
	for _, args := range [][]string{{"init"}, {"commit", "--allow-empty", "-m", "first"}} {
		if out, err := w.git(work, reader, args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if out, err := w.git(work, reader, "push", w.url("acme/payments.git"), "HEAD:refs/heads/main"); err == nil {
		t.Errorf("a read-only key pushed: %s", out)
	}
	w.writesButNotTheDefaultBranch(work, writer)
	if out, err := w.git(work, writer, "push", w.url("acme/ledger.git"), "HEAD:refs/heads/main"); err == nil {
		t.Errorf("a write key pushed outside its set: %s", out)
	}
	// The person's own key is the person's, and the owner still reaches both repositories with it.
	if out, err := w.git(w.home, w.keyFile, "ls-remote", w.url("acme/ledger.git")); err != nil {
		t.Errorf("the owner's key lost a repository: %v\n%s", err, out)
	}

	w.renameKeepsAccess(reader)

	// Removal takes effect at once.
	if status, body := w.call("DELETE", "/v1/organizations/acme/deploy-keys/"+readerID, nil); status != 204 {
		t.Fatalf("remove the key: %d %s", status, body)
	}
	if out, err := w.git(w.home, reader, "ls-remote", w.url("acme/billing.git")); err == nil {
		t.Errorf("a removed key still signs in: %s", out)
	}
}

// A connection that is open when its deploy key is removed is refused at its next command; a repository that is deleted answers as a missing
// one to a key that named it.
func TestAnOpenConnectionOfARemovedDeployKeyIsRefusedAtItsNextCommand(t *testing.T) {
	w := startDeployWorld(t)
	file, id := w.addDeployKey("long-lived", false, w.payments)
	raw, err := os.ReadFile(filepath.Clean(file))
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(t.Context(), "tcp", w.address)
	if err != nil {
		t.Fatal(err)
	}
	cc, chans, reqs, err := ssh.NewClientConn(conn, w.address, &ssh.ClientConfig{User: "git", Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.FixedHostKey(w.hostKey), Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("the deploy key did not sign in: %v", err)
	}
	client := ssh.NewClient(cc, chans, reqs)
	t.Cleanup(func() {
		if cerr := client.Close(); cerr != nil {
			t.Logf("closing the connection: %v", cerr)
		}
	})
	// A command that is served prints the advertisement of the repository's refs; one that is refused prints nothing. Both end with a
	// failure here, because the test sends no request after the advertisement.
	command := func(address string) (string, string) {
		session, serr := client.NewSession()
		if serr != nil {
			t.Fatalf("a session on the connection: %v", serr)
		}
		var out, errOut bytes.Buffer
		session.Stdout, session.Stderr = &out, &errOut
		session.Stdin = strings.NewReader("")
		t.Logf("git-upload-pack %s: %v", address, session.Run("git-upload-pack '"+address+"'"))
		if cerr := session.Close(); cerr != nil && !errors.Is(cerr, io.EOF) {
			t.Logf("closing the session: %v", cerr)
		}
		return out.String(), errOut.String()
	}
	if out, _ := command("acme/payments.git"); !strings.Contains(out, "capabilities") {
		t.Fatalf("the first command on the connection was not served: %q", out)
	}
	if out, _ := command("acme/ledger.git"); out != "" {
		t.Errorf("the connection reached a repository outside the key's set: %q", out)
	}
	if status, body := w.call("DELETE", "/v1/organizations/acme/deploy-keys/"+id, nil); status != 204 {
		t.Fatalf("remove the key: %d %s", status, body)
	}
	if out, said := command("acme/payments.git"); out != "" || !strings.Contains(said, "key is no longer accepted") {
		t.Errorf("the next command of a removed key's connection was served or not told why: %q %q", out, said)
	}
}

// strayLine is the public key of a key pair that is made and used for nothing else.
func strayLine(t *testing.T, dir string) string {
	t.Helper()
	_, line := ownerKey(t, dir, "stray")
	return line
}

// writesButNotTheDefaultBranch pushes with a write key: a branch is the key's to push, the default branch is not until an Owner opens it to
// everyone who may push, and the refusal says what to do instead.
func (w *deployWorld) writesButNotTheDefaultBranch(work, key string) {
	w.t.Helper()
	remote := w.url("acme/payments.git")
	if out, err := w.git(work, key, "push", remote, "HEAD:refs/heads/topic"); err != nil {
		w.t.Errorf("a write key could not push to the repository it names: %v\n%s", err, out)
	}
	if out, err := w.git(work, key, "push", remote, "HEAD:refs/heads/main"); err == nil || !strings.Contains(out, "open a pull request") {
		w.t.Errorf("a write key and the default branch: %v\n%s", err, out)
	}
	path := "/v1/organizations/acme/git/repositories/payments"
	status, body, header := w.callFull("GET", path, nil)
	if status != 200 {
		w.t.Fatalf("read the repository: %d %s", status, body)
	}
	if status, body = w.call("PUT", path+"/default-branch-push", map[string]string{"push": "open"}, "If-Match", header.Get("ETag")); status != 200 {
		w.t.Fatalf("open the default branch: %d %s", status, body)
	}
	if out, err := w.git(work, key, "push", remote, "HEAD:refs/heads/main"); err != nil {
		w.t.Errorf("a write key and a default branch that is open: %v\n%s", err, out)
	}
}

// renameKeepsAccess renames payments to billing and checks that the key that names it by id still reaches it.
func (w *deployWorld) renameKeepsAccess(key string) {
	w.t.Helper()
	status, body, header := w.callFull("GET", "/v1/organizations/acme/git/repositories/payments", nil)
	if status != 200 {
		w.t.Fatalf("read the repository: %d %s", status, body)
	}
	if status, body = w.call("PATCH", "/v1/organizations/acme/git/repositories/payments", map[string]string{"name": "billing"}, "If-Match", header.Get("ETag")); status != 200 {
		w.t.Fatalf("rename the repository: %d %s", status, body)
	}
	if out, err := w.git(w.home, key, "ls-remote", w.url("acme/billing.git")); err != nil {
		w.t.Errorf("a rename took the key's access away: %v\n%s", err, out)
	}
}

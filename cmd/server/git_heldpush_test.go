package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// heldPush is a push whose client has sent all but the end of it and says nothing more until it is told to.
type heldPush struct {
	in    *io.PipeWriter
	rest  []byte
	ended chan pushAnswer
}

// pushAnswer is what the server said to a push, and how the transfer ended for its client.
type pushAnswer struct {
	said string
	err  error
}

// finish sends the rest and closes. A server that has ended the push takes no more, which is not a failure of the client.
func (p *heldPush) finish(t *testing.T) {
	t.Helper()
	if _, err := p.in.Write(p.rest); err != nil {
		t.Logf("the rest of the push: %v", err)
	}
	if err := p.in.Close(); err != nil {
		t.Logf("the end of the push: %v", err)
	}
}

func (p *heldPush) answer(t *testing.T) string {
	t.Helper()
	ctx, done := context.WithTimeout(t.Context(), 20*time.Second)
	defer done()
	select {
	case a := <-p.ended:
		if a.err != nil {
			t.Logf("how the push ended for its client: %v", a.err)
		}
		return a.said
	case <-ctx.Done():
		t.Error("the server did not end the push")
		return ""
	}
}

// heldWorld is a server with both doors of Git, and a developer and a maintainer with a key each.
type heldWorld struct {
	*gitTokenWorld
	sshAddr   string
	host      ssh.PublicKey
	dev, lead *teammate
	// guest is a developer whose role is taken away. bare is another server of the cell, with no disk, which asks this one for its Git.
	guest *teammate
	bare  *running
	keys  map[*teammate]ssh.Signer
}

func newHeldWorld(t *testing.T) *heldWorld {
	t.Helper()
	home, addr, peers := t.TempDir(), freeAddress(t), freeAddress(t)
	hostFile := filepath.Join(home, "host_key")
	w := &heldWorld{sshAddr: addr, keys: map[*teammate]ssh.Signer{}}
	w.gitTokenWorld = newGitTokenWorldWith(t, publicGitURL, "-git-peer-listen", peers, "-git-ssh-listen", addr, "-git-ssh-host-key-file", hostFile, "-git-ssh-generate-host-key")
	w.bare = w.ordinaryServer(t, wiring{}, io.Discard, "-git-role-address", peers)
	w.host = signerOf(t, hostFile).PublicKey()
	w.dev, w.lead = w.joins(t, "Dana Example", access.RoleDeveloper), w.joins(t, "Morgan Example", access.RoleMaintainer)
	w.guest = w.joins(t, "Robin Example", access.RoleDeveloper)
	for name, m := range map[string]*teammate{"dana": w.dev, "morgan": w.lead, "robin": w.guest} {
		file, pub := ownerKey(t, home, name)
		m.stepUp(t, w.r)
		if status, body := w.r.browse(m.cookies, "POST", "/v1/access/member/ssh-keys", map[string]string{"name": "laptop", "public_key": pub}); status != http.StatusCreated {
			t.Fatalf("add the key: %d %s", status, body)
		}
		w.keys[m] = signerOf(t, file)
	}
	return w
}

func signerOf(t *testing.T, file string) ssh.Signer {
	t.Helper()
	raw, err := os.ReadFile(filepath.Clean(file))
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

// request is a push of the working copy's HEAD to a ref that is at old, as the client sends it: the command, and the pack of every object.
func (w *heldWorld) request(t *testing.T, local, ref, old string) []byte {
	t.Helper()
	stem := filepath.Join(t.TempDir(), "push")
	w.must(t, local, "", "pack-objects", "--all", "-q", stem)
	packs, err := filepath.Glob(stem + "-*.pack")
	if err != nil || len(packs) != 1 {
		t.Fatalf("the pack: %v %v", packs, err)
	}
	pack, err := os.ReadFile(packs[0])
	if err != nil {
		t.Fatal(err)
	}
	if old == "" {
		old = strings.Repeat("0", 40)
	}
	line := old + " " + w.must(t, local, "", "rev-parse", "HEAD") + " " + ref + "\x00report-status\n"
	return append(fmt.Appendf(nil, "%04x%s0000", len(line)+4, line), pack...)
}

func (w *heldWorld) overHTTPS(t *testing.T, by *teammate, name string, in io.Reader) pushAnswer {
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, w.url("acme", name)+"/git-receive-pack", in)
	if err != nil {
		return pushAnswer{err: err}
	}
	req.Header.Set("Authorization", "Bearer "+by.token)
	req.Header.Set("Content-Type", "application/x-git-receive-pack-request")
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		return pushAnswer{err: err}
	}
	said, err := io.ReadAll(res.Body)
	return pushAnswer{said: string(said), err: errors.Join(err, res.Body.Close())}
}

func (w *heldWorld) overSSH(_ *testing.T, by *teammate, name string, in io.Reader) pushAnswer {
	client, err := ssh.Dial("tcp", w.sshAddr, &ssh.ClientConfig{User: "git", Auth: []ssh.AuthMethod{ssh.PublicKeys(w.keys[by])},
		HostKeyCallback: ssh.FixedHostKey(w.host), Timeout: 10 * time.Second})
	if err != nil {
		return pushAnswer{err: err}
	}
	session, err := client.NewSession()
	if err != nil {
		return pushAnswer{err: errors.Join(err, client.Close())}
	}
	var out, said bytes.Buffer
	session.Stdout, session.Stderr = &out, &said
	stdin, err := session.StdinPipe() // and not Stdin: Run would wait for a client that says nothing
	if err != nil {
		return pushAnswer{err: errors.Join(err, client.Close())}
	}
	if err = session.Start("git-receive-pack 'acme/" + name + ".git'"); err != nil {
		return pushAnswer{err: errors.Join(err, client.Close())}
	}
	copied := make(chan error, 1)
	go func() {
		_, cerr := io.Copy(stdin, in)
		copied <- errors.Join(cerr, stdin.Close())
	}()
	err = session.Wait()
	return pushAnswer{said: out.String() + said.String(), err: errors.Join(err, client.Close())}
}

// passes lets the server go on for a while in which nothing is expected to happen that could be waited for.
func passes(t *testing.T, d time.Duration) {
	t.Helper()
	from := time.Now()
	eventually(t, "the time to pass", func() bool { return time.Since(from) >= d })
}

// hold starts a push and returns once the server has had the time to judge it, with the end of the pack not sent.
func (w *heldWorld) hold(t *testing.T, door string, by *teammate, name string, body []byte) *heldPush {
	t.Helper()
	r, in := io.Pipe()
	p := &heldPush{in: in, rest: body[len(body)-10:], ended: make(chan pushAnswer, 1)}
	send := w.overHTTPS
	if door == "SSH" {
		send = w.overSSH
	}
	go func() { p.ended <- send(t, by, name, r) }()
	if _, err := in.Write(body[:len(body)-10]); err != nil {
		t.Fatal(err)
	}
	passes(t, time.Second)
	return p
}

// atBare does what an Owner does in the browser at the server with no disk.
func (w *heldWorld) atBare(do func()) {
	here := w.r
	w.r = w.bare
	defer func() { w.r = here }()
	do()
}

func (w *heldWorld) role(t *testing.T, m *teammate, role string) {
	t.Helper()
	w.session.stepUp(t, w.r)
	if status, body := w.r.browse(w.session.cookies, "PUT", "/v1/organizations/acme/members/"+m.id+"/role", map[string]string{"role": role}); status >= 300 {
		t.Fatalf("make %s a %s: %d %s", m.id, role, status, body)
	}
}

// change sends a change of the repository in the Owner's browser.
func (w *heldWorld) change(t *testing.T, method, name, more, body string) {
	t.Helper()
	w.session.stepUp(t, w.r)
	path := "/v1/organizations/acme/git/repositories/" + name
	headers := []string{"Idempotency-Key", fmt.Sprint(time.Now().UnixNano())}
	if method == http.MethodPatch {
		headers = append(headers, "If-Match", w.etagOf(t, path))
	}
	if status, said := w.r.browse(w.session.cookies, method, path+more, json.RawMessage(body), headers...); status >= 300 {
		t.Fatalf("%s %s: %d %s", method, path+more, status, said)
	}
}

// heldCase is a change that is made while the end of a push is kept back.
type heldCase struct {
	what, ref, words string
	by               *teammate
	tokenEnds        bool // the change ends the token of the push with it, which is no judgement of the push
	before, change   func(t *testing.T, name string)
	untold           bool // the push is ended without an entry of a refusal
}

func (w *heldWorld) cases() []heldCase {
	return []heldCase{
		{"the maintainer is made a developer", "main", "it is the default branch", w.lead, true,
			nil, func(t *testing.T, _ string) { w.role(t, w.lead, access.RoleDeveloper) }, false},
		{"the branch becomes the default one", "topic", "it is the default branch", w.dev, false,
			nil, func(t *testing.T, name string) {
				w.change(t, http.MethodPatch, name, "", `{"default_branch":"topic"}`)
			}, false},
		{"an Owner restricts the default branch", "main", "it is the default branch", w.dev, false,
			func(t *testing.T, name string) { w.setDefaultPush(t, w.session, name, "open") },
			func(t *testing.T, name string) { w.setDefaultPush(t, w.session, name, "restricted") }, false},
		{"a rule of refs is made", "topic", "pushed to directly", w.dev, false,
			nil, func(t *testing.T, name string) {
				w.change(t, http.MethodPost, name, "/ref-rules", string(wholeRule(`{"pattern":"refs/heads/topic"}`)))
			}, false},
		{"the repository is archived", "topic", "This repository is archived", w.dev, false,
			nil, func(t *testing.T, name string) { w.change(t, http.MethodPatch, name, "", `{"archived":true}`) }, true},
		{"the repository is archived at a server with no disk", "topic", "This repository is archived", w.dev, false,
			nil, func(t *testing.T, name string) {
				w.atBare(func() { w.change(t, http.MethodPatch, name, "", `{"archived":true}`) })
			}, true},
		{"the developer is made a viewer at a server with no disk", "topic", "Your access to this repository has ended", w.guest, false,
			nil, func(t *testing.T, _ string) { w.atBare(func() { w.role(t, w.guest, access.RoleViewer) }) }, true},
	}
}

// A push is held to what its sender may do and to the rules as they are when it ends, not when it began: whoever keeps the end of a pack back
// while a role, the default branch, its setting or a rule changes, or the repository is archived, gains nothing, over either door and
// whichever server of the cell the change is made at. The push is ended in the words of the refusal while its client still says nothing, no
// ref moves, and the refusal of a rule is on the trail once.
func TestAPushThatIsHeldBackIsJudgedByWhatIsTrueWhenItEnds(t *testing.T) {
	w := newHeldWorld(t)
	refusals := 0
	for _, door := range []string{"HTTPS", "SSH"} {
		w.forced(t, door) // first: the token of the maintainer ends with the role that is taken away below
		for i, c := range w.cases() {
			t.Run(door+", "+c.what, func(t *testing.T) {
				name := fmt.Sprintf("%s-%d", strings.ToLower(door), i)
				w.role(t, w.lead, access.RoleMaintainer)
				w.role(t, w.guest, access.RoleDeveloper)
				local, first := w.seeded(t, name)
				if c.before != nil {
					c.before(t, name)
				}
				w.commitMore(t, local, "second")
				p := w.hold(t, door, c.by, name, w.request(t, local, "refs/heads/"+c.ref, first))
				c.change(t, name)
				words, judged := c.words, !c.tokenEnds || door == "SSH"
				if !judged {
					words = "Your access to this repository has ended"
				}
				if said := p.answer(t); !strings.Contains(said, words) {
					t.Errorf("the answer: %q", said)
				}
				p.finish(t)
				if at := w.remoteRef(t, local, name, "refs/heads/"+c.ref); !strings.HasPrefix(at, first) {
					t.Errorf("%s moved to %q", c.ref, at)
				}
				if judged && !c.untold {
					refusals++
				}
				if n := len(w.auditEntries(t, string(gitmodule.KindPushRefused), refusals)); n != refusals {
					t.Errorf("%d refusals on the trail, want %d", n, refusals)
				}
			})
		}
		t.Run(door+", nothing changes", func(t *testing.T) {
			name := strings.ToLower(door) + "-calm"
			local, first := w.seeded(t, name)
			head := w.commitMore(t, local, "second")
			p := w.hold(t, door, w.dev, name, w.request(t, local, "refs/heads/topic", first))
			passes(t, 3*time.Second) // longer than the server goes without judging it again
			p.finish(t)
			if said := p.answer(t); !strings.Contains(said, "ok refs/heads/topic") {
				t.Errorf("the answer: %q", said)
			}
			if at := w.remoteRef(t, local, name, "refs/heads/topic"); !strings.HasPrefix(at, head) {
				t.Errorf("topic is at %q, want %s", at, head)
			}
		})
	}
}

// forced holds back a push that rewrites a branch, while such a push becomes one that is not taken. Only Git can tell that it is a forced one: over
// HTTPS Git starts after the last byte and is told then, over SSH it has started, so the push is ended.
func (w *heldWorld) forced(t *testing.T, door string) {
	for i, c := range []heldCase{
		{what: "a rule forbids forced pushes", by: w.dev, change: func(t *testing.T, name string) {
			w.change(t, http.MethodPost, name, "/ref-rules", string(wholeRule(`{"pattern":"refs/heads/top*","allow_direct":true}`)))
		}},
		{what: "the branch becomes the default one of one who may move it", by: w.lead, change: func(t *testing.T, name string) {
			w.change(t, http.MethodPatch, name, "", `{"default_branch":"topic"}`)
		}},
	} {
		t.Run(door+", forced, "+c.what, func(t *testing.T) {
			name := fmt.Sprintf("%s-forced-%d", strings.ToLower(door), i)
			w.role(t, w.lead, access.RoleMaintainer)
			local, first := w.seeded(t, name)
			// No branch is forced unless a rule lets it be.
			w.change(t, http.MethodPost, name, "/ref-rules", string(wholeRule(`{"pattern":"refs/heads/topic","allow_direct":true,"allow_force":true}`)))
			w.must(t, local, "", "commit", "-q", "--amend", "--allow-empty", "-m", "Rewritten")
			p := w.hold(t, door, c.by, name, w.request(t, local, "refs/heads/topic", first))
			c.change(t, name)
			words := "changed while the push was running"
			if door == "HTTPS" {
				words = "ng refs/heads/topic"
				passes(t, time.Second)
				p.finish(t)
			}
			if said := p.answer(t); !strings.Contains(said, words) {
				t.Errorf("the answer: %q", said)
			}
			if door == "SSH" {
				p.finish(t)
			}
			if at := w.remoteRef(t, local, name, "refs/heads/topic"); !strings.HasPrefix(at, first) {
				t.Errorf("topic was rewritten to %q", at)
			}
		})
	}
}

// seeded makes a repository whose main and topic are at one commit, and a working copy at it.
func (w *heldWorld) seeded(t *testing.T, name string) (local, first string) {
	t.Helper()
	w.repository(t, name, gitmodule.Private)
	local, first = w.local(t)
	w.must(t, local, w.owner.Text, "push", w.url("acme", name), "HEAD:refs/heads/main", "HEAD:refs/heads/topic")
	return local, first
}

// What a clone checks out follows the default branch: once another branch is named, a fresh clone is on it.
func TestACloneChecksOutTheNewDefaultBranch(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	local, _ := w.local(t)
	remote := w.url("acme", "payments")
	w.must(t, local, w.owner.Text, "push", remote, "HEAD:refs/heads/main", "HEAD:refs/heads/topic")
	(&heldWorld{gitTokenWorld: w}).change(t, http.MethodPatch, "payments", "", `{"default_branch":"topic"}`)
	next := time.Now()
	eventually(t, "a clone on the new default branch", func() bool {
		if time.Now().Before(next) {
			return false
		}
		next = time.Now().Add(200 * time.Millisecond)
		name := fmt.Sprintf("clone-%d", next.UnixNano())
		w.must(t, local, w.owner.Text, "clone", "-q", remote, name)
		on := w.must(t, filepath.Join(local, name), "", "rev-parse", "--abbrev-ref", "HEAD")
		return on == "topic"
	})
}

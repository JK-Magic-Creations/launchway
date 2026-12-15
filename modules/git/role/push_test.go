package role

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ctxGate is a Gate that is a function of the context and the push.
type ctxGate func(ctx context.Context, p Push) error

func (g ctxGate) BeforePush(ctx context.Context, p Push) error { return g(ctx, p) }

// refusing is a Gate that refuses any push that names the ref exactly, as a rule on a protected branch does.
func refusing(ref string) ctxGate {
	return func(_ context.Context, p Push) error {
		for _, u := range p.Updates {
			if u.Ref == ref {
				return &Refusal{Message: "The branch " + ref + " is protected."}
			}
		}
		return nil
	}
}

// pushCommand is one ref update of a push as a test writes it: the bytes of the name and what follows, as sent.
type pushCommand struct{ old, new, ref, caps string }

// pushBody is a receive-pack request that moves the refs named, with a pack of everything the working repository holds.
func pushBody(t *testing.T, c *client, work string, cmds ...pushCommand) []byte {
	t.Helper()
	var b bytes.Buffer
	for _, cmd := range cmds {
		b.WriteString(commandPacket(cmd.old, cmd.new, cmd.ref, cmd.caps))
	}
	b.WriteString("0000")
	pack, err := c.run(work, "pack-objects", "--revs", "--all", "-q", "--stdout")
	if err != nil {
		t.Fatalf("pack-objects: %v", err)
	}
	b.WriteString(pack)
	return b.Bytes()
}

// try sends one request and returns what came of it, errors included: a transfer that was cut short is an error to read, not a
// failure of the test.
func (h *harness) try(t *testing.T, method, url string, header map[string]string, body io.Reader) (int, string, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := h.http.Client().Do(req)
	if err != nil {
		return 0, "", err
	}
	var buf bytes.Buffer
	_, readErr := buf.ReadFrom(res.Body)
	return res.StatusCode, buf.String(), errors.Join(readErr, res.Body.Close())
}

// refsOf lists the refs a repository holds, read from the disk.
func (h *harness) refsOf(t *testing.T, org, repo uuid.UUID) string {
	t.Helper()
	dir := filepath.Join(h.storage.root, "repositories", org.String(), repo.String()[len(repo.String())-2:], repo.String()+".git")
	out, err := h.client("").run(t.TempDir(), "--git-dir="+dir, "for-each-ref")
	if err != nil {
		t.Fatalf("for-each-ref: %v\n%s", err, out)
	}
	return out
}

// refusalOf says an answer is Git's own error: an ERR packet, or band 3 of a push that asked for sideband packets.
func refusalOf(body string) bool {
	return strings.Contains(body, "ERR ") || strings.Contains(body, "\x03")
}

func pushHeader(user string, extra map[string]string) map[string]string {
	hd := map[string]string{"Content-Type": "application/x-git-receive-pack-request", "Authorization": "Basic " + basic(user)}
	for k, v := range extra {
		hd[k] = v
	}
	return hd
}

func TestAProtectedRefCannotMoveByAMultiRefPushWhateverWayItsNameIsSpelled(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Gate = refusing("refs/heads/protected") })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	id := alice.commit(work, "a", "a", "one")
	url := h.url(org, repo) + "/git-receive-pack"

	// Git ends the name of any command at the first NUL. A gate that read "refs/heads/protected\x00junk" as one name and allowed it
	// would let Git update refs/heads/protected.
	for name, cmds := range map[string][]pushCommand{
		"a NUL after the name of a later command": {{zeroID, id, "refs/heads/ok", "report-status"}, {zeroID, id, "refs/heads/protected\x00junk", ""}},
		"a NUL after the name of the first":       {{zeroID, id, "refs/heads/protected\x00junk", "report-status"}, {zeroID, id, "refs/heads/ok", ""}},
		"capabilities on a later command":         {{zeroID, id, "refs/heads/ok", "report-status"}, {zeroID, id, "refs/heads/protected", "report-status"}},
		"the name twice":                          {{zeroID, id, "refs/heads/protected", "report-status"}, {zeroID, id, "refs/heads/protected", ""}},
		"the name with a trailing dot":            {{zeroID, id, "refs/heads/ok", "report-status"}, {zeroID, id, "refs/heads/protected.", ""}},
		"the plain name beside another":           {{zeroID, id, "refs/heads/ok", "report-status"}, {zeroID, id, "refs/heads/protected", ""}},
	} {
		status, body, err := h.try(t, "POST", url, pushHeader("alice", nil), bytes.NewReader(pushBody(t, alice, work, cmds...)))
		if err != nil || status != http.StatusOK || !refusalOf(body) {
			t.Errorf("%s: answered %d %q (%v), want a refusal", name, status, body, err)
		}
		if refs := h.refsOf(t, org, repo); refs != "" {
			t.Fatalf("%s: a push that must have been refused left refs:\n%s", name, refs)
		}
	}
	if n := len(h.rec.received()); n != 0 {
		t.Fatalf("%d refused pushes were reported", n)
	}
	// With real Git: a push of two refs, one of them protected, moves neither.
	alice.must(work, "push", "--quiet", "origin", "main")
	alice.commit(work, "b", "b", "two")
	out, err := alice.run(work, "push", "origin", "main", "main:protected")
	if err == nil || !strings.Contains(out, "protected") {
		t.Fatalf("a push that names a protected ref was not refused in words: %v\n%s", err, out)
	}
	if refs := h.refsOf(t, org, repo); strings.Contains(refs, "protected") || strings.Count(refs, "\n") != 1 {
		t.Fatalf("the refs after a refused multi-ref push:\n%s", refs)
	}
}

// gzipped packs data as gzip and lets damage change the bytes.
func gzipped(t *testing.T, data []byte, damage func([]byte) []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if damage == nil {
		return b.Bytes()
	}
	return damage(b.Bytes())
}

// invalidRequest is a push request that is not valid to its end, with what the refusal must say.
type invalidRequest struct {
	header map[string]string
	body   io.Reader
	want   string
}

var gzipHeader = map[string]string{"Content-Encoding": "gzip"}

// invalidPushes are requests whose first bytes are a good push and whose end is not, so that Git, which updates refs as soon as it
// has the pack, would move them before anything shows the request is wrong.
func invalidPushes(t *testing.T, good []byte) map[string]invalidRequest {
	t.Helper()
	big := append(append([]byte{}, good...), make([]byte, 1<<20)...)
	return map[string]invalidRequest{
		// The body has no declared length, so only the reading of it can tell where it ends.
		"valid, then excess bytes": {nil, io.MultiReader(bytes.NewReader(good), bytes.NewReader(bytes.Repeat([]byte{'x'}, 100<<10))), "64 KiB"},
		"a gzip stream with a bad trailer": {gzipHeader, bytes.NewReader(gzipped(t, good, func(b []byte) []byte {
			b[len(b)-5] ^= 0xff // the checksum
			return b
		})), "not valid gzip"},
		"a gzip stream that ends early":              {gzipHeader, bytes.NewReader(gzipped(t, good, func(b []byte) []byte { return b[:len(b)-6] })), "not valid gzip"},
		"a gzip stream and then garbage":             {gzipHeader, bytes.NewReader(append(gzipped(t, good, nil), []byte("garbage")...)), "not valid gzip"},
		"a gzip stream that inflates past the limit": {gzipHeader, bytes.NewReader(gzipped(t, big, nil)), "64 KiB"},
	}
}

func TestAPushWhoseRequestIsNotValidToItsEndMovesNothing(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Limits.MaxPushBytes = 64 << 10 })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	id := alice.commit(work, "a", "a", "one")
	good := pushBody(t, alice, work, pushCommand{zeroID, id, "refs/heads/main", "report-status side-band-64k"})
	if len(good) > 4<<10 {
		t.Fatalf("the push of the test is %d bytes, more than it should be", len(good))
	}
	url := h.url(org, repo) + "/git-receive-pack"
	for name, tc := range invalidPushes(t, good) {
		status, body, err := h.try(t, "POST", url, pushHeader("alice", tc.header), tc.body)
		if err != nil || status != http.StatusOK || !refusalOf(body) || !strings.Contains(body, tc.want) {
			t.Errorf("%s: answered %d %q (%v), want a refusal that says %q", name, status, body, err, tc.want)
		}
		if refs := h.refsOf(t, org, repo); refs != "" {
			t.Fatalf("%s: a request that was not valid to its end moved refs:\n%s", name, refs)
		}
	}
	if n := len(h.rec.received()); n != 0 {
		t.Errorf("%d refused pushes were reported", n)
	}
	servedWhole(t, h, org, repo, alice, work, id, good)
}

// servedWhole shows that the same requests, valid to their end, are served, in plain and in gzip, and leave nothing held.
func servedWhole(t *testing.T, h *harness, org, repo uuid.UUID, alice *client, work, id string, good []byte) {
	t.Helper()
	url := h.url(org, repo) + "/git-receive-pack"
	zipped := gzipped(t, pushBody(t, alice, work, pushCommand{zeroID, id, "refs/heads/zipped", "report-status"}), nil)
	for name, tc := range map[string]struct {
		header map[string]string
		body   []byte
		ref    string
	}{"plain": {nil, good, "refs/heads/main"}, "gzip": {gzipHeader, zipped, "refs/heads/zipped"}} {
		status, body, err := h.try(t, "POST", url, pushHeader("alice", tc.header), bytes.NewReader(tc.body))
		if err != nil || status != http.StatusOK || strings.Contains(body, "ERR ") {
			t.Fatalf("%s: a valid push was answered %d %q (%v)", name, status, body, err)
		}
		if refs := h.refsOf(t, org, repo); !strings.Contains(refs, tc.ref) {
			t.Fatalf("%s: a valid push did not move %s:\n%s", name, tc.ref, refs)
		}
	}
	if entries, err := os.ReadDir(filepath.Join(h.storage.root, ".staging")); err != nil || len(entries) != 0 {
		t.Fatalf("%d pushes are still held after every request ended (%v)", len(entries), err)
	}
}

// stdinRunner records what a push was held in when Git was started on it.
type stdinRunner struct {
	inner Runner
	held  chan string
}

func (r stdinRunner) Run(ctx context.Context, p Process) error {
	if f, ok := p.Stdin.(*os.File); ok {
		r.held <- f.Name()
	}
	return r.inner.Run(ctx, p)
}

func TestAPushIsHeldInAFileOfTheStoragesOwnAndGitReadsItFromThere(t *testing.T) {
	held := make(chan string, 4)
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	h.storage.git.runner = stdinRunner{inner: h.storage.git.runner, held: held}
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "one")
	alice.must(work, "push", "--quiet", "origin", "main")
	select {
	case name := <-held:
		if dir := filepath.Dir(name); dir != filepath.Join(h.storage.root, ".staging") {
			t.Fatalf("the push was held in %s, want the storage's staging directory", dir)
		}
	default:
		t.Fatal("Git was not given a file to read the push from")
	}
}

func TestAFetchWhoseRequestIsNotValidToItsEndIsNotReportedAsServed(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Limits.MaxFetchBytes = 4 << 10 })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "one")
	alice.must(work, "push", "--quiet", "origin", "main")
	url := h.url(org, repo) + "/git-upload-pack"
	request := pkt("command=ls-refs\n") + pkt("object-format=sha1\n") + "0001" + pkt("ref-prefix refs/\n") + "0000"
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	if _, err := zw.Write([]byte(request)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	damaged := append([]byte{}, packed.Bytes()...)
	damaged[len(damaged)-5] ^= 0xff
	for name, tc := range map[string]struct {
		header  map[string]string
		body    io.Reader
		outcome Outcome
	}{
		"valid, then excess bytes": {nil, io.MultiReader(strings.NewReader(request), bytes.NewReader(bytes.Repeat([]byte{'x'}, 8<<10))), OutcomeTooLarge},
		"gzip with a bad trailer":  {map[string]string{"Content-Encoding": "gzip"}, bytes.NewReader(damaged), OutcomeBadRequest},
		"valid":                    {nil, strings.NewReader(request), OutcomeOK},
	} {
		before := len(h.rec.observed())
		hd := map[string]string{"Content-Type": "application/x-git-upload-pack-request", "Git-Protocol": "version=2"}
		for k, v := range tc.header {
			hd[k] = v
		}
		_, _, err := h.try(t, "POST", url, hd, tc.body)
		seen := h.rec.observed()[before:]
		if len(seen) != 1 || seen[0].Outcome != tc.outcome {
			t.Errorf("%s: observed %+v, want one request with outcome %s", name, seen, tc.outcome)
		}
		if (tc.outcome == OutcomeOK) != (err == nil) {
			t.Errorf("%s: the client saw error %v; a request that was not valid must not look like a success to it, and a valid one must", name, err)
		}
	}
}

func TestAPushIsNoticedAsGitReportedItWhetherOrNotTheClientIsThereToHearIt(t *testing.T) {
	// The runner waits before it starts Git, long enough for the server to see the client go.
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	h.storage.git.runner = &slowStart{inner: h.storage.git.runner, delay: 300 * time.Millisecond}
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	id := alice.commit(work, "a", "a", "one")
	body := pushBody(t, alice, work, pushCommand{zeroID, id, "refs/heads/main", "report-status side-band-64k"})
	conn := dialRaw(t, h)
	conn.send(t, "POST /"+org.String()+"/"+repo.String()+".git/git-receive-pack HTTP/1.1", pushHeader("alice", map[string]string{"Host": "x", "Content-Length": itoa(len(body))}), body)
	conn.close(t) // gone before Git has started, and before it writes the status
	h.rec.until(t, 10*time.Second, "the notice of the push", func(pushes, _ int) bool { return pushes > 0 })
	got := h.rec.received()[0]
	if got.State != PushDone || len(got.Updates) != 1 || got.Updates[0].Ref != "refs/heads/main" || got.Caller != "alice" {
		t.Fatalf("the notice is %+v", got)
	}
	if !strings.Contains(h.refsOf(t, org, repo), "refs/heads/main") {
		t.Fatal("the ref did not move")
	}
	h.rec.until(t, 10*time.Second, "the observation of the push", func(_, seen int) bool { return seen > 0 })
	if o := h.rec.observed()[0]; o.Outcome != OutcomeOK || o.Push != PushDone {
		t.Fatalf("the push was observed as %s with %s", o.Outcome, o.Push)
	}
}

// slowStart delays every push's Git process, as a busy machine does.
type slowStart struct {
	inner Runner
	delay time.Duration
}

func (r *slowStart) Run(ctx context.Context, p Process) error {
	if strings.Contains(strings.Join(p.Args, " "), "receive-pack --stateless-rpc") && !strings.Contains(strings.Join(p.Args, " "), "--advertise-refs") {
		// The pause is a read that times out, so that it ends with the context when the context ends.
		a, b := net.Pipe()
		defer closeQuietly(a)
		defer closeQuietly(b)
		if err := a.SetReadDeadline(time.Now().Add(r.delay)); err != nil {
			return err
		}
		var one [1]byte
		if _, err := a.Read(one[:]); err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return r.inner.Run(ctx, p)
}

// dieAfter runs Git for a push, lets it update the refs, and then loses what it wrote and fails, as a process killed while it
// writes its status does.
type dieAfter struct{ inner Runner }

func (r dieAfter) Run(ctx context.Context, p Process) error {
	if len(p.Args) > 0 && strings.Contains(strings.Join(p.Args, " "), "receive-pack --stateless-rpc") && !strings.Contains(strings.Join(p.Args, " "), "--advertise-refs") {
		p.Stdout = io.Discard
		return errors.Join(errors.New("signal: killed"), r.inner.Run(ctx, p))
	}
	return r.inner.Run(ctx, p)
}

func TestAPushWhoseReportIsLostIsNoticedAsUnknownAndNotAsDone(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	h.storage.git.runner = dieAfter{inner: h.storage.git.runner}
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	id := alice.commit(work, "a", "a", "one")
	status, body, err := h.try(t, "POST", h.url(org, repo)+"/git-receive-pack", pushHeader("alice", nil),
		bytes.NewReader(pushBody(t, alice, work, pushCommand{zeroID, id, "refs/heads/main", "report-status"})))
	if err != nil || status != http.StatusOK || !strings.Contains(body, "not known whether any ref moved") {
		t.Fatalf("the pusher was answered %d %q (%v), want to be told that the state is not known", status, body, err)
	}
	notices := h.rec.received()
	if len(notices) != 1 || notices[0].State != PushUnknown || len(notices[0].Unknown) != 1 || len(notices[0].Updates) != 0 {
		t.Fatalf("the notice is %+v, want one with the ref unknown", notices)
	}
	o := h.rec.observed()[len(h.rec.observed())-1]
	if o.Outcome != OutcomeUnknown || o.Push != PushUnknown {
		t.Fatalf("observed %s with %s, want unknown", o.Outcome, o.Push)
	}
	if !strings.Contains(h.refsOf(t, org, repo), "refs/heads/main") {
		t.Fatal("the test did not move the ref, which is what makes the state unknown")
	}
}

func TestAPushOneOfWhoseRefsGitRefusesIsToldAsSuchInTheNoticeAndTheObservation(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	id := alice.commit(work, "a", "a", "one")
	alice.must(work, "push", "--quiet", "origin", "main")
	// The old id of the second ref is not what the repository holds: Git refuses that ref and updates the other.
	stale := strings.Repeat("1", 40)
	body := pushBody(t, alice, work, pushCommand{zeroID, id, "refs/heads/fresh", "report-status"}, pushCommand{stale, id, "refs/heads/main", ""})
	status, answer, err := h.try(t, "POST", h.url(org, repo)+"/git-receive-pack", pushHeader("alice", nil), bytes.NewReader(body))
	if err != nil || status != http.StatusOK || !strings.Contains(answer, "ng refs/heads/main") {
		t.Fatalf("answered %d %q (%v), want Git's report with a refused ref", status, answer, err)
	}
	notices := h.rec.received()
	last := notices[len(notices)-1]
	if last.State != PushRefused || len(last.Updates) != 1 || last.Updates[0].Ref != "refs/heads/fresh" || len(last.Refused) != 1 || last.Refused[0].Ref != "refs/heads/main" {
		t.Fatalf("the notice is %+v, want fresh updated and main refused", last)
	}
	o := h.rec.observed()[len(h.rec.observed())-1]
	if o.Outcome != OutcomeRefsRefused || o.Push != PushRefused {
		t.Fatalf("observed %s with %s, want refs_refused", o.Outcome, o.Push)
	}
}

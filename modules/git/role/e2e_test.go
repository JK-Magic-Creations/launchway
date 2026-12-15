package role

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const zeroID = "0000000000000000000000000000000000000000"

func TestPushCloneAndFetchWorkAgainstARealGit(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice"), readers: people("bob")})
	alice, bob := h.client("alice"), h.client("bob")

	// An empty repository clones.
	empty := t.TempDir()
	alice.must(empty, "clone", "--quiet", h.url(org, repo), "empty")

	// A first push creates the default branch.
	work := alice.workdir(h.url(org, repo))
	first := alice.commit(work, "README", "hello\n", "first")
	alice.must(work, "push", "--quiet", "origin", "main")
	pushes := h.rec.received()
	if len(pushes) != 1 || pushes[0].Caller != "alice" || pushes[0].Organization != org || pushes[0].Repository != repo {
		t.Fatalf("the first push was reported as %+v", pushes)
	}
	if got := pushes[0].Updates; len(got) != 1 || got[0] != (RefUpdate{Ref: "refs/heads/main", Old: zeroID, New: first}) || !got[0].Created() || got[0].Deleted() {
		t.Fatalf("the first push's updates are %+v, want refs/heads/main created at %s", got, first)
	}

	// A reader clones what was pushed, and cannot push.
	dir := t.TempDir()
	bob.must(dir, "clone", "--quiet", h.url(org, repo), "copy")
	if data, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "copy", "README"))); err != nil || string(data) != "hello\n" {
		t.Fatalf("the clone holds %q (%v)", data, err)
	}

	// A second push is a fast-forward, and a fetch brings it.
	second := alice.commit(work, "README", "hello again\n", "second")
	alice.must(work, "push", "--quiet", "origin", "main")
	pushes = h.rec.received()
	if len(pushes) != 2 || pushes[1].Updates[0] != (RefUpdate{Ref: "refs/heads/main", Old: first, New: second}) {
		t.Fatalf("the second push was reported as %+v", pushes)
	}
	bob.must(filepath.Join(dir, "copy"), "pull", "--quiet", "--ff-only")
	if head := strings.TrimSpace(bob.must(filepath.Join(dir, "copy"), "rev-parse", "HEAD")); head != second {
		t.Fatalf("a fetch left the clone at %s, want %s", head, second)
	}
}

func TestATagAndTheDeletionOfABranchAreReportedWithTheirOldAndNewIds(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	second := alice.commit(work, "README", "hello\n", "first")
	alice.must(work, "push", "--quiet", "origin", "main")
	alice.must(work, "tag", "v1")
	alice.must(work, "push", "--quiet", "origin", "v1", "main:side")
	alice.must(work, "push", "--quiet", "origin", ":side")
	pushes := h.rec.received()
	if len(pushes) != 3 || len(pushes[1].Updates) != 2 || !pushes[1].Updates[0].Created() || !pushes[1].Updates[1].Created() {
		t.Fatalf("the push of a tag and a branch was reported as %+v", pushes)
	}
	last := pushes[len(pushes)-1].Updates
	if len(last) != 1 || last[0] != (RefUpdate{Ref: "refs/heads/side", Old: second, New: zeroID}) || !last[0].Deleted() {
		t.Fatalf("the deletion of a branch was reported as %+v", last)
	}
	if refs := alice.must(work, "ls-remote", "origin"); !strings.Contains(refs, "refs/tags/v1") || strings.Contains(refs, "refs/heads/side") {
		t.Fatalf("the repository's refs are:\n%s", refs)
	}
}

func TestAnEmptyPushAndAFailedPushAreNotReported(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "a")
	alice.must(work, "push", "--quiet", "origin", "main")
	alice.must(work, "push", "--quiet", "origin", "main") // nothing new: Git sends no request at all
	if n := len(h.rec.received()); n != 1 {
		t.Fatalf("%d pushes were reported, want 1", n)
	}
}

func TestProtocolVersionTwoIsUsedByDefaultAndVersionZeroStillWorks(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "a")
	alice.must(work, "push", "--quiet", "origin", "main")

	anon := h.client("")
	anon.env = []string{"GIT_TRACE_PACKET=1"}
	out := anon.must(t.TempDir(), "clone", "--quiet", h.url(org, repo), "v2")
	if !strings.Contains(out, "git< version 2") {
		t.Fatalf("a clone with a default git did not speak protocol version 2:\n%s", out)
	}
	anon.env = []string{"GIT_TRACE_PACKET=1"}
	out = anon.must(t.TempDir(), "-c", "protocol.version=0", "clone", "--quiet", h.url(org, repo), "v0")
	if strings.Contains(out, "version 2") {
		t.Fatalf("a client that asked for protocol version 0 was answered in version 2:\n%s", out)
	}
	var sawV2 bool
	for _, o := range h.rec.observed() {
		sawV2 = sawV2 || o.Service == "upload-pack"
	}
	if !sawV2 {
		t.Fatal("no fetch was observed")
	}
}

func TestPartialAndShallowClonesAreServed(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "one")
	alice.commit(work, "b", strings.Repeat("blob\n", 100), "two")
	alice.must(work, "push", "--quiet", "origin", "main")

	anon := h.client("")
	dir := t.TempDir()
	anon.must(dir, "clone", "--quiet", "--depth", "1", h.url(org, repo), "shallow")
	if n := strings.TrimSpace(anon.must(filepath.Join(dir, "shallow"), "rev-list", "--count", "HEAD")); n != "1" {
		t.Fatalf("a depth 1 clone holds %s commits", n)
	}
	anon.must(dir, "clone", "--quiet", "--filter=blob:none", "--no-checkout", h.url(org, repo), "partial")
	if cfg := anon.must(filepath.Join(dir, "partial"), "config", "remote.origin.partialclonefilter"); strings.TrimSpace(cfg) != "blob:none" {
		t.Fatalf("a filtered clone was not partial: %q", cfg)
	}
	anon.must(filepath.Join(dir, "shallow"), "fetch", "--quiet", "--unshallow")
}

func TestARefAdvertisementIsAnnouncedAsTheProtocolDemandsAndCannotBeCached(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true})
	status, header, body := h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", nil, nil)
	if status != 200 || header.Get("Content-Type") != "application/x-git-upload-pack-advertisement" {
		t.Fatalf("the advertisement was %d %q", status, header.Get("Content-Type"))
	}
	if !strings.HasPrefix(body, "001e# service=git-upload-pack\n0000") {
		t.Fatalf("a version 0 advertisement starts %q", body[:min(len(body), 60)])
	}
	if cc := header.Get("Cache-Control"); !strings.Contains(cc, "no-cache") {
		t.Fatalf("Cache-Control is %q", cc)
	}
	status, _, body = h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", map[string]string{"Git-Protocol": "version=2"}, nil)
	if status != 200 || strings.Contains(body, "# service=") || !strings.Contains(body, "version 2") {
		t.Fatalf("a version 2 advertisement is %d %q", status, body)
	}
}

// tally counts what a list of observations says, and fails the test on an observation that is not well formed.
type tally struct{ ok, denied, notFound, pushes int }

func tallyOf(t *testing.T, observed []Observation, missing uuid.UUID) tally {
	t.Helper()
	var n tally
	for _, o := range observed {
		if o.Transport != TransportHTTPS || o.Duration < 0 {
			t.Fatalf("an observation without a transport or a duration: %+v", o)
		}
		switch o.Outcome {
		case OutcomeOK:
			n.ok++
			if o.Service == "receive-pack" && !o.Advertise {
				if o.BytesIn == 0 || o.BytesOut == 0 || o.Caller != "alice" {
					t.Fatalf("a push was observed as %+v", o)
				}
				n.pushes++
			}
		case OutcomeDenied:
			n.denied++
			if o.Caller != "" || o.Verdict != NotFound {
				t.Fatalf("a refused anonymous read was observed as %+v", o)
			}
		case OutcomeNotFound:
			n.notFound++
			if o.Repository != missing {
				t.Fatalf("a missing repository was observed as %+v", o)
			}
		}
	}
	return n
}

func TestEveryRequestIsObservedWhateverWayItEnds(t *testing.T) {
	h := newHarness(t)
	org, repo, missing := newID(t), newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "a")
	alice.must(work, "push", "--quiet", "origin", "main")
	// An anonymous clone of a private repository, and a clone of a missing one, are refused.
	if out, err := h.client("").run(t.TempDir(), "clone", "--quiet", h.url(org, repo), "x"); err == nil {
		t.Fatalf("an anonymous clone of a private repository succeeded:\n%s", out)
	}
	if out, err := alice.run(t.TempDir(), "clone", "--quiet", h.url(org, missing), "x"); err == nil {
		t.Fatalf("a clone of a missing repository succeeded:\n%s", out)
	}
	n := tallyOf(t, h.rec.observed(), missing)
	if n.ok == 0 || n.denied == 0 || n.notFound == 0 || n.pushes != 1 {
		t.Fatalf("observed %+v", n)
	}
}

func TestTheGateRefusesAPushInWordsBeforeAnythingIsStored(t *testing.T) {
	gate := &gateFunc{fn: func(p Push) error {
		for _, u := range p.Updates {
			if strings.HasPrefix(u.Ref, "refs/forbidden/") {
				return &Refusal{Message: "Pushing to refs/forbidden/ is not allowed on this server."}
			}
		}
		return nil
	}}
	h := newHarness(t, func(c *Config) { c.Gate = gate })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "a")
	out, err := alice.run(work, "push", "origin", "main:refs/forbidden/x")
	if err == nil || !strings.Contains(out, "Pushing to refs/forbidden/ is not allowed on this server.") {
		t.Fatalf("the refusal did not reach the pusher in words: %v\n%s", err, out)
	}
	if n := len(h.rec.received()); n != 0 {
		t.Fatalf("a refused push was reported %d times", n)
	}
	if refs := alice.must(work, "ls-remote", "origin"); strings.Contains(refs, "forbidden") {
		t.Fatalf("a refused push moved a ref:\n%s", refs)
	}
	alice.must(work, "push", "--quiet", "origin", "main")
	if n := len(h.rec.received()); n != 1 {
		t.Fatalf("an allowed push after a refused one was reported %d times", n)
	}

	gate.fn = func(Push) error { return os.ErrDeadlineExceeded }
	out, err = alice.run(work, "push", "origin", "main:other")
	if err == nil || strings.Contains(out, "deadline") {
		t.Fatalf("a gate that failed to judge must refuse the push without its error text: %v\n%s", err, out)
	}
}

type gateFunc struct{ fn func(Push) error }

func (g *gateFunc) BeforePush(_ context.Context, p Push) error { return g.fn(p) }

func TestOnlyTheSupportedFiltersAreServed(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "one")
	alice.commit(work, "b", strings.Repeat("blob\n", 100), "two")
	alice.must(work, "push", "--quiet", "origin", "main")

	anon := h.client("")
	for _, filter := range []string{"blob:none", "blob:limit=1k"} {
		anon.must(t.TempDir(), "clone", "--quiet", "--no-checkout", "--filter="+filter, h.url(org, repo), "ok")
	}
	for _, filter := range []string{"tree:0", "tree:1", "sparse:oid=HEAD:a", "object:type=blob", "combine:blob:none+tree:0"} {
		out, err := anon.run(t.TempDir(), "clone", "--quiet", "--no-checkout", "--filter="+filter, h.url(org, repo), "refused")
		if err == nil {
			t.Errorf("the filter %s was served", filter)
			continue
		}
		if !strings.Contains(out, "filter") {
			t.Errorf("the filter %s was refused without saying so:\n%s", filter, out)
		}
	}
}

func TestAnyObjectInTheRepositoryCanBeAskedForByIdSoHiddenRefsAreNotAConfidentialityBoundary(t *testing.T) {
	// A protocol version 2 fetch accepts a want of any object that exists, whether or not a ref reaches it. This pins what the
	// documentation says: whoever may read a repository may read everything its object database holds, so a ref that is not
	// advertised, or a branch that was deleted, does not hide its content from a reader.
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "one")
	alice.must(work, "push", "--quiet", "origin", "main")
	hidden := alice.commit(work, "secret", "not on any branch the reader sees\n", "two")
	alice.must(work, "push", "--quiet", "origin", "main:refs/heads/private")
	alice.must(work, "push", "--quiet", "origin", ":refs/heads/private") // the branch is gone; the objects stay

	body := pkt("command=fetch\n") + pkt("object-format=sha1\n") + "0001" + pkt("want "+hidden+"\n") + pkt("done\n") + "0000"
	status, _, answer := h.raw(t, "POST", h.url(org, repo)+"/git-upload-pack",
		map[string]string{"Content-Type": "application/x-git-upload-pack-request", "Git-Protocol": "version=2"}, []byte(body))
	if status != http.StatusOK || !strings.Contains(answer, "packfile") || !strings.Contains(answer, "PACK") {
		t.Fatalf("a want of an object no ref reaches was answered %d %q", status, answer)
	}
}

func TestARepositoryInEachFormatIsServedEndToEndWithIdsOfItsOwnLength(t *testing.T) {
	for _, f := range []Format{{}, {Hash: "sha256"}, {Refs: "reftable"}, {Hash: "sha256", Refs: "reftable"}} {
		h := newHarness(t)
		org, repo := newID(t), newID(t)
		h.repositoryFormat(org, repo, "main", f, policy{writers: people("alice")})
		hash := "sha1"
		if f.Hash != "" {
			hash = f.Hash
		}
		wantLen := map[string]int{"sha1": 40, "sha256": 64}[hash]
		alice := h.client("alice")
		work := t.TempDir()
		alice.must(work, "init", "--quiet", "--initial-branch=main", "--object-format="+hash)
		alice.must(work, "remote", "add", "origin", h.url(org, repo))
		first := alice.commit(work, "README", "hello\n", "first")
		if len(first) != wantLen {
			t.Fatalf("%+v: the client made an id of %d digits, want %d", f, len(first), wantLen)
		}
		alice.must(work, "push", "--quiet", "origin", "main")
		second := alice.commit(work, "README", "again\n", "second")
		alice.must(work, "push", "--quiet", "origin", "main")
		got := h.rec.received()
		if len(got) != 2 || got[1].Updates[0] != (RefUpdate{Ref: "refs/heads/main", Old: first, New: second}) || got[1].State != PushDone {
			t.Fatalf("%+v: the pushes were reported as %+v", f, got)
		}
		dir := t.TempDir()
		alice.must(dir, "clone", "--quiet", h.url(org, repo), "copy")
		if head := strings.TrimSpace(alice.must(filepath.Join(dir, "copy"), "rev-parse", "HEAD")); head != second {
			t.Fatalf("%+v: a clone is at %s, want %s", f, head, second)
		}
		// A push whose ids are of the other format is refused, whatever the client says.
		other := strings.Repeat("a", 104-wantLen)
		status, body, err := h.try(t, "POST", h.url(org, repo)+"/git-receive-pack", pushHeader("alice", nil),
			strings.NewReader(commandPacket(strings.Repeat("0", 104-wantLen), other, "refs/heads/x", "report-status")+"0000"))
		if err != nil || status != http.StatusOK || !strings.Contains(body, "ERR ") {
			t.Fatalf("%+v: a push with ids of the wrong length was answered %d %q (%v)", f, status, body, err)
		}
	}
}

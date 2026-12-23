package role

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

func TestAPushOverTheLimitIsRefusedInWordsThatNameTheLimitAndNothingChanges(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Limits.MaxPushBytes = 64 << 10 })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	big := make([]byte, 2<<20) // random bytes do not compress: the pack is as large as the file
	if _, err := rand.Read(big); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "big"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	alice.must(work, "add", "big")
	alice.must(work, "commit", "--quiet", "-m", "big")
	out, err := alice.run(work, "push", "origin", "main")
	if err == nil {
		t.Fatalf("a push over the limit succeeded:\n%s", out)
	}
	if !strings.Contains(out, "64 KiB") || !strings.Contains(out, "Push less at a time") {
		t.Logf("git printed:\n%s", out)
		t.Fatal("the pusher was not told the limit and what to do about it")
	}
	if refs := alice.must(work, "ls-remote", "origin"); strings.TrimSpace(refs) != "" {
		t.Fatalf("a refused push left refs:\n%s", refs)
	}
	if n := len(h.rec.received()); n != 0 {
		t.Fatalf("a refused push was reported %d times", n)
	}
	var sawTooLarge bool
	for _, o := range h.rec.observed() {
		sawTooLarge = sawTooLarge || o.Outcome == OutcomeTooLarge
	}
	if !sawTooLarge {
		t.Fatal("the refusal was not observed as too large")
	}
}

func TestADeclaredLengthOverTheLimitIsRefusedBeforeAnythingIsRead(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Limits.MaxPushBytes, c.Limits.MaxFetchBytes = 1<<10, 512 })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	hdr := func(svc string) map[string]string {
		return map[string]string{"Content-Type": "application/x-" + svc + "-request", "Authorization": "Basic " + basic("alice")}
	}
	status, _, body := h.raw(t, "POST", h.url(org, repo)+"/git-receive-pack", hdr("git-receive-pack"), bytes.Repeat([]byte("0"), 2<<10))
	if status != http.StatusOK || !strings.Contains(body, "ERR ") || !strings.Contains(body, "1 KiB") {
		t.Fatalf("a push over its limit: %d %q", status, body)
	}
	status, _, body = h.raw(t, "POST", h.url(org, repo)+"/git-upload-pack", hdr("git-upload-pack"), bytes.Repeat([]byte("0"), 1<<10))
	if status != http.StatusOK || !strings.Contains(body, "ERR ") || !strings.Contains(body, "512 bytes") || !strings.Contains(body, "--depth") {
		t.Fatalf("a fetch request over its limit: %d %q", status, body)
	}
}

func TestAGzipBodyThatInflatesPastTheLimitIsRefused(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Limits.MaxFetchBytes = 4 << 10 })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true})
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	// A protocol version 2 ls-refs request with a million bytes of ref-prefix arguments and no flush: Git reads them all before it
	// answers. It packs to a few kilobytes.
	if _, err := zw.Write([]byte("0014command=ls-refs\n0001" + strings.Repeat("0013ref-prefix refs/\n", 50000))); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if packed.Len() > 4<<10 {
		t.Fatalf("the test's bomb is %d bytes packed; it must be under the limit", packed.Len())
	}
	status, _, body := h.raw(t, "POST", h.url(org, repo)+"/git-upload-pack",
		map[string]string{"Content-Type": "application/x-git-upload-pack-request", "Content-Encoding": "gzip", "Git-Protocol": "version=2"}, packed.Bytes())
	if status != http.StatusOK || !strings.Contains(body, "ERR ") || !strings.Contains(body, "4 KiB") {
		t.Fatalf("a body that inflates past the limit was answered %d %q", status, body)
	}
}

func TestACapReaderStopsABodyAtItsLimitHoweverItIsPacked(t *testing.T) {
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	if _, err := zw.Write(make([]byte, 1<<20)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	r, closeGzip, err := inflate(&packed, 4<<10)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	_, err = out.ReadFrom(r)
	if closeErr := closeGzip.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if !errors.Is(err, errTooLarge) || out.Len() != 4<<10 {
		t.Fatalf("read %d bytes then %v; want 4096 bytes then errTooLarge", out.Len(), err)
	}
}

func TestMalformedRequestsAreRefusedAndRunNoGit(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	base := h.url(org, repo)
	post := func(svc, ctype string, header map[string]string, body []byte) (int, string) {
		hd := map[string]string{"Content-Type": ctype, "Authorization": "Basic " + basic("alice")}
		for k, v := range header {
			hd[k] = v
		}
		status, _, b := h.raw(t, "POST", base+"/git-"+svc, hd, body)
		return status, b
	}
	for _, tc := range []struct {
		name   string
		status int
		do     func() (int, string)
		want   string
	}{
		{"garbage in place of packets", 200, func() (int, string) {
			return post("upload-pack", "application/x-git-upload-pack-request", nil, []byte("hello world, this is not git"))
		}, "not a git-upload-pack request"},
		{"an empty body", 200, func() (int, string) { return post("upload-pack", "application/x-git-upload-pack-request", nil, nil) }, "not a git-upload-pack request"},
		{"a push that is not commands", 200, func() (int, string) {
			return post("receive-pack", "application/x-git-receive-pack-request", nil, []byte("0008abcd0000"))
		}, "not a git-receive-pack request"},
		{"a push with no status asked for", 200, func() (int, string) {
			line := strings.Repeat("0", 40) + " " + strings.Repeat("1", 40) + " refs/heads/x\x00 agent=x\n"
			return post("receive-pack", "application/x-git-receive-pack-request", nil, []byte(pkt(line)+"0000"))
		}, "status of each ref"},
		{"the wrong content type", 415, func() (int, string) { return post("upload-pack", "text/plain", nil, []byte("0000")) }, "application/x-git-upload-pack-request"},
		{"an encoding it does not read", 415, func() (int, string) {
			return post("upload-pack", "application/x-git-upload-pack-request", map[string]string{"Content-Encoding": "br"}, []byte("0000"))
		}, "encoding"},
		{"a body that is not gzip", 200, func() (int, string) {
			return post("upload-pack", "application/x-git-upload-pack-request", map[string]string{"Content-Encoding": "gzip"}, []byte("plainly not gzip"))
		}, "not valid gzip"},
		{"a protocol header with a bad version", 200, func() (int, string) {
			return post("upload-pack", "application/x-git-upload-pack-request", map[string]string{"Git-Protocol": "version=9"}, []byte("0000"))
		}, "Git-Protocol"},
		{"a protocol header that tries to add a variable", 200, func() (int, string) {
			return post("upload-pack", "application/x-git-upload-pack-request", map[string]string{"Git-Protocol": "version=2:GIT_EXEC_PATH=/tmp"}, []byte("0000"))
		}, "Git-Protocol"},
	} {
		status, body := tc.do()
		// A refusal of a transfer is sent as Git's own error with status 200 (see refuseTransfer), or as the status itself.
		if status != tc.status || !strings.Contains(body, tc.want) {
			t.Errorf("%s: got %d %q, want %d with %q", tc.name, status, body, tc.status, tc.want)
		}
	}
	for _, p := range h.runner.processes() {
		if strings.Contains(strings.Join(p.Args, " "), "upload-pack") || strings.Contains(strings.Join(p.Args, " "), "receive-pack") {
			t.Fatalf("git was run for a malformed request: %v", p.Args)
		}
	}
}

func TestAddressesAndMethodsTheServerDoesNotServeAreRefused(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	base := h.url(org, repo)
	for _, tc := range []struct {
		name, method, path string
		status             int
	}{
		{"the dumb protocol", "GET", "/info/refs", 403},
		{"a file of the repository, dumb", "GET", "/HEAD", 403},
		{"objects, dumb", "GET", "/objects/info/packs", 403},
		{"a credential in the address", "GET", "/info/refs?service=git-upload-pack&token=abc", 400},
		{"a credential in the address in other case", "GET", "/info/refs?service=git-upload-pack&Access_Token=abc", 400},
		{"the wrong method", "DELETE", "/git-upload-pack", 405},
		{"a GET of a service", "GET", "/git-upload-pack", 405},
		{"a path the server does not serve", "PUT", "/config", 404},
	} {
		status, _, _ := h.raw(t, tc.method, base+tc.path, nil, nil)
		if status != tc.status {
			t.Errorf("%s: got %d, want %d", tc.name, status, tc.status)
		}
	}
}

func pkt(s string) string { return hex4(len(s)+4) + s }

func hex4(n int) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[n>>12&15], digits[n>>8&15], digits[n>>4&15], digits[n&15]})
}

// blockingRunner holds every process it is given until released, to hold the slots of the server.
type blockingRunner struct {
	inner   Runner
	started chan struct{}
	release chan struct{}
}

func (b *blockingRunner) Run(ctx context.Context, p Process) error {
	if len(p.Args) > 0 && strings.Contains(strings.Join(p.Args, " "), "--advertise-refs") {
		b.started <- struct{}{}
		select {
		case <-b.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return b.inner.Run(ctx, p)
}

func TestARequestPastTheServersShareIsRefusedWithAHintAndACallerPastItsShareAtOnce(t *testing.T) {
	block := &blockingRunner{started: make(chan struct{}, 4), release: make(chan struct{})}
	h := newHarness(t, func(c *Config) {
		c.Limits.MaxConcurrent, c.Limits.MaxPerCaller, c.Limits.QueueWait = 2, 1, 50*time.Millisecond
	})
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true})
	block.inner = h.storage.git.runner
	h.storage.git.runner = block // after the repository is made: making it runs git too
	url := h.url(org, repo) + "/info/refs?service=git-upload-pack"
	var wg sync.WaitGroup
	results := make(chan int, 4)
	for _, user := range []string{"u1", "u2"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, _, _ := h.raw(t, "GET", url, map[string]string{"Authorization": "Basic " + basic(user)}, nil)
			results <- status
		}()
		<-block.started
	}
	// Both slots are held. A third caller waits QueueWait and is refused with a hint.
	status, header, body := h.raw(t, "GET", url, map[string]string{"Authorization": "Basic " + basic("u3")}, nil)
	if status != http.StatusServiceUnavailable || header.Get("Retry-After") == "" || !strings.Contains(body, "limit of 2 requests") {
		t.Fatalf("a request past the server's share was answered %d %q (Retry-After %q)", status, body, header.Get("Retry-After"))
	}
	// A caller who already holds their share is refused at once, without waiting.
	started := time.Now()
	status, header, body = h.raw(t, "GET", url, map[string]string{"Authorization": "Basic " + basic("u1")}, nil)
	if status != http.StatusTooManyRequests || header.Get("Retry-After") == "" || !strings.Contains(body, "most one caller may have") || time.Since(started) > 40*time.Millisecond {
		t.Fatalf("a caller past their share was answered %d %q after %s", status, body, time.Since(started))
	}
	close(block.release)
	wg.Wait()
	close(results)
	for s := range results {
		if s != 200 {
			t.Fatalf("a request that held a slot ended with %d", s)
		}
	}
	// The slots are free again.
	if status, _, _ = h.raw(t, "GET", url, map[string]string{"Authorization": "Basic " + basic("u3")}, nil); status != 200 {
		t.Fatalf("after the others finished, a request was answered %d", status)
	}
}

// hangRunner never finishes until its context ends, as a stuck git does.
type hangRunner struct{}

func (hangRunner) Run(ctx context.Context, _ Process) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestATransferThatOutlastsItsTimeLimitIsEndedAndToldWhy(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.Limits.AdvertiseTimeout = 100 * time.Millisecond
	})
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true})
	h.storage.git.runner = hangRunner{}
	status, _, body := h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", nil, nil)
	if status != http.StatusGatewayTimeout || !strings.Contains(body, "took longer than 100ms") {
		t.Fatalf("an advertisement that hung was answered %d %q", status, body)
	}
}

func TestATransferThatMakesNoProgressIsEndedByTheIdleWatchAndNotBeforeAnyBytesMoveItsClockOn(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC))
	pacer := wait.NewFakePacer()
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	touch, stop := watchIdle(ctx, cancel, slog.New(slog.DiscardHandler), clk, pacer, 4*time.Second)
	defer stop()
	for pacer.Beats() == 0 {
		// The watch starts its rhythm in a task: wait for it to be running before time is moved.
		runtime.Gosched()
	}
	clk.Advance(3 * time.Second)
	touch() // bytes moved: the idle time starts again
	clk.Advance(3 * time.Second)
	clk.Advance(2 * time.Second) // 5 seconds since the last byte, more than the 4 allowed
	pacer.Advance(time.Second)
	<-ctx.Done()
	if cause := context.Cause(ctx); !errors.Is(cause, errIdle) {
		t.Fatalf("the transfer was ended with %v, want errIdle", cause)
	}
}

func TestTheLimiterHoldsTheServersShareAndTheCallers(t *testing.T) {
	l := newLimiter(Limits{MaxConcurrent: 2, MaxPerCaller: 1, MaxPending: 10, RatePerCaller: 1, RateBurst: 1}, clock.NewFake(time.Unix(0, 0)))
	rel1, err := l.acquire(t.Context(), "a", time.Millisecond, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.acquire(t.Context(), "a", time.Millisecond, nil); !errors.Is(err, errCallerCap) {
		t.Fatalf("a second slot for one caller gave %v", err)
	}
	rel2, err := l.acquire(t.Context(), "b", time.Millisecond, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.acquire(t.Context(), "c", 5*time.Millisecond, nil); !errors.Is(err, errBusy) {
		t.Fatalf("a slot past the total gave %v", err)
	}
	rel1()
	rel3, err := l.acquire(t.Context(), "c", time.Millisecond, nil)
	if err != nil {
		t.Fatalf("a slot given back was not free: %v", err)
	}
	rel2()
	rel3()
	if len(l.callers) != 0 {
		t.Fatalf("the limiter still counts callers: %v", l.callers)
	}
}

func TestNegativeLimitsAreRefusedAndZeroTakesTheDefaults(t *testing.T) {
	if _, err := (Limits{MaxPushBytes: -1}).withDefaults(); !errors.Is(err, ErrLimits) {
		t.Fatalf("a negative limit gave %v", err)
	}
	if _, err := (Limits{Browse: BrowseLimits{MaxFiles: -1}}).withDefaults(); !errors.Is(err, ErrLimits) {
		t.Fatalf("a negative limit of the reads gave %v", err)
	}
	l, err := Limits{}.withDefaults()
	if err != nil {
		t.Fatal(err)
	}
	want := Limits{AdvertiseTimeout: time.Minute, IdleTimeout: 5 * time.Minute, MaxDuration: 6 * time.Hour, MaxPushBytes: 2 << 30,
		MaxFetchBytes: 32 << 20, MaxCommandBytes: 8 << 20, MaxConcurrent: 32, MaxPerCaller: 16, MaxAnonymous: 16, MaxPerAnonymous: 4, AnonymousMaxDuration: 30 * time.Minute, QueueWait: 30 * time.Second,
		MaxPending: 128, RatePerCaller: 50, RateBurst: 200, HeaderTimeout: 20 * time.Second,
		MaxChangedPaths: 1000, MaxChangedBytes: 32 << 10, ChangedPathsTimeout: 10 * time.Second,
		Browse: BrowseLimits{Timeout: 10 * time.Second, Total: 10 * time.Second, MaxAnswer: 4 << 20, MaxOutput: 8 << 20, MaxConcurrent: 8, MaxPerCaller: 6, MaxPerOrg: 6, MaxPending: 32, QueueWait: time.Second, MaxBlob: 512 << 10,
			MaxPatch: 256 << 10, MaxRaw: 16 << 20, MaxArchive: 512 << 20, ArchiveTotal: 5 * time.Minute, MaxFiles: 300, MaxCompareCommits: 250, MaxTreeEntries: 5000, MaxCount: 1000, MaxSkip: 50000, MaxBlameBytes: 1 << 20,
			MaxBlameLines: 500, CountBudget: 5 * time.Second, LastBudget: 6 * time.Second, LastWalk: 4000}}
	if l != want {
		t.Fatalf("the defaults are %+v, want %+v", l, want)
	}
}

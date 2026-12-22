package peer_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/cellpeer"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	git "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/peer"
)

// failing answers every read and write with err; what it does not say is not used.
type failing struct {
	git.Browser
	err error
}

func (f failing) Raw(context.Context, gitview.Caller, string, string) ([]byte, error) {
	return []byte("file\x00bytes"), f.err
}

func (f failing) PublishWrite(context.Context, gitview.Caller, gitview.Prepared) (gitview.Published, error) {
	return gitview.Published{}, f.err
}

func identity(t *testing.T) *cellpeer.Identity {
	t.Helper()
	id, err := cellpeer.New([]crypt.Derived{{Version: 1, Secret: [32]byte{7}}})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// serve starts handler behind the cell's TLS and returns a client of it that waits on at most inFlight calls.
func serve(t *testing.T, handler http.Handler, inFlight int) (*peer.Client, *httptest.Server) {
	t.Helper()
	id := identity(t)
	s := httptest.NewUnstartedServer(handler)
	s.TLS, s.EnableHTTP2 = id.ServerTLS(), true
	s.StartTLS()
	t.Cleanup(s.Close)
	c, err := peer.NewClient(func(gitview.Caller) string { return s.Listener.Addr().String() }, inFlight, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	httpClient, err := id.Client(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	c.Connect(httpClient)
	return c, s
}

func behind(t *testing.T, b git.Browser) (*peer.Client, *httptest.Server) {
	t.Helper()
	return serve(t, peer.Handler(func() (git.Browser, bool) { return b, b != nil }, slog.New(slog.DiscardHandler)), 4)
}

// What the module tests an error for is the same through a peer as it is at home.
func TestTheErrorsOfAReadCrossAsTheyAre(t *testing.T) {
	all := []error{gitview.ErrInvalid, gitview.ErrNotFound, gitview.ErrNoRepository, gitview.ErrNoPath, gitview.ErrBusy, gitview.ErrNotReady,
		gitview.ErrTooLarge, gitview.ErrTooSlow, gitview.ErrCommandFailed, gitview.ErrConflict, gitview.ErrUnknown}
	for _, sent := range []error{
		gitview.NoRepository(), gitview.NoPath("a"), gitview.Invalid("a ref"), gitview.Missing("no ref"), gitview.ErrBusy, gitview.ErrUnknown,
		errors.Join(gitview.ErrTooSlow, gitview.ErrTooLarge), errors.New("anything else"),
		&gitview.Conflict{Branch: "main", Tip: "abc", Files: []gitview.MovedFile{{Path: "a", Blob: "b"}}, Detail: "a moved"},
	} {
		c, _ := behind(t, failing{err: sent})
		_, got := c.Raw(t.Context(), gitview.Caller{Key: "someone"}, "main", "a")
		if got == nil {
			t.Fatalf("%v did not cross", sent)
		}
		for _, target := range all {
			if errors.Is(got, target) != errors.Is(sent, target) {
				t.Errorf("%v crossed as %v: they differ about %v", sent, got, target)
			}
		}
		var wantR, gotR *gitview.Refusal
		if errors.As(sent, &wantR) != errors.As(got, &gotR) || (wantR != nil && wantR.Detail != gotR.Detail) {
			t.Errorf("the refusal of %v crossed as %v", sent, got)
		}
		var wantC, gotC *gitview.Conflict
		if errors.As(sent, &wantC) && (!errors.As(got, &gotC) || gotC.Detail != wantC.Detail || len(gotC.Files) != 1 || gotC.Tip != "abc") {
			t.Errorf("the conflict crossed as %v", got)
		}
	}
	c, _ := behind(t, failing{})
	if got, err := c.Raw(t.Context(), gitview.Caller{}, "main", "a"); err != nil || string(got) != "file\x00bytes" {
		t.Errorf("a file: %q %v", got, err)
	}
	c, _ = behind(t, nil)
	if _, err := c.Raw(t.Context(), gitview.Caller{}, "main", "a"); !errors.Is(err, gitview.ErrNotReady) {
		t.Errorf("a Git server with no Git yet: %v", err)
	}
}

// With the Git server gone a read says it cannot be reached; a publish that may have arrived says it does not know.
func TestALostCallIsSaidForWhatItIs(t *testing.T) {
	c, s := behind(t, failing{})
	s.Close()
	_, err := c.Raw(t.Context(), gitview.Caller{}, "main", "a")
	if !errors.Is(err, gitview.ErrUnreachable) || !errors.Is(err, gitview.ErrNotReady) {
		t.Errorf("a read with the server gone: %v", err)
	}
	if _, err = c.PublishWrite(t.Context(), gitview.Caller{}, gitview.Prepared{}); !errors.Is(err, gitview.ErrUnreachable) {
		t.Errorf("a publish that never left: %v", err)
	}
	dropped, _ := serve(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }), 4)
	if _, err = dropped.PublishWrite(t.Context(), gitview.Caller{}, gitview.Prepared{}); !errors.Is(err, gitview.ErrUnknown) {
		t.Errorf("a publish cut off after it was sent: %v", err)
	}
	early, err := peer.NewClient(func(gitview.Caller) string { return "" }, 1, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = early.Holds(t.Context(), gitview.Caller{}, "main", "c"); !errors.Is(err, gitview.ErrNotReady) {
		t.Errorf("a client not yet connected: %v", err)
	}
}

// A Git server that stops answering holds at most the calls the bound allows, for at most the time the caller gives: the rest are
// told at once that it is busy, so the server that asks keeps its connections of the database for everything else.
func TestASilentGitServerHoldsNoMoreThanTheBound(t *testing.T) {
	const bound = 3
	arrived, release := make(chan struct{}, bound), make(chan struct{})
	c, _ := serve(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		arrived <- struct{}{}
		<-release
	}), bound)
	defer close(release)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, bound)
	for range bound {
		spawn.Go(ctx, "a caller", func(ctx context.Context) error {
			_, err := c.Raw(ctx, gitview.Caller{}, "main", "a")
			done <- err
			return nil
		})
	}
	for range bound {
		<-arrived
	}
	if _, err := c.Raw(t.Context(), gitview.Caller{}, "main", "a"); !errors.Is(err, gitview.ErrBusy) {
		t.Errorf("one call more than the bound: %v", err)
	}
	stop()
	for range bound {
		if err := <-done; !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "reached") {
			t.Errorf("a call whose caller gave up: %v", err)
		}
	}
}

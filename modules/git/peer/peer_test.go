package peer_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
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

func (f failing) Archive(context.Context, gitview.Caller, gitview.ArchiveQuery) (io.ReadCloser, int64, error) {
	if f.err != nil {
		return nil, 0, f.err
	}
	return io.NopCloser(strings.NewReader("PK\x00snapshot")), 11, nil
}

// serve starts handler behind TLS and returns a client of it that waits on at most inFlight calls. Who may connect is kernel/cellpeer's
// business and is tested there.
func serve(t *testing.T, handler http.Handler, inFlight int) (*peer.Client, *httptest.Server) {
	t.Helper()
	s := httptest.NewTLSServer(handler)
	t.Cleanup(s.Close)
	c, err := peer.NewClient(func(gitview.Caller) string { return s.Listener.Addr().String() }, inFlight, clock.NewFake(time.Unix(1_800_000_000, 0)), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	c.Connect(s.Client(), s.Client())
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
		&gitview.NoMerge{Why: gitview.Conflicts, Files: []string{"a"}, More: true, Detail: "a is in conflict"},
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
		sameDetail(t, sent, got)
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

// merging makes a merge of what it is asked, and names two refs.
type merging struct {
	git.Browser
	asked gitview.Merge
}

func (m *merging) PrepareMerge(_ context.Context, _ gitview.Caller, asked gitview.Merge) (gitview.Prepared, error) {
	m.asked = asked
	return gitview.Prepared{Ref: "refs/heads/main", Commit: "c", Pack: []byte{0, 1}, Drop: "refs/heads/topic", DropAt: "h"}, nil
}

func (*merging) Names(context.Context, gitview.Caller) ([]gitview.RefAt, error) {
	return []gitview.RefAt{{Ref: "refs/heads/main", Commit: "a"}, {Ref: "refs/tags/v1", Commit: "b"}}, nil
}

// A merge and the list of names cross whole: a server with no disk merges pull requests too.
func TestAMergeAndTheNamesOfRefsCross(t *testing.T) {
	b := &merging{}
	c, _ := behind(t, b)
	want := gitview.Merge{Source: "topic", Target: "main", Head: "h", Method: gitview.Squash, Message: "m", CreditAuthors: true, By: gitview.Person{Name: "n", Address: "a"},
		When: time.Unix(1_700_000_000, 0).UTC(), DeleteSource: true}
	p, err := c.PrepareMerge(t.Context(), gitview.Caller{}, want)
	if err != nil || b.asked != want || p.Drop != "refs/heads/topic" || p.DropAt != "h" || len(p.Pack) != 2 {
		t.Errorf("asked %+v, was asked %+v, answered %+v %v", want, b.asked, p, err)
	}
	if names, nerr := c.Names(t.Context(), gitview.Caller{}); nerr != nil || len(names) != 2 || names[1] != (gitview.RefAt{Ref: "refs/tags/v1", Commit: "b"}) {
		t.Errorf("the names: %v %v", names, nerr)
	}
}

// sameDetail says what a refusal and a conflict say crossed with them.
func sameDetail(t *testing.T, sent, got error) {
	t.Helper()
	var wantR, gotR *gitview.Refusal
	if errors.As(sent, &wantR) != errors.As(got, &gotR) || (wantR != nil && wantR.Detail != gotR.Detail) {
		t.Errorf("the refusal of %v crossed as %v", sent, got)
	}
	var wantM, gotM *gitview.NoMerge
	if errors.As(sent, &wantM) != errors.As(got, &gotM) || (wantM != nil && (wantM.Why != gotM.Why || wantM.More != gotM.More || wantM.Detail != gotM.Detail || !slices.Equal(wantM.Files, gotM.Files))) {
		t.Errorf("why a merge cannot be made crossed as %v", got)
	}
	var wantC, gotC *gitview.Conflict
	if errors.As(sent, &wantC) && (!errors.As(got, &gotC) || gotC.Detail != wantC.Detail || len(gotC.Files) != 1 || gotC.Tip != "abc") {
		t.Errorf("the conflict crossed as %v", got)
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
	early, err := peer.NewClient(func(gitview.Caller) string { return "" }, 1, clock.NewFake(time.Unix(1_800_000_000, 0)), slog.New(slog.DiscardHandler))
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
	const bound = 3 // each caller is of an Organization of its own, so only the bound of all of them holds them
	arrived, release := make(chan struct{}, bound), make(chan struct{})
	c, _ := serve(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		arrived <- struct{}{}
		<-release
	}), bound)
	defer close(release)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, bound)
	callers := make([]*spawn.Task, bound)
	for i := range callers {
		callers[i] = spawn.Go(ctx, "a caller", func(ctx context.Context) error {
			_, err := c.Raw(ctx, gitview.Caller{Organization: uuid.New()}, "main", "a")
			done <- err
			return nil
		})
	}
	defer func() {
		for _, caller := range callers {
			if err := caller.Wait(t.Context()); err != nil {
				t.Error(err)
			}
		}
	}()
	for range bound {
		<-arrived
	}
	if _, err := c.Raw(t.Context(), gitview.Caller{Organization: uuid.New()}, "main", "a"); !errors.Is(err, gitview.ErrBusy) {
		t.Errorf("one call more than the bound: %v", err)
	}
	stop()
	for range bound {
		if err := <-done; !errors.Is(err, context.Canceled) || errors.Is(err, gitview.ErrUnreachable) {
			t.Errorf("a call whose caller gave up: %v", err)
		}
	}
}

// slow answers no read of one Organization until it is let go, and every other at once.
type slow struct {
	git.Browser
	of       uuid.UUID
	arrived  chan struct{}
	released chan struct{}
}

func (s slow) Raw(_ context.Context, who gitview.Caller, _, _ string) ([]byte, error) {
	if who.Organization == s.of {
		s.arrived <- struct{}{}
		<-s.released
	}
	return nil, nil
}

// One Organization's slow reads do not use up the places a server has for asking: what is left answers every other.
func TestOneOrganizationCannotTakeEveryPlace(t *testing.T) {
	const bound = 4
	first, second := uuid.New(), uuid.New()
	b := slow{of: first, arrived: make(chan struct{}, bound), released: make(chan struct{})}
	c, _ := serve(t, peer.Handler(func() (git.Browser, bool) { return b, true }, slog.New(slog.DiscardHandler)), bound)
	ctx, stop := context.WithCancel(t.Context())
	refused := make(chan error, bound)
	callers := make([]*spawn.Task, bound)
	for i := range callers {
		callers[i] = spawn.Go(ctx, "a caller", func(ctx context.Context) error {
			_, err := c.Raw(ctx, gitview.Caller{Organization: first}, "main", "a")
			refused <- err
			return nil
		})
	}
	// Half the places are its share: two wait on the Git server, and the other two are told at once that it is busy.
	for range bound / 2 {
		<-b.arrived
		if err := <-refused; !errors.Is(err, gitview.ErrBusy) {
			t.Errorf("a call past the share: %v", err)
		}
	}
	if _, err := c.Raw(t.Context(), gitview.Caller{Organization: second}, "main", "a"); err != nil {
		t.Errorf("another Organization beside them: %v", err)
	}
	close(b.released)
	stop()
	for _, caller := range callers {
		if err := caller.Wait(t.Context()); err != nil {
			t.Error(err)
		}
	}
}

// writes takes any commit.
type writes struct{ git.Browser }

func (writes) PrepareWrite(context.Context, gitview.Caller, gitview.Write) (gitview.Prepared, error) {
	return gitview.Prepared{}, nil
}

// A commit crosses whatever its text is made of: markup is not made six times as long on the way. One that is larger than a call may be
// is said to be too large, not to be a server that cannot be reached.
func TestACommitOfMarkupCrossesAndOneTooLargeIsSaidToBe(t *testing.T) {
	c, _ := behind(t, writes{})
	commit := func(text string) error {
		_, err := c.PrepareWrite(t.Context(), gitview.Caller{}, gitview.Write{Branch: "main", Changes: []gitview.Change{{Action: gitview.ActionAdd, Path: "a.html", Text: &text}}})
		return err
	}
	if err := commit(strings.Repeat("<&>", 1<<20)); err != nil {
		t.Errorf("3 MiB of markup: %v", err)
	}
	if err := commit(strings.Repeat("\x01", 2*gitview.MaxWriteText)); !errors.Is(err, gitview.ErrTooLarge) || errors.Is(err, gitview.ErrUnreachable) {
		t.Errorf("a commit larger than a call takes: %v", err)
	}
}

// A snapshot crosses as its bytes with their length, its failure as the failure of any read, and its place is given back when it is
// closed.
func TestASnapshotCrossesAsItsBytesAndItsPlaceIsGivenBack(t *testing.T) {
	c, _ := behind(t, failing{})
	who := gitview.Caller{Key: "someone"}
	q := gitview.ArchiveQuery{Rev: "main", Format: "zip", Folder: "a"}
	for range 5 { // one Organization holds two places of the four
		rc, size, err := c.Archive(t.Context(), who, q)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(rc)
		if err != nil || size != 11 || string(got) != "PK\x00snapshot" {
			t.Fatalf("%d %q %v", size, got, err)
		}
		if err = rc.Close(); err != nil {
			t.Fatal(err)
		}
	}
	c, _ = behind(t, failing{err: gitview.ErrTooLarge})
	if _, _, err := c.Archive(t.Context(), who, q); !errors.Is(err, gitview.ErrTooLarge) {
		t.Errorf("a snapshot that is too large: %v", err)
	}
}

// reading keeps what each change of a commit it is asked for says.
type reading struct {
	git.Browser
	got map[string]string
}

func (r *reading) PrepareWrite(_ context.Context, _ gitview.Caller, w gitview.Write) (gitview.Prepared, error) {
	for _, c := range w.Changes {
		content, size, ok := c.Content()
		if !ok {
			continue
		}
		data, err := io.ReadAll(content)
		if err != nil || int64(len(data)) != size {
			return gitview.Prepared{}, gitview.Invalid("%q came short", c.Path)
		}
		r.got[c.Path] = string(data)
	}
	return gitview.Prepared{Held: "held"}, nil
}

// The files of a commit cross as their bytes after the message, each to its own change, whether they were given as bytes, as a
// stream or as text; a held pack is named in the answer.
func TestTheContentsOfACommitCrossAfterTheMessage(t *testing.T) {
	r := &reading{got: map[string]string{}}
	c, _ := behind(t, r)
	text := "a line\n"
	p, err := c.PrepareWrite(t.Context(), gitview.Caller{}, gitview.Write{Branch: "main", Changes: []gitview.Change{
		{Action: gitview.ActionAdd, Path: "bytes", Binary: []byte("\x00\nfirst\n")},
		{Action: gitview.ActionAdd, Path: "text", Text: &text},
		{Action: gitview.ActionAdd, Path: "stream", Stream: &gitview.Stream{Size: 3, Open: func() io.Reader { return strings.NewReader("\n\xff\n") }}},
		{Action: gitview.ActionAdd, Path: "empty", Binary: []byte{}},
		{Action: gitview.ActionDelete, Path: "gone"},
	}})
	want := map[string]string{"bytes": "\x00\nfirst\n", "text": text, "stream": "\n\xff\n", "empty": ""}
	if err != nil || p.Held != "held" || !maps.Equal(r.got, want) {
		t.Errorf("crossed as %q, %+v %v", r.got, p, err)
	}
}

package peer_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	git "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/peer"
)

// reads answers every operation and keeps what it was asked and by whom.
type reads struct {
	git.Browser
	asked *[]string
}

func (r reads) note(op string, c gitview.Caller, arg string) {
	*r.asked = append(*r.asked, op+" "+c.Key+" "+arg)
}

func (r reads) Refs(_ context.Context, c gitview.Caller, q gitview.RefQuery) (gitview.RefPage, error) {
	r.note("refs", c, q.Contains)
	return gitview.RefPage{Items: []gitview.Ref{{Name: "main"}}}, nil
}

func (r reads) Commits(_ context.Context, c gitview.Caller, q gitview.CommitQuery) (gitview.CommitPage, error) {
	r.note("commits", c, q.Rev)
	return gitview.CommitPage{}, nil
}

func (r reads) Commit(_ context.Context, c gitview.Caller, rev, path string) (gitview.Commit, error) {
	r.note("commit", c, rev+" "+path)
	return gitview.Commit{}, nil
}

func (r reads) Tree(_ context.Context, c gitview.Caller, q gitview.TreeQuery) (gitview.Tree, error) {
	r.note("tree", c, q.Path)
	return gitview.Tree{Path: q.Path}, nil
}

func (r reads) Blob(_ context.Context, c gitview.Caller, rev, path string) (gitview.Blob, error) {
	r.note("blob", c, rev+" "+path)
	return gitview.Blob{Path: path}, nil
}

func (r reads) Compare(_ context.Context, c gitview.Caller, q gitview.CompareQuery) (gitview.Compare, error) {
	r.note("compare", c, q.Base)
	return gitview.Compare{}, nil
}

func (r reads) Blame(_ context.Context, c gitview.Caller, q gitview.BlameQuery) (gitview.Blame, error) {
	r.note("blame", c, q.Path)
	return gitview.Blame{}, nil
}

func (r reads) Holds(_ context.Context, c gitview.Caller, branch, commit string) (bool, error) {
	r.note("holds", c, branch+" "+commit)
	return true, nil
}

// Every read reaches the server that holds the repository with its caller and its arguments, and comes back with what it answered.
func TestEveryReadReachesTheOtherServerWithItsCallerAndItsArguments(t *testing.T) {
	var asked []string
	c, _ := behind(t, reads{asked: &asked})
	who := gitview.Caller{Key: "me"}
	refs, err1 := c.Refs(t.Context(), who, gitview.RefQuery{Contains: "ma"})
	_, err2 := c.Commits(t.Context(), who, gitview.CommitQuery{Rev: "main"})
	_, err3 := c.Commit(t.Context(), who, "abc", "a.go")
	tree, err4 := c.Tree(t.Context(), who, gitview.TreeQuery{Path: "src"})
	blob, err5 := c.Blob(t.Context(), who, "main", "a.go")
	_, err6 := c.Compare(t.Context(), who, gitview.CompareQuery{Base: "v1"})
	_, err7 := c.Blame(t.Context(), who, gitview.BlameQuery{Path: "a.go"})
	held, err8 := c.Holds(t.Context(), who, "main", "abc")
	if err := errors.Join(err1, err2, err3, err4, err5, err6, err7, err8); err != nil {
		t.Fatal(err)
	}
	want := []string{"refs me ma", "commits me main", "commit me abc a.go", "tree me src", "blob me main a.go", "compare me v1", "blame me a.go", "holds me main abc"}
	if !slices.Equal(asked, want) {
		t.Errorf("asked %q", asked)
	}
	if len(refs.Items) != 1 || tree.Path != "src" || blob.Path != "a.go" || !held {
		t.Errorf("answers: %v %v %v %v", refs, tree, blob, held)
	}
}

// What is not a call is refused by the server, and a server with no Git yet says so to a snapshot too.
func TestACallThatIsNoneIsRefused(t *testing.T) {
	_, s := behind(t, reads{asked: new([]string)})
	for _, c := range []struct {
		op, body string
		want     int
	}{
		{"refs", "not json", http.StatusBadRequest},
		{"archive", "{", http.StatusBadRequest},
		{"tree", `{"args":"` + strings.Repeat("a", 33<<20) + `"}`, http.StatusRequestEntityTooLarge},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.URL+"/v1/"+c.op, strings.NewReader(c.body))
		if err != nil {
			t.Fatal(err)
		}
		res, err := s.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, derr := io.Copy(io.Discard, res.Body)
		if cerr := res.Body.Close(); derr != nil || cerr != nil {
			t.Fatal(errors.Join(derr, cerr))
		}
		if res.StatusCode != c.want {
			t.Errorf("%s: %d, want %d", c.op, res.StatusCode, c.want)
		}
	}
	empty, _ := behind(t, nil)
	if _, _, err := empty.Archive(t.Context(), gitview.Caller{}, gitview.ArchiveQuery{}); !errors.Is(err, gitview.ErrNotReady) {
		t.Errorf("a snapshot from a Git server with no Git: %v", err)
	}
}

// An answer that is not the other server's is said for what it may have done: a read cannot be had, a publish that may have arrived is
// not known, and an answer that says the call was too large says so.
func TestAnAnswerThatIsNotOneIsSaidForWhatItIs(t *testing.T) {
	answering := func(status int, body string) *peer.Client {
		c, _ := serve(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			if _, err := io.WriteString(w, body); err != nil {
				t.Errorf("the answer could not be written: %v", err)
			}
		}), 4)
		return c
	}
	who, q := gitview.Caller{}, gitview.ArchiveQuery{}
	for name, c := range map[string]struct {
		status int
		body   string
		want   error
	}{
		"a failure of the server":  {http.StatusInternalServerError, "", gitview.ErrUnreachable},
		"a body that is not JSON":  {http.StatusOK, "<html>", gitview.ErrUnreachable},
		"a call that is too large": {http.StatusRequestEntityTooLarge, "", gitview.ErrTooLarge},
	} {
		client := answering(c.status, c.body)
		if _, err := client.Refs(t.Context(), who, gitview.RefQuery{}); !errors.Is(err, c.want) {
			t.Errorf("%s, a read: %v", name, err)
		}
		if _, _, err := client.Archive(t.Context(), who, q); !errors.Is(err, gitview.ErrUnreachable) {
			t.Errorf("%s, a snapshot: %v", name, err)
		}
	}
	if _, err := answering(http.StatusOK, "<html>").PublishWrite(t.Context(), who, gitview.Prepared{}); !errors.Is(err, gitview.ErrUnknown) {
		t.Errorf("a publish with an answer that cannot be read: %v", err)
	}
}

// A client needs an address, a bound and a log, and one that is not connected, whose places are taken or whose caller has gone says so.
func TestAClientThatCannotCallSaysWhy(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	address := func(gitview.Caller) string { return "" }
	for _, make := range []func() (*peer.Client, error){
		func() (*peer.Client, error) {
			return peer.NewClient(nil, 1, clock.NewFake(time.Unix(1_800_000_000, 0)), quiet)
		},
		func() (*peer.Client, error) {
			return peer.NewClient(address, 0, clock.NewFake(time.Unix(1_800_000_000, 0)), quiet)
		},
		func() (*peer.Client, error) { return peer.NewClient(address, 1, nil, quiet) },
		func() (*peer.Client, error) {
			return peer.NewClient(address, 1, clock.NewFake(time.Unix(1_800_000_000, 0)), nil)
		},
	} {
		if _, err := make(); err == nil {
			t.Error("a client with something missing was made")
		}
	}
	early, err := peer.NewClient(address, 1, clock.NewFake(time.Unix(1_800_000_000, 0)), quiet)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = early.Archive(t.Context(), gitview.Caller{}, gitview.ArchiveQuery{}); !errors.Is(err, gitview.ErrNotReady) {
		t.Errorf("a snapshot before the client is connected: %v", err)
	}
	c, _ := behind(t, failing{})
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = c.Refs(gone, gitview.Caller{}, gitview.RefQuery{}); !errors.Is(err, context.Canceled) {
		t.Errorf("a caller that has gone: %v", err)
	}
	busy, _ := behind(t, failing{})
	who := gitview.Caller{}
	var held []io.ReadCloser
	for range 1 { // an Organization holds one place of archives
		rc, _, aerr := busy.Archive(t.Context(), who, gitview.ArchiveQuery{})
		if aerr != nil {
			t.Fatal(aerr)
		}
		held = append(held, rc)
	}
	if _, _, err = busy.Archive(t.Context(), who, gitview.ArchiveQuery{}); !errors.Is(err, gitview.ErrBusy) {
		t.Errorf("a snapshot past the Organization's places: %v", err)
	}
	for _, rc := range held {
		if err = rc.Close(); err != nil {
			t.Error(err)
		}
	}
}

package git

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

func TestFetchFileReadsAtABranchATagAndACommit(t *testing.T) {
	origin := newOrigin(t, map[string]string{"service.yaml": "name: api\n", "d/other.txt": "x\n"})
	gitIn(t, origin, "tag", "v1")
	head := strings.TrimSpace(gitIn(t, origin, "rev-parse", "main"))
	c := newClient(t, execRunner{}, nil)
	for _, ref := range []string{"main", "v1", head} {
		var buf bytes.Buffer
		sha, err := c.FetchFile(context.Background(), Source{URL: fileURL(origin), Ref: ref}, "service.yaml", &buf)
		if err != nil {
			t.Fatalf("ref %q: %v", ref, err)
		}
		if sha != head || buf.String() != "name: api\n" {
			t.Fatalf("ref %q: commit %s, content %q", ref, sha, buf.String())
		}
	}
}

func TestFetchFileReadsAnOlderCommit(t *testing.T) {
	origin := newOrigin(t, map[string]string{"service.yaml": "name: api\n"})
	first := strings.TrimSpace(gitIn(t, origin, "rev-parse", "main"))
	commitIn2(t, origin, "later")
	c := newClient(t, execRunner{}, nil)
	var buf bytes.Buffer
	sha, err := c.FetchFile(context.Background(), Source{URL: fileURL(origin), Ref: first}, "service.yaml", &buf)
	if err != nil || sha != first || buf.String() != "name: api\n" {
		t.Fatalf("a file is read at an older commit: %s, %q, %v", sha, buf.String(), err)
	}
}

func TestFetchFileRefusesWhatIsNotAFileAtThePath(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "a\n", "b.txt": "b\n", "d/other.txt": "x\n"})
	c := newClient(t, execRunner{}, nil)
	for _, path := range []string{"missing.txt", "d", "*.txt"} {
		var buf bytes.Buffer
		_, err := c.FetchFile(context.Background(), Source{URL: fileURL(origin), Ref: "main"}, path, &buf)
		if !errors.Is(err, ErrNoFile) {
			t.Fatalf("%q is not a file: %v", path, err)
		}
		if buf.Len() != 0 {
			t.Fatalf("%q wrote something", path)
		}
	}
}

func TestFetchFileHasACap(t *testing.T) {
	exact := strings.Repeat("x", MaxFile)
	origin := newOrigin(t, map[string]string{"exact.txt": exact, "over.txt": exact + "x"})
	c := newClient(t, execRunner{}, nil)
	var buf bytes.Buffer
	if _, err := c.FetchFile(context.Background(), Source{URL: fileURL(origin), Ref: "main"}, "exact.txt", &buf); err != nil || buf.String() != exact {
		t.Fatalf("a file of exactly the cap is read: %v", err)
	}
	var over bytes.Buffer
	if _, err := c.FetchFile(context.Background(), Source{URL: fileURL(origin), Ref: "main"}, "over.txt", &over); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("a file one byte over the cap is refused: %v", err)
	}
	if over.Len() != 0 {
		t.Fatal("a refused file writes nothing")
	}
}

func TestFetchFileRefusesPathsOutsideTheRepositoryBeforeAnyCommand(t *testing.T) {
	r := &recorder{next: execRunner{}}
	c := newClient(t, r, nil)
	for _, path := range []string{"", "../x", "/etc/passwd", "a/../../b", ".", "a\nb"} {
		var buf bytes.Buffer
		if _, err := c.FetchFile(context.Background(), Source{URL: "https://git.example.invalid/a.git", Ref: "main"}, path, &buf); !errors.Is(err, ErrPath) {
			t.Fatalf("%q is refused: %v", path, err)
		}
	}
	if len(r.calls()) != 0 {
		t.Fatal("no command runs for a refused path")
	}
}

func TestFetchFileRemovesItsTemporaryRepository(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "a\n"})
	c := newClient(t, execRunner{}, nil)
	var buf bytes.Buffer
	if _, err := c.FetchFile(context.Background(), Source{URL: fileURL(origin), Ref: "main"}, "a.txt", &buf); err != nil {
		t.Fatal(err)
	}
	left, err := filepath.Glob(filepath.Join(c.cfg.Scratch, "fetch-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("the temporary repository is removed: %v", left)
	}
}

// TestFetchFileMasksWhatTheRepositoryHolds: a credential's value that a file happens to contain is hidden in what FetchFile returns.
func TestFetchFileMasksWhatTheRepositoryHolds(t *testing.T) {
	const sha = "9f8e7d6c5b4a39281706f5e4d3c2b1a098765432"
	r := &recorder{next: scripted(func(c Command) error {
		switch subcommand(c) {
		case "ls-remote":
			_, err := c.Stdout.Write([]byte(sha + "\trefs/heads/main\n"))
			return err
		case "ls-tree":
			_, err := c.Stdout.Write([]byte("100644 blob " + sha + " 40\tnote.txt\x00"))
			return err
		case "cat-file":
			_, err := c.Stdout.Write([]byte("token is " + testSecret + "\n"))
			return err
		}
		return nil
	})}
	c := newClient(t, r, map[string]secrets.Reader{"inline": inlineFor(map[string]string{"deploy": testSecret})})
	var buf bytes.Buffer
	_, err := c.FetchFile(context.Background(), Source{URL: "https://git.example.invalid/a.git", Ref: "main", Auth: toTestHost("inline:deploy")}, "note.txt", &buf)
	if err != nil {
		t.Fatal(err)
	}
	if buf.String() != "token is ***\n" {
		t.Fatalf("the value is hidden in the file's text: %q", buf.String())
	}
}

func TestFetchFileRefSaysWhatKindOfRefItRead(t *testing.T) {
	origin := newOrigin(t, map[string]string{"service.yaml": "name: api\n"})
	gitIn(t, origin, "tag", "v1")
	head := strings.TrimSpace(gitIn(t, origin, "rev-parse", "main"))
	c := newClient(t, execRunner{}, nil)
	for ref, want := range map[string]RefKind{"main": RefBranch, "v1": RefTag, head: RefCommit, "": RefBranch} {
		var buf bytes.Buffer
		got, err := c.FetchFileRef(context.Background(), Source{URL: fileURL(origin), Ref: ref}, "service.yaml", &buf)
		if err != nil || got.Commit != head || got.Kind != want {
			t.Errorf("ref %q: %+v, %v, want %s at %s", ref, got, err, want, head)
		}
	}
}

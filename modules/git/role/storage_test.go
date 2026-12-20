package role

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

func newStorage(t *testing.T) *Storage { return newStorageWith(t) }

func newStorageWith(t *testing.T, opts ...StorageOption) *Storage {
	t.Helper()
	return openStorage(t, storageRoot(t), opts...)
}

// openStorage opens the storage under root, closing it when the test ends.
func openStorage(t *testing.T, root string, opts ...StorageOption) *Storage {
	t.Helper()
	gitPath := testlib.NeedTool(t, "git")
	s, err := NewStorage(t.Context(), root, gitPath, execRunner{binary: gitPath}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := s.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	return s
}

func TestARepositoryIsKeptUnderTheIdsOfItsOrganizationAndItselfAndNeverItsName(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "trunk"); err != nil {
		t.Fatal(err)
	}
	p, err := s.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(s.root, p)
	if err != nil {
		t.Fatal(err)
	}
	id := repo.String()
	if want := filepath.Join("repositories", org.String(), id[len(id)-2:], id+".git"); rel != want {
		t.Fatalf("a repository is kept at %s, want %s", rel, want)
	}
	head, err := os.ReadFile(filepath.Clean(filepath.Join(p, "HEAD")))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(head)); got != "ref: refs/heads/trunk" {
		t.Fatalf("HEAD is %q, but the default branch given was trunk (the old product fixed it to main)", got)
	}
	if entries, err := os.ReadDir(filepath.Join(p, "hooks")); err == nil && len(entries) > 0 {
		t.Fatalf("a new repository holds %d sample hooks; it must hold none", len(entries))
	}
}

func TestCreateExistsAndDeleteAnswerForEachRepositoryAlone(t *testing.T) {
	s := newStorage(t)
	org, a, b := newID(t), newID(t), newID(t)
	if ok, err := s.Exists(org, a); err != nil || ok {
		t.Fatalf("a repository nobody made exists: %v, %v", ok, err)
	}
	if err := s.Create(t.Context(), org, a, "main"); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(t.Context(), org, a, "main"); !errors.Is(err, ErrExists) {
		t.Fatalf("a second Create of one repository gave %v, want ErrExists", err)
	}
	if err := s.Create(t.Context(), org, b, "main"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(t.Context(), org, a); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Exists(org, a); err != nil || ok {
		t.Fatalf("a deleted repository exists: %v, %v", ok, err)
	}
	if ok, err := s.Exists(org, b); err != nil || !ok {
		t.Fatalf("the other repository was lost by a delete: %v, %v", ok, err)
	}
	if err := s.Delete(t.Context(), org, a); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a second Delete gave %v, want ErrNotFound", err)
	}
	keptOnly(t, s, a)
	if err := s.Create(t.Context(), org, a, "main"); err != nil {
		t.Fatalf("a deleted repository's id cannot be used again: %v", err)
	}
}

func TestAnIdThatIsNotAUUIDOrIsZeroReachesNoDirectory(t *testing.T) {
	s := newStorage(t)
	if _, err := s.path(uuid.Nil, newID(t)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the zero Organization id gave %v", err)
	}
	if err := s.Create(t.Context(), newID(t), uuid.Nil, "main"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the zero repository id gave %v", err)
	}
}

func TestADefaultBranchGitRefusesIsRefusedAndLeavesNothingBehind(t *testing.T) {
	s := newStorage(t)
	org := newID(t)
	for _, branch := range []string{"a..b", "-x", "has space", "", "ends.lock", "refs/heads/main/"} {
		repo := newID(t)
		err := s.Create(t.Context(), org, repo, branch)
		if err == nil {
			// Git accepts some of these ("refs/heads/main/" is not a branch name, and "" means its own default): the test is that nothing
			// unreadable is made.
			if ok, eerr := s.Exists(org, repo); eerr != nil || !ok {
				t.Fatalf("branch %q was accepted and left no repository: %v", branch, eerr)
			}
			continue
		}
		if !errors.Is(err, ErrBranch) {
			t.Fatalf("branch %q gave %v, want ErrBranch", branch, err)
		}
		if ok, eerr := s.Exists(org, repo); ok || eerr != nil {
			t.Fatalf("a refused branch %q left a repository (%v)", branch, eerr)
		}
	}
	entries, err := os.ReadDir(filepath.Join(s.root, ".tmp"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("a refused Create left %d entries under .tmp (%v)", len(entries), err)
	}
}

func TestARepositoryThatBorrowsObjectsIsNotServed(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	p := mustPath(t, s, org, repo)
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(p, "objects", "info", "alternates"), []byte(other+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exists(org, repo); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("a repository with alternates gave %v, want ErrUnsafe", err)
	}
}

func TestARepositoryThatIsALinkIsNotServed(t *testing.T) {
	s := newStorage(t)
	org, repo, other := newID(t), newID(t), newID(t)
	if err := s.Create(t.Context(), org, other, "main"); err != nil {
		t.Fatal(err)
	}
	target, p := mustPath(t, s, org, other), mustPath(t, s, org, repo)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exists(org, repo); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("a link in the place of a repository gave %v, want ErrUnsafe", err)
	}
}

func TestSweepErasesWhatACrashLeftBehindButKeepsWhatWasRemovedForTheRetention(t *testing.T) {
	clk := clock.NewFake(time.Now())
	s := newStorageWith(t, WithRetention(clk, DefaultRetention))
	for _, d := range []string{".removed/x", ".erasing/y-1", ".tmp/new-1", ".staging/push-1"} {
		if err := os.MkdirAll(filepath.Join(s.root, d, "sub"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Sweep(); err != nil {
		t.Fatal(err)
	}
	for d, want := range map[string]int{".removed": 1, ".erasing": 0, ".tmp": 0, ".staging": 0} {
		if entries, err := os.ReadDir(filepath.Join(s.root, d)); err != nil || len(entries) != want {
			t.Fatalf("%s holds %d entries (%v), want %d", d, len(entries), err, want)
		}
	}
}

func TestStorageNeedsAbsolutePathsAndARunner(t *testing.T) {
	gitPath := testlib.NeedTool(t, "git")
	if _, err := NewStorage(t.Context(), "relative/root", gitPath, execRunner{binary: gitPath}); err == nil {
		t.Fatal("a relative root was accepted")
	}
	if _, err := NewStorage(t.Context(), storageRoot(t), "git", execRunner{binary: gitPath}); !errors.Is(err, errBinary) {
		t.Fatalf("a binary found on the search path gave %v, want errBinary", err)
	}
	if _, err := NewStorage(t.Context(), storageRoot(t), gitPath, nil); err == nil {
		t.Fatal("no runner was accepted")
	}
}

func mustPath(t *testing.T, s *Storage, org, repo uuid.UUID) string {
	t.Helper()
	p, err := s.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAConfigurationThatIsNotByteForByteTheServersIsRefusedHoweverHarmless(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	p := mustPath(t, s, org, repo)
	canonical, err := os.ReadFile(filepath.Clean(filepath.Join(p, "config")))
	if err != nil || string(canonical) != defaultFormat.config() {
		t.Fatalf("Create wrote %q (%v), want the canonical configuration", canonical, err)
	}
	if ok, eerr := s.Exists(org, repo); eerr != nil || !ok {
		t.Fatalf("a repository as Create made it is not served: %v %v", ok, eerr)
	}
	// What Git itself writes when it makes a bare repository is not what the server serves.
	gitWrote := "[core]\n\trepositoryformatversion = 1\n\tfilemode = true\n\tbare = true\n[extensions]\n\tobjectformat = sha1\n\trefstorage = files\n"
	for name, text := range map[string]string{"what Git writes": gitWrote, "a comment": "# x\n" + defaultFormat.config(),
		"another spelling": strings.ReplaceAll(defaultFormat.config(), "\t", "    "), "an empty file": ""} {
		if err = os.WriteFile(filepath.Join(p, "config"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err = s.Exists(org, repo); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%s: %v, want ErrUnsafe", name, err)
		}
	}
	// A configuration that is a link, a directory or too large is refused without being read as one.
	if err = os.Remove(filepath.Join(p, "config")); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "config")
	if err = os.WriteFile(other, []byte(defaultFormat.config()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(other, filepath.Join(p, "config")); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Exists(org, repo); !errors.Is(err, ErrUnsafe) {
		t.Errorf("a configuration that is a link: %v, want ErrUnsafe", err)
	}
}

func TestEverythingThatWouldSendGitElsewhereIsRefused(t *testing.T) {
	for name, mutate := range map[string]func(t *testing.T, p string){
		"a .git file":   func(t *testing.T, p string) { writeFile(t, filepath.Join(p, ".git"), "gitdir: /tmp\n") },
		"a .git folder": func(t *testing.T, p string) { mkdir(t, filepath.Join(p, ".git")) },
		"commondir":     func(t *testing.T, p string) { writeFile(t, filepath.Join(p, "commondir"), "../other\n") },
		"gitdir":        func(t *testing.T, p string) { writeFile(t, filepath.Join(p, "gitdir"), "/tmp\n") },
		"config.worktree": func(t *testing.T, p string) {
			writeFile(t, filepath.Join(p, "config.worktree"), "[core]\n\thooksPath = /tmp\n")
		},
		"a worktrees folder": func(t *testing.T, p string) { mkdir(t, filepath.Join(p, "worktrees")) },
		"grafts":             func(t *testing.T, p string) { writeFile(t, filepath.Join(p, "info", "grafts"), "") },
		"http alternates": func(t *testing.T, p string) {
			writeFile(t, filepath.Join(p, "objects", "info", "http-alternates"), "http://127.0.0.1:1/\n")
		},
		"HEAD as a link": func(t *testing.T, p string) {
			remove(t, filepath.Join(p, "HEAD"))
			symlink(t, "/etc/hostname", filepath.Join(p, "HEAD"))
		},
		"HEAD that is not a branch": func(t *testing.T, p string) { writeFile(t, filepath.Join(p, "HEAD"), "ref: ../../etc/passwd\n") },
		"refs as a link": func(t *testing.T, p string) {
			remove(t, filepath.Join(p, "refs", "heads"), filepath.Join(p, "refs", "tags"), filepath.Join(p, "refs"))
			symlink(t, t.TempDir(), filepath.Join(p, "refs"))
		},
		"objects as a link": func(t *testing.T, p string) {
			remove(t, filepath.Join(p, "objects", "info"), filepath.Join(p, "objects", "pack"), filepath.Join(p, "objects"))
			symlink(t, t.TempDir(), filepath.Join(p, "objects"))
		},
		"packed-refs as a link": func(t *testing.T, p string) { symlink(t, "/etc/hostname", filepath.Join(p, "packed-refs")) },
		"info as a link": func(t *testing.T, p string) {
			remove(t, filepath.Join(p, "info"))
			symlink(t, t.TempDir(), filepath.Join(p, "info"))
		},
	} {
		s := newStorage(t)
		org, repo := newID(t), newID(t)
		if err := s.Create(t.Context(), org, repo, "main"); err != nil {
			t.Fatal(err)
		}
		p := mustPath(t, s, org, repo)
		if err := os.MkdirAll(filepath.Join(p, "info"), 0o700); err != nil {
			t.Fatal(err)
		}
		mutate(t, p)
		if _, err := s.Exists(org, repo); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%s: a repository like that gave %v, want ErrUnsafe", name, err)
		}
	}
}

func TestADirectoryAboveARepositoryThatIsALinkIsNotFollowed(t *testing.T) {
	for _, level := range []string{"repositories", "organization", "shard"} {
		s := newStorage(t)
		org, repo := newID(t), newID(t)
		if err := s.Create(t.Context(), org, repo, "main"); err != nil {
			t.Fatal(err)
		}
		p := mustPath(t, s, org, repo)
		dir := map[string]string{"repositories": filepath.Join(s.root, "repositories"), "organization": filepath.Dir(filepath.Dir(p)), "shard": filepath.Dir(p)}[level]
		moved := filepath.Join(t.TempDir(), "moved")
		if err := os.Rename(dir, moved); err != nil {
			t.Fatal(err)
		}
		symlink(t, moved, dir) // everything is still reachable through the path, and Git would read it
		if _, err := s.Exists(org, repo); !errors.Is(err, ErrUnsafe) {
			t.Errorf("a link at the %s level gave %v, want ErrUnsafe", level, err)
		}
		if _, err := s.acquire(org, repo); !errors.Is(err, ErrUnsafe) {
			t.Errorf("a lease on a repository under a link at the %s level gave %v, want ErrUnsafe", level, err)
		}
	}
}

func TestAFileWhereADirectoryBelongsIsNotAMissingRepository(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	writeFile(t, filepath.Join(s.root, "repositories", org.String()), "not a directory")
	if _, err := s.Exists(org, repo); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("a file in the place of an Organization's directory gave %v, want ErrUnsafe: it must not read as an absence", err)
	}
}

func TestAFailureToLookIsNotAnAbsence(t *testing.T) {
	for _, errno := range []error{syscall.EACCES, syscall.EIO, syscall.ELOOP, syscall.ENAMETOOLONG} {
		err := lookFailed(&fs.PathError{Op: "lstat", Path: "x", Err: errno}, "the repository")
		if err == nil || errors.Is(err, ErrNotFound) || !errors.Is(err, errno) {
			t.Errorf("%v became %v: a failure to look must fail the request, and say why", errno, err)
		}
	}
	if err := lookFailed(&fs.PathError{Op: "lstat", Path: "x", Err: syscall.ENOENT}, "the repository"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a missing path became %v", err)
	}
}

func TestAStorageRootThatIsALinkIsRefused(t *testing.T) {
	gitPath := testlib.NeedTool(t, "git")
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	symlink(t, target, link)
	if _, err := NewStorage(t.Context(), link, gitPath, execRunner{binary: gitPath}); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("a storage root that is a link gave %v, want ErrUnsafe", err)
	}
}

func TestARepositoryInTheSHA256FormatIsServedAndOneThatClaimsItWithoutTheServersConfigurationIsNot(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	makeRepository(t, s, org, repo, "sha256")
	l, err := s.acquire(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	defer l.release()
	if l.state.format.object != formatSHA256 {
		t.Fatalf("the format is %+v, want sha256", l.state.format)
	}
	appendConfig(t, mustPath(t, s, org, repo), "[extensions]\n\tcompatObjectFormat = sha1\n")
	if _, err = s.Exists(org, repo); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("a configuration with another extension gave %v, want ErrUnsafe", err)
	}
}

// makeRepository puts a repository of an object format at its place, with the server's configuration, as an import would have to.
func makeRepository(t *testing.T, s *Storage, org, repo uuid.UUID, format string) {
	t.Helper()
	p := mustPath(t, s, org, repo)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd := gitCommand{args: []string{"init", "--bare", "--quiet", "--template=", "--initial-branch=main", "--object-format=" + format, "--ref-format=files", p}}
	if err := s.run(t.Context(), cmd, nil, &stderr); err != nil {
		t.Fatalf("%v: %s", err, stderr.String())
	}
	rel, err := s.relative(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.dirs.Chmod(rel, 0o700); err != nil {
		t.Fatal(err)
	}
	f := defaultFormat
	if format == "sha256" {
		f.object = formatSHA256
	}
	if err := writeCanonicalConfig(p, f); err != nil {
		t.Fatal(err)
	}
}

// A delete ends the lease of every request that holds the repository, and returns without waiting for them: they keep their open files
// until they end. An erasing delete (an Organization being deleted) waits for them, within its drain, before it erases the files.
func TestALeaseEndsWhenItsRepositoryIsDeletedAndAnErasingDeleteWaitsForThoseThatHoldOne(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	l, err := s.acquire(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.verify(); err != nil {
		t.Fatalf("a fresh lease does not verify: %v", err)
	}
	if err = s.Delete(t.Context(), org, repo); err != nil {
		t.Fatalf("a delete waited for, or failed because of, a request that holds the repository: %v", err)
	}
	select {
	case <-l.gone():
	default:
		t.Fatal("the lease was not ended by the delete")
	}
	if err = l.verify(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a lease on a deleted repository verified: %v", err)
	}
	l.release()
	// The same ids made again are another repository: the old lease is not valid for it.
	if err = s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	if err = l.verify(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a lease from before a delete verified against the repository made after it: %v", err)
	}
	if n := len(s.leases); n != 0 {
		t.Fatalf("%d lease groups are kept after every lease was given back", n)
	}

	held, err := s.acquire(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	erased := make(chan error, 1)
	go func() { erased <- s.erase(t.Context(), org, repo) }()
	<-held.gone() // the erasure ends the lease first
	select {
	case err = <-erased:
		t.Fatalf("an erasing delete returned (%v) while a request still held the repository", err)
	default:
	}
	held.release()
	if err = <-erased; err != nil {
		t.Fatal(err)
	}
}

func TestADirectoryPutInTheRepositorysPlaceBehindTheServersBackIsNotTheRepositoryOfTheLease(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	l, err := s.acquire(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	defer l.release()
	p := mustPath(t, s, org, repo)
	if err = os.Rename(p, p+".old"); err != nil {
		t.Fatal(err)
	}
	makeRepository(t, s, org, repo, "sha1") // as canonical as the first, and another directory
	if err = l.verify(); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("a replaced directory verified: %v", err)
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// defaultFormat is the format of a repository made without asking for one.
var defaultFormat = repoFormat{object: formatSHA1, refs: refsFiles}

// keptOnly says the one entry under .removed is the directory of the repository, kept.
func keptOnly(t *testing.T, s *Storage, repo uuid.UUID) {
	t.Helper()
	kept := removedEntries(t, s)
	if len(kept) != 1 || !strings.HasPrefix(filepath.Base(kept[0]), repo.String()+"-") {
		t.Fatalf("a delete left %v under .removed, want the one directory of the deleted repository, kept", kept)
	}
}

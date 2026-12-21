package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// notRoot skips a test of a permission that root is not held to.
func notRoot(t *testing.T) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Fatal("this test needs an unprivileged user: root reads any file, so the permission cannot be refused")
	}
}

func TestAFileTheUserCannotReadRefusesTheStartInWordsAndFailsReadiness(t *testing.T) {
	notRoot(t)
	dir := t.TempDir()
	headers := filepath.Join(dir, "security-headers.json")
	if err := os.WriteFile(headers, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	web := filepath.Join(dir, "web")
	if err := os.Mkdir(web, 0o750); err != nil {
		t.Fatal(err)
	}
	files := []neededFile{{"the web headers file (-web-headers-file)", headers, useRead}, {"the built web application (-web-dir)", web, useTree}}
	if err := checkNeededFiles(files); err != nil {
		t.Fatalf("readable files: %v", err)
	}
	ready := filesReadyCheck(files)
	if err := ready.Check(context.Background()); err != nil {
		t.Fatalf("readiness with readable files: %v", err)
	}
	// What the image of the outage held: a file the build made with a mode its own user cannot read.
	if err := os.Chmod(headers, 0o000); err != nil {
		t.Fatal(err)
	}
	err := checkNeededFiles(files)
	if err == nil {
		t.Fatal("a file its user cannot read was accepted at the start")
	}
	requireRefusal(t, err, headers)
	if ready.Check(context.Background()) == nil {
		t.Error("readiness passed with a file its user cannot read")
	}
	if err = os.Chmod(headers, 0o600); err != nil {
		t.Fatal(err)
	}
	if err = ready.Check(context.Background()); err != nil {
		t.Errorf("readiness after the file was made readable: %v", err)
	}
}

// requireRefusal checks the refusal says which file, whose user, its mode and owner, and why.
func requireRefusal(t *testing.T, err error, headers string) {
	t.Helper()
	var refused *neededFileError
	if !errors.Is(err, errNeededFile) || !errors.As(err, &refused) || refused.Path != headers || refused.What != "the web headers file (-web-headers-file)" ||
		refused.UID != os.Getuid() || refused.GID != os.Getgid() || refused.Mode != 0 || refused.Owner != strconv.Itoa(os.Getuid()) || !errors.Is(err, syscall.EACCES) {
		t.Errorf("the refusal does not say which file, whose user, its mode and owner, and why: %+v", refused)
	}
}

func TestAMissingFileADirectoryForAFileAndAProgramThatCannotRunAreRefused(t *testing.T) {
	notRoot(t)
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain")
	if err := os.WriteFile(plain, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]neededFile{
		"missing":         {"a file", filepath.Join(dir, "none"), useRead},
		"directory":       {"a file", dir, useRead},
		"file as a tree":  {"a tree", plain, useTree},
		"not executable":  {"a program", plain, useProgram},
		"root not a path": {"a root", plain, useRoot},
	} {
		if err := f.check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := (neededFile{"a root", dir, useRoot}).check(); err != nil {
		t.Errorf("a directory the user may write: %v", err)
	}
}

func TestTheGitListenerCheckPassesOnlyWhileTheListenerAnswers(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	check, ok := gitListenReadyCheck(ln.Addr().String())
	if !ok {
		t.Fatal("no check for a listener with a port")
	}
	if err = check.Check(context.Background()); err != nil {
		t.Errorf("a listener that answers: %v", err)
	}
	if err = ln.Close(); err != nil {
		t.Fatal(err)
	}
	if check.Check(context.Background()) == nil {
		t.Error("the check passed with no listener")
	}
	if _, ok = gitListenReadyCheck("127.0.0.1:0"); ok {
		t.Error("a check for a port that is not known")
	}
}

// The start itself refuses, before a connection is opened, and says why: loadInputs is the first thing serve does.
func TestTheStartRefusesAnUnreadableHeadersFileBeforeAnythingIsOpened(t *testing.T) {
	notRoot(t)
	dir := t.TempDir()
	headers := filepath.Join(dir, "security-headers.json")
	if err := os.WriteFile(headers, []byte("{}"), 0o000); err != nil {
		t.Fatal(err)
	}
	var a serveArgs
	a.more.headersFile, a.more.webDir = headers, dir
	_, _, _, err := loadInputs(a, nil, nil)
	var refused *neededFileError
	if !errors.As(err, &refused) || refused.Path != headers {
		t.Errorf("the start with an unreadable headers file: %v", err)
	}
}

// rootOf is a Git storage root as the start checks it, made by the program when it is not there.
func rootOf(path string) neededFile {
	return neededFile{"the Git storage root (-git-root)", path, useRootMade}
}

func TestAMissingGitRootInAWritableDirectoryIsAcceptedAtTheStartButNotByReadinessAndNothingIsMadeByTheCheck(t *testing.T) {
	notRoot(t)
	root := filepath.Join(t.TempDir(), "root")
	// The paths of a Git role as the start builds them (the root of a fresh volume is not there yet); the other paths are left out.
	var a serveArgs
	a.more.git.listen, a.more.git.root = "127.0.0.1:0", root
	var files []neededFile
	for _, f := range a.neededFiles() {
		if f.path == root {
			files = append(files, f)
		}
	}
	if len(files) != 1 {
		t.Fatalf("the Git root is not among the needed paths: %v", files)
	}
	if err := checkNeededFiles(files); err != nil {
		t.Fatalf("a missing root below a writable directory: %v", err)
	}
	if filesReadyCheck(files).Check(context.Background()) == nil {
		t.Fatal("readiness passed with no root: it must be as strict as any other path")
	}
	if _, err := os.Lstat(root); err == nil {
		t.Fatal("the check made the root")
	}
	// What the start does next: the storage makes the root 0700; from then on the check is the strict one.
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := checkNeededFiles(files); err != nil {
		t.Fatalf("the root once made: %v", err)
	}
	if err := os.Chmod(root, 0o000); err != nil {
		t.Fatal(err)
	}
	if filesReadyCheck(files).Check(context.Background()) == nil {
		t.Error("readiness passed for a root that exists and cannot be used")
	}
}

func TestAMissingGitRootInADirectoryTheUserCannotWriteIsRefusedNamingTheDirectory(t *testing.T) {
	notRoot(t)
	parent := filepath.Join(t.TempDir(), "volume")
	if err := os.Mkdir(parent, 0o500); err != nil {
		t.Fatal(err)
	}
	err := checkNeededFiles([]neededFile{rootOf(filepath.Join(parent, "root"))})
	var refused *neededFileError
	if !errors.Is(err, errNeededFile) || !errors.As(err, &refused) || refused.Path != parent || refused.UID != os.Getuid() || refused.Mode != 0o500 ||
		refused.Owner != strconv.Itoa(os.Getuid()) || !errors.Is(err, syscall.EACCES) {
		t.Fatalf("the refusal does not name the directory, the user, its mode and owner: %v", err)
	}
	// A parent that is not there, or is a file, is refused as well.
	if checkNeededFiles([]neededFile{rootOf(filepath.Join(parent, "a", "root"))}) == nil {
		t.Error("a missing parent was accepted")
	}
	plain := filepath.Join(t.TempDir(), "plain")
	if err = os.WriteFile(plain, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if checkNeededFiles([]neededFile{rootOf(filepath.Join(plain, "root"))}) == nil {
		t.Error("a parent that is a file was accepted")
	}
}

func TestAGitRootThatIsThereButCannotBeUsedIsStillRefused(t *testing.T) {
	notRoot(t)
	dir := t.TempDir()
	plain := filepath.Join(dir, "file")
	if err := os.WriteFile(plain, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(dir, "dangling")
	if err := os.Symlink(filepath.Join(dir, "nowhere"), dangling); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"a file": plain, "mode 0000": locked, "a link that leads nowhere": dangling} {
		if err := checkNeededFiles([]neededFile{rootOf(path)}); !errors.Is(err, errNeededFile) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The storage refuses a link of any kind at its root, so the start does too: a link to a usable directory, to a locked one and to
	// nothing are all refused, in words that say the root is a link and do not name where it leads.
	good := filepath.Join(dir, "good")
	if err := os.Mkdir(good, 0o700); err != nil {
		t.Fatal(err)
	}
	hidden := filepath.Join(dir, "hidden-target")
	for name, target := range map[string]string{"a usable directory": good, "a locked directory": locked, "nowhere": hidden} {
		link := filepath.Join(dir, "link-"+strings.ReplaceAll(name, " ", "-"))
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		err := checkNeededFiles([]neededFile{rootOf(link)})
		if !errors.Is(err, errNeededFile) || !strings.Contains(err.Error(), "is a link") || !strings.Contains(err.Error(), "real directory") || strings.Contains(err.Error(), "hidden-target") {
			t.Errorf("a link to %s: %v", name, err)
		}
	}
}

func TestAGitRootInAParentTheUserCannotEnterIsRefusedNamingTheRoot(t *testing.T) {
	notRoot(t)
	parent := filepath.Join(t.TempDir(), "volume")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(parent, "root")
	if err := os.Chmod(parent, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })
	err := checkNeededFiles([]neededFile{rootOf(root)})
	var refused *neededFileError
	if !errors.Is(err, errNeededFile) || !errors.As(err, &refused) || refused.Path != root || !errors.Is(err, syscall.EACCES) {
		t.Fatalf("the refusal does not name the root and its cause (EACCES): %v", err)
	}
}

func TestEveryOtherNeededPathStaysStrictWhenMissing(t *testing.T) {
	notRoot(t)
	dir := t.TempDir()
	for name, use := range map[string]fileUse{"read": useRead, "tree": useTree, "root": useRoot, "program": useProgram, "secret": useSecret} {
		if (neededFile{"x", filepath.Join(dir, "none-"+name), use}).check() == nil {
			t.Errorf("%s: a missing path was accepted", name)
		}
	}
}

func TestTheGitRootIsTheOnlyNeededPathTheProgramMakes(t *testing.T) {
	var a serveArgs
	a.more.git.listen, a.more.git.root, a.more.store.dir = "127.0.0.1:0", "/x/root", "/x/blobs"
	for _, f := range a.neededFiles() {
		if (f.use == useRootMade) != (f.path == "/x/root") {
			t.Errorf("%s has the use %d", f.what, f.use)
		}
	}
}

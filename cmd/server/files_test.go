package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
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

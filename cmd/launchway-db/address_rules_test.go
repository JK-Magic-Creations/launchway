//go:build unix

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/dbadapter"
	"github.com/jk-magic-creations/launchway/internal/dbadapter/pgsession"
)

// The address rules (no options, only known parameters, a TLS setting for a remote host) are checked for every verb,
// not only apply: a read verb hands the address to the engine just the same.
func TestEveryVerbAppliesTheAddressRules(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)
	marker := filepath.Join(work, "engine-was-started")
	engine := filepath.Join(work, "engine")
	if err := os.WriteFile(engine, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(work, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LAUNCHWAY_OUTPUTS", filepath.Join(work, "outputs"))
	for _, addr := range map[string]string{
		"no TLS setting, remote host": "postgresql://app:long-enough-pw1@db.example/shop",
		"options":                     "postgresql://app:long-enough-pw1@127.0.0.1/shop?sslmode=disable&options=-c%20lock_timeout%3D0",
		"unknown parameter":           "postgresql://app:long-enough-pw1@127.0.0.1/shop?sslmode=disable&target_session_attrs=any&gssencmode=disable&x=1",
	} {
		for _, verb := range []string{"describe", "current", "pending", "preview", "verify", "apply"} {
			t.Setenv("DB_URL", addr)
			os.Remove(marker)
			os.Remove(filepath.Join(work, "db-result.json"))
			var out, errb bytes.Buffer
			code := run([]string{verb, "--dir", "app", "--command", engine, "--url-from", "DB_URL", "--result", "db-result.json", "--sql", "db-preview.sql"}, &out, &errb)
			r, err := dbadapter.ReadResult(filepath.Join(work, "db-result.json"))
			if err != nil {
				t.Fatalf("%s %q: no result: %v", verb, addr, err)
			}
			if code != 2 || r.OK || r.Error == nil || r.Error.Kind != dbadapter.ErrInvalidInput {
				t.Errorf("%s %q: exit %d, result %+v", verb, addr, code, r.Error)
			}
			if _, err := os.Stat(marker); err == nil {
				t.Errorf("%s %q: the engine was started", verb, addr)
			}
			if strings.Contains(out.String()+errb.String(), "long-enough-pw1") {
				t.Errorf("%s: the password reached the output", verb)
			}
		}
	}
}

// preview has nothing to write the SQL to without --sql: a wrong call, refused before anything is asked.
func TestPreviewWithoutSQLIsInvalidInput(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)
	marker := filepath.Join(work, "engine-was-started")
	engine := filepath.Join(work, "engine")
	if err := os.WriteFile(engine, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(work, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DB_URL", "postgresql://app:long-enough-pw1@127.0.0.1/shop?sslmode=disable")
	var out, errb bytes.Buffer
	code := run([]string{"preview", "--dir", "app", "--command", engine, "--url-from", "DB_URL", "--result", "db-result.json"}, &out, &errb)
	r, err := dbadapter.ReadResult(filepath.Join(work, "db-result.json"))
	if err != nil {
		t.Fatal(err)
	}
	if code != 2 || r.OK || r.Error == nil || r.Error.Kind != dbadapter.ErrInvalidInput || !strings.Contains(r.Error.Message, "--sql") {
		t.Fatalf("exit %d, %+v", code, r.Error)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the engine was started")
	}
}

// --outputs without LAUNCHWAY_OUTPUTS is refused, and nothing is started: a step that asks for outputs and has
// nowhere to put them is a mistake, not something to carry on past.
func TestOutputsWithoutTheVariableAreRefused(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)
	if err := os.Mkdir(filepath.Join(work, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LAUNCHWAY_OUTPUTS", "")
	t.Setenv("DB_URL", "postgresql://app:long-enough-pw1@127.0.0.1/shop?sslmode=disable")
	var out, errb bytes.Buffer
	code := run([]string{"current", "--dir", "app", "--command", "/bin/false", "--url-from", "DB_URL", "--result", "db-result.json", "--outputs"}, &out, &errb)
	r, err := dbadapter.ReadResult(filepath.Join(work, "db-result.json"))
	if err != nil {
		t.Fatal(err)
	}
	if code != 2 || r.Error == nil || r.Error.Kind != dbadapter.ErrInvalidInput || !strings.Contains(r.Error.Message, "LAUNCHWAY_OUTPUTS") {
		t.Fatalf("exit %d, %+v", code, r.Error)
	}
}

// The result is written before the database lock is let go: a helper killed between the two leaves a result, never
// a changed database with none. (Needs PostgreSQL.)
func TestTheResultIsWrittenBeforeTheLockIsReleased(t *testing.T) {
	w := newWorld(t, "linear")
	w.recorded("current.out", "linear-current-head.stdout")
	var resultThen, heldThen bool
	beforeRelease = func() {
		_, err := os.Stat(filepath.Join(w.work, "db-result.json"))
		resultThen = err == nil
		_, err = pgsession.Open(context.Background(), pgsession.Options{URL: w.url, LockWait: 200 * time.Millisecond, PollInterval: 50 * time.Millisecond})
		heldThen = err != nil // the lock is still held, so a second helper is turned away
	}
	defer func() { beforeRelease = func() {} }()
	if o := w.run("apply"); o.code != 0 {
		t.Fatalf("%+v", o)
	}
	if !resultThen || !heldThen {
		t.Fatalf("when the lock was let go: result written %v, lock still held %v; want both", resultThen, heldThen)
	}
	s, err := pgsession.Open(context.Background(), pgsession.Options{URL: w.url, LockWait: time.Second})
	if err != nil {
		t.Fatalf("the lock was not released afterwards: %v", err)
	}
	s.Close(context.Background())
}

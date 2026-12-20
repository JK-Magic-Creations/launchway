package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/git"
)

// The flags of mirror pushes go together, and the handler is registered only when they are given.
func TestTheFlagsOfMirrorPushesGoTogether(t *testing.T) {
	for _, c := range []struct {
		f     mirrorFlags
		fault bool
	}{
		{mirrorFlags{}, false},
		{mirrorFlags{gitProgram: "/usr/bin/git", workDir: "/var/lib/station"}, false},
		{mirrorFlags{gitProgram: "/usr/bin/git"}, true},
		{mirrorFlags{workDir: "/var/lib/station"}, true},
		{mirrorFlags{gitProgram: "git", workDir: "/var/lib/station"}, true},
		{mirrorFlags{gitProgram: "/usr/bin/git", workDir: "relative"}, true},
	} {
		if got := c.f.fault() != ""; got != c.fault {
			t.Errorf("%+v: fault %q, want fault %v", c.f, c.f.fault(), c.fault)
		}
	}
	if err := registerMirror(nil, mirrorFlags{}, nil, nil); err != nil {
		t.Errorf("no flags: %v", err)
	}
}

func TestTheAllowedHostsAreAListInLowerCase(t *testing.T) {
	if got := splitHosts(" Git.Corp.example, ,gitea.corp.example,"); len(got) != 2 || got[0] != "git.corp.example" || got[1] != "gitea.corp.example" {
		t.Errorf("hosts: %v", got)
	}
	if got := splitHosts(""); len(got) != 0 {
		t.Errorf("hosts of none: %v", got)
	}
}

// --git-ca-file makes one bundle in the state directory for both Git clients, and a file that another user can read stops the Station.
func TestAGitCAFileIsGivenToBothGitClientsAndMustBeTheOwnersAlone(t *testing.T) {
	dir := t.TempDir()
	c := common{stateDir: dir}
	var ff flightFlags
	var mf mirrorFlags
	if err := c.gitTrust("", &ff, &mf); err != nil || ff.caFile != "" || mf.caFile != "" {
		t.Fatalf("with no file: %v %q %q", err, ff.caFile, mf.caFile)
	}
	open := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(open, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	loose := os.FileMode(0o600)
	loose |= loose >> 3 // the group may read and write it too
	if err := os.Chmod(open, loose); err != nil {
		t.Fatal(err)
	}
	if err := c.gitTrust(open, &ff, &mf); !errors.Is(err, git.ErrCAFile) || ff.caFile != "" || mf.caFile != "" {
		t.Errorf("a file another user can read: %v %q", err, ff.caFile)
	}
}

package main

import "testing"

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

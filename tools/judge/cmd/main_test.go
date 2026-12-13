package main

import (
	"bytes"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/judging"
)

func TestArgumentsAreRefusedWithTheUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"a", "b"}, {"-no-such-flag", "refs/heads/main"}} {
		var out bytes.Buffer
		if status := run(t.Context(), t.Context(), args, &out, &out); status != 1 || !strings.Contains(out.String(), "judge: ") {
			t.Errorf("%q: status %d, output %q", args, status, out.String())
		}
	}
}

func TestTheFlagsReachTheJudge(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none")
	c, err := parse([]string{"-protected-changed", "-cache", "/c", "-proxy", missing, "-bwrap", "/b", "-postgres", "/p", "-cgroup", "self", "-scratch", "/s", "-trust-domain", "d", "refs/heads/main"}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	want := judging.Config{Probe: true, Cache: "/c", Bwrap: "/b", Postgres: "/p", Cgroup: "self", Scratch: "/s", TrustDomain: "d", BaseRef: "refs/heads/main",
		Dir: c.Dir, GoRoot: c.GoRoot, Archives: c.Archives}
	if !reflect.DeepEqual(c, want) || c.Dir == "" {
		t.Fatalf("%+v, want %+v", c, want)
	}
	if c, err = parse([]string{"refs/heads/main"}, &bytes.Buffer{}); err != nil || c.Scratch != "/dev/shm" {
		t.Fatalf("the scratch directory by default: %q %v", c.Scratch, err)
	}
	proxy := t.TempDir()
	if c, err = parse([]string{"-proxy", proxy, "refs/heads/main"}, &bytes.Buffer{}); err != nil || c.Proxy != proxy {
		t.Fatalf("an existing proxy directory is kept: %+v %v", c, err)
	}
	c, err = parse([]string{"-network-env", "HTTPS_PROXY=http://p:3128", "-network-env", "NO_PROXY=localhost", "refs/heads/main"}, &bytes.Buffer{})
	if err != nil || strings.Join(c.NetworkEnv, " ") != "HTTPS_PROXY=http://p:3128 NO_PROXY=localhost" {
		t.Fatalf("the network variables: %q %v", c.NetworkEnv, err)
	}
	for _, bad := range []string{"GOFLAGS=-x", "HTTPS_PROXY", "LD_PRELOAD=/x.so"} {
		if _, err = parse([]string{"-network-env", bad, "refs/heads/main"}, &bytes.Buffer{}); err == nil {
			t.Errorf("-network-env %s was accepted", bad)
		}
	}
}

// A judge started outside a repository fails closed, with the judge's own line.
func TestAJudgeOutsideARepositoryFails(t *testing.T) {
	t.Chdir(t.TempDir())
	var out bytes.Buffer
	if status := run(t.Context(), t.Context(), []string{"-cache", t.TempDir(), "refs/heads/main"}, &out, &out); status != 1 || !strings.Contains(out.String(), "judge: ") {
		t.Fatalf("status %d:\n%s", status, out.String())
	}
}

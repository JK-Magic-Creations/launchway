//go:build runtime

package kubernetes

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// A database image runs beside a step as the pod's user, which the image does not know, with a directory of its own for its data; the step
// finds it and a second service on localhost at its first try, and sees nothing of the services' variables.
func TestRealDatabaseBesideAStepInAPod(t *testing.T) {
	s := stepOf(t, "exec 3<>/dev/tcp/127.0.0.1/5432", "exec 4<>/dev/tcp/127.0.0.1/7777", "read -r answer <&4", `echo "$answer ${PGDATA:-none}"`)
	s.Image = shells["bash"]
	s.Commands = []string{"bash -c '" + strings.Join(s.Commands, "; ") + "'"}
	s.Services = []agent.Service{
		{Name: "db", Image: "docker.io/library/postgres:17", Env: []string{"POSTGRES_PASSWORD=test$(HOSTNAME)", "PGDATA=/var/lib/postgresql/data/pgdata"},
			Ready: &agent.Ready{Run: "pg_isready -h 127.0.0.1 -U postgres", Every: time.Second, Within: 2 * time.Minute}},
		{Name: "echo", Image: shells["busybox"], Command: []string{"sh", "-c", "sleep 3; exec nc -lk -p 7777 -e echo pong"}, MemoryBytes: 64 << 20,
			Ready: &agent.Ready{TCP: 7777, Every: time.Second, Within: time.Minute}},
	}
	var stdout, stderr bytes.Buffer
	out, err := realExecutor(t, time.Minute, io.Discard).Run(t.Context(), &stdout, &stderr, s)
	if err != nil || out.Exit != 0 || stdout.String() != "pong none\n" {
		t.Fatalf("%+v, %v\nstdout %q\nstderr %s", out, err, stdout.String(), stderr.String())
	}
}

// The log says what a check of a service last said, on either stream.
func TestRealCheckOfAServiceSaysWhy(t *testing.T) {
	s := stepOf(t, "echo never")
	s.Image = shells["busybox"]
	s.Services = []agent.Service{{Name: "db", Image: shells["busybox"], Command: []string{"sleep", "60"},
		Ready: &agent.Ready{Run: "echo not yet; echo still starting >&2; exit 3", Every: time.Second, Within: 3 * time.Second}}}
	_, err := realExecutor(t, time.Minute, io.Discard).Run(t.Context(), io.Discard, io.Discard, s)
	if !errors.Is(err, agent.ErrService) || !strings.Contains(err.Error(), "not yet") || !strings.Contains(err.Error(), "still starting") {
		t.Errorf("%v", err)
	}
}

// A service that ends before it is ready, and one that ran beside a step that failed, are named in the step's log with their last lines.
func TestRealServiceOfAPodIsSaidInTheLog(t *testing.T) {
	service := agent.Service{Name: "db", Image: shells["busybox"], Command: []string{"sh", "-c", "echo no space left; exit 3"}, Ready: &agent.Ready{TCP: 80, Every: time.Second, Within: time.Minute}}
	s := stepOf(t, "echo never")
	s.Image, s.Services = shells["busybox"], []agent.Service{service}
	var stdout, stderr bytes.Buffer
	_, err := realExecutor(t, time.Minute, io.Discard).Run(t.Context(), &stdout, &stderr, s)
	if !errors.Is(err, agent.ErrService) || !strings.Contains(err.Error(), "db ended before it was ready (exit 3)") || stdout.Len() != 0 || !strings.Contains(stderr.String(), "db | no space left") {
		t.Errorf("%v; stdout %q; stderr %q", err, stdout.String(), stderr.String())
	}
	service.Command, service.Ready = []string{"sh", "-c", "echo duplicate key; exec sleep 60"}, nil
	s = stepOf(t, "sleep 1", "exit 4")
	s.Image, s.Services = shells["busybox"], []agent.Service{service}
	stderr.Reset()
	out, err := realExecutor(t, time.Minute, io.Discard).Run(t.Context(), io.Discard, &stderr, s)
	if err != nil || out.Exit != 4 || !strings.Contains(stderr.String(), "service db still ran when the step failed\ndb | duplicate key\n") {
		t.Errorf("%+v, %v: %q", out, err, stderr.String())
	}
}

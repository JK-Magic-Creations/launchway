//go:build runtime

package container_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// postgres is the image the tests' own database server runs (scripts/ci/test-postgres.sh).
const postgres = "docker.io/library/postgres:17.12-alpine3.23@sha256:57a828ad76b719bbed499fc30f71754bbe37d78c8c4c990a1a2096380b8d7ca5"

// realStep is a step of alpine with the services given, whose images are pulled.
func realStep(t *testing.T, e *container.Executor, services []agent.Service, commands ...string) agent.Step {
	t.Helper()
	digest, err := e.Pull(t.Context(), alpine)
	if err != nil {
		t.Fatal(err)
	}
	image := "docker.io/library/alpine@" + digest
	for i := range services {
		if services[i].Image == "" {
			services[i].Image = image
		} else if _, err := e.Pull(t.Context(), services[i].Image); err != nil {
			t.Fatal(err)
		}
	}
	return agent.Step{Image: image, Commands: commands, Workspace: t.TempDir(), Services: services}
}

// left counts the containers the step left.
func left(t *testing.T, e *container.Executor, s agent.Step) {
	t.Helper()
	if n, err := container.CountOf(t.Context(), e, s); err != nil || n != 0 {
		t.Errorf("%d containers are left (%v)", n, err)
	}
}

// TestRealDatabaseIsReadyWhenTheStepStarts runs an ordinary database image as it comes, beside two more services, and a step that finds all
// three on localhost at its first try: with a command, a port and an address as the checks.
func TestRealDatabaseIsReadyWhenTheStepStarts(t *testing.T) {
	e := realExecutor(t, 64<<20, time.Minute)
	within := func(r agent.Ready) *agent.Ready {
		r.Every, r.Within = time.Second, time.Minute
		return &r
	}
	// The server reads the whole request before it answers: one that ends with bytes unread resets the connection, and the answer may be lost.
	const answering = `sleep 1; printf 'while IFS= read -r l && [ ${#l} -gt 1 ]; do :; done\nprintf "HTTP/1.0 200 OK\\r\\n\\r\\nok"' > /answer; exec nc -lk -p 8080 -e sh /answer`
	s := realStep(t, e, []agent.Service{
		{Name: "db", Image: postgres, Env: []string{"POSTGRES_PASSWORD=test"}, Ready: within(agent.Ready{Run: "pg_isready -h 127.0.0.1 -U postgres"})},
		{Name: "echo", Command: []string{"sh", "-c", "sleep 2; exec nc -lk -p 7777 -e echo pong"}, Ready: within(agent.Ready{TCP: 7777})},
		{Name: "web", Command: []string{"sh", "-c", answering}, Ready: within(agent.Ready{HTTP: 8080, Path: "/health"})},
	}, "nc -z 127.0.0.1 5432", "nc 127.0.0.1 7777 < /dev/null", "ls /workspace | wc -l")
	var stdout, stderr bytes.Buffer
	out, err := e.Run(t.Context(), &stdout, &stderr, s)
	if err != nil || out.Exit != 0 || stdout.String() != "pong\n0\n" {
		t.Fatalf("%+v, %v\nstdout %q\nstderr %s", out, err, stdout.String(), stderr.String())
	}
	left(t, e, s)
}

// TestRealServiceThatEndsIsSaid runs services that do not start: one that ends, one that never listens, and one whose image cannot answer
// the check, and finds the reason in the error and the output in the log.
func TestRealServiceThatEndsIsSaid(t *testing.T) {
	e := realExecutor(t, 64<<20, time.Minute)
	for name, c := range map[string]struct {
		service agent.Service
		want    string
	}{
		"ends":          {agent.Service{Command: []string{"sh", "-c", "echo no space left; exit 3"}, Ready: &agent.Ready{TCP: 80, Every: time.Second, Within: time.Minute}}, "db ended before it was ready (exit 3)"},
		"never listens": {agent.Service{Command: []string{"sh", "-c", "echo no space left; exec sleep 60"}, Ready: &agent.Ready{TCP: 80, Every: time.Second, Within: 3 * time.Second}}, "nothing listens on port 80"},
		"answers badly": {agent.Service{Command: []string{"sh", "-c", "echo no space left; exec sleep 60"}, Ready: &agent.Ready{HTTP: 80, Path: "/", Every: time.Second, Within: 2 * time.Second}}, "was not ready within 2s"},
	} {
		t.Run(name, func(t *testing.T) {
			c.service.Name = "db"
			s := realStep(t, e, []agent.Service{c.service}, "echo never")
			var stdout, stderr bytes.Buffer
			_, err := e.Run(t.Context(), &stdout, &stderr, s)
			if !errors.Is(err, agent.ErrService) || !strings.Contains(err.Error(), c.want) || stdout.Len() != 0 {
				t.Fatalf("%v, want %q; stdout %q", err, c.want, stdout.String())
			}
			if !strings.Contains(stderr.String(), "db | no space left") {
				t.Errorf("the log lacks the service's output: %q", stderr.String())
			}
			left(t, e, s)
		})
	}
}

// TestRealFailedStepSaysWhatItsServiceWrote runs a step that fails beside a service that wrote something.
func TestRealFailedStepSaysWhatItsServiceWrote(t *testing.T) {
	e := realExecutor(t, 64<<20, time.Minute)
	s := realStep(t, e, []agent.Service{{Name: "db", Command: []string{"sh", "-c", "echo duplicate key; exec sleep 60"}}}, "sleep 1", "exit 4")
	var stdout, stderr bytes.Buffer
	out, err := e.Run(t.Context(), &stdout, &stderr, s)
	if err != nil || out.Exit != 4 || !strings.Contains(stderr.String(), "service db still ran when the step failed\ndb | duplicate key\n") {
		t.Fatalf("%+v, %v: %q", out, err, stderr.String())
	}
	left(t, e, s)
}

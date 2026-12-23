//go:build runtime

package container_test

import (
	"bytes"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// stationBinary is the static build of cmd/station that the tests which run the Station's program in a container are given. `make
// test-runtime` builds it.
func stationBinary(t *testing.T) string {
	t.Helper()
	program := os.Getenv("LAUNCHWAY_TEST_STATION_BINARY")
	if program == "" {
		t.Fatal("no Station program: name a static build of cmd/station in LAUNCHWAY_TEST_STATION_BINARY (make test-runtime does)")
	}
	return program
}

// A step that shares its holder's network has no way to the metadata addresses, as root, cannot take the route away, and still resolves
// names.
func TestRealStepCannotReachTheMetadataService(t *testing.T) {
	program := stationBinary(t)
	rt, sock := runtimeSocket(t)
	image := localAlpine(t)
	script := []string{
		"id -u",
		"ip route get 169.254.169.254 >/dev/null 2>&1 && echo ROUTE || echo no-route",
		"ip route del unreachable 169.254.169.254 2>/dev/null && echo DELETED || echo cannot-delete",
		"ip -6 route get fd00:ec2::254 >/dev/null 2>&1 && echo ROUTE6 || echo no-route6",
		"wget -T 2 -qO- http://169.254.169.254/latest/meta-data/ && echo REACHED || echo nothing",
		"nslookup public.ecr.aws >/dev/null 2>&1 && echo dns || echo NO-DNS",
		"grep CapEff /proc/self/status",
	}
	const want = "0\nno-route\ncannot-delete\nno-route6\nnothing\ndns\nCapEff:\t0000000000000000\n"
	took := map[string]time.Duration{}
	for _, guarded := range []string{"", program} {
		e, err := container.New(container.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 1, MaxTimeout: time.Minute, GuardProgram: guarded, Log: slog.New(slog.DiscardHandler)})
		if err != nil {
			t.Fatal(err)
		}
		workspace := t.TempDir()
		began := time.Now()
		for range 5 {
			if _, rerr := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, agent.Step{Image: image, Commands: []string{"true"}, Workspace: workspace}); rerr != nil {
				t.Fatal(rerr)
			}
		}
		took[guarded] = time.Since(began) / 5
		if guarded == "" {
			continue
		}
		var stdout, stderr bytes.Buffer
		out, err := e.Run(t.Context(), &stdout, &stderr, agent.Step{Image: image, Commands: script, Workspace: workspace})
		if err != nil || out.Exit != 0 || stdout.String() != want {
			t.Errorf("outcome %+v, %v\nstdout %q\nstderr %q", out, err, stdout.String(), stderr.String())
		}
		// Nothing is left: neither the step nor its holder.
		if n, err := e.Sweep(t.Context(), strings.TrimSuffix(workspace, "/001")); err != nil || n != 0 {
			t.Errorf("%d containers left, %v", n, err)
		}
	}
	t.Logf("a step took %s without the holder and %s with it", took[""], took[program])
}

// The services of a guarded step are behind the holder from their first moment: one that listens only when it has no way to the metadata
// addresses is ready, and the step, on the same network, finds it on localhost and has no way either.
func TestRealServiceOfAGuardedStepCannotReachTheMetadataService(t *testing.T) {
	program := stationBinary(t)
	rt, sock := runtimeSocket(t)
	e, err := container.New(container.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 1, MaxTimeout: time.Minute, GuardProgram: program, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	s := realStep(t, e, []agent.Service{{Name: "probe", Command: []string{"sh", "-c", "ip route get 169.254.169.254 >/dev/null 2>&1 || exec nc -lk -p 7777 -e echo guarded"},
		Ready: &agent.Ready{TCP: 7777, Every: time.Second, Within: 30 * time.Second}}},
		"nc 127.0.0.1 7777 < /dev/null", "ip route get 169.254.169.254 >/dev/null 2>&1 && echo ROUTE || echo no-route")
	var stdout, stderr bytes.Buffer
	out, err := e.Run(t.Context(), &stdout, &stderr, s)
	if err != nil || out.Exit != 0 || stdout.String() != "guarded\nno-route\n" {
		t.Errorf("outcome %+v, %v\nstdout %q\nstderr %q", out, err, stdout.String(), stderr.String())
	}
	left(t, e, s)
}

// A step reads the files it is given and cannot change them, with its root filesystem read-only.
func TestRealStepReadsItsFiles(t *testing.T) {
	rt, sock := runtimeSocket(t)
	e, err := container.New(container.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 1, MaxTimeout: time.Minute, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	out, err := e.Run(t.Context(), &stdout, &stderr, agent.Step{Image: localAlpine(t), Workspace: t.TempDir(),
		Commands: []string{"cat /run/launchway/files/ECR/config.json", "echo x >/run/launchway/files/ECR/config.json 2>/dev/null && echo WROTE || echo read-only"},
		Files:    []agent.StepFiles{{Name: "ECR", Files: map[string]string{"config.json": "held\n"}}}})
	if err != nil || out.Exit != 0 || stdout.String() != "held\nread-only\n" {
		t.Errorf("outcome %+v, %v\nstdout %q\nstderr %q", out, err, stdout.String(), stderr.String())
	}
}

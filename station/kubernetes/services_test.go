package kubernetes

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	utilexec "k8s.io/client-go/util/exec"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/sandbox"
)

// The services of a step are containers of its pod, which share its network. Each has its own environment, command and size, may write to
// its own file system and nothing more than a step may, and mounts nothing.
func TestAStepsServicesAreContainersOfItsPod(t *testing.T) {
	e, _, _ := testExecutor(t, nil, newFakeHost(t), nil)
	s := stepOf(t, "true")
	s.Services = []agent.Service{
		{Name: "db", Image: "registry.example/postgres@sha256:2222", Env: []string{"PASSWORD=a$(HOME)=b"}, MemoryBytes: 1 << 30, CPUMillis: 500},
		{Name: "queue", Image: "registry.example/queue@sha256:3333", Command: []string{"serve", "$(X)"}},
	}
	all := e.podFor(s, "launchway-abc").Spec.Containers
	if len(all) != 4 || all[2].Name != "service-db" || all[3].Name != "service-queue" {
		t.Fatalf("%d containers: want the step, its helper and the two services", len(all))
	}
	db, queue := all[2], all[3]
	if len(db.Env) != 1 || db.Env[0].Name != "PASSWORD" || db.Env[0].Value != "a$$(HOME)=b" || !slices.Equal(queue.Args, []string{"serve", "$$(X)"}) {
		t.Errorf("env %v, args %v: want the text of the author, kept from the expansion of variables", db.Env, queue.Args)
	}
	if db.Command != nil || db.Args != nil || queue.Command != nil {
		t.Error("an image's own entry point was replaced")
	}
	checkConfined(t, db)
	checkConfined(t, queue)
	checkSizes(t, all)
}

// checkSizes checks the processors, the memory and the disk of the step and its two services.
func checkSizes(t *testing.T, all []corev1.Container) {
	t.Helper()
	db, queue := all[2], all[3]
	size := func(c corev1.Container) string {
		return fmt.Sprintf("%s/%s %s/%s", c.Resources.Requests.Cpu(), c.Resources.Limits.Cpu(), c.Resources.Requests.Memory(), c.Resources.Limits.Memory())
	}
	if size(db) != "500m/500m 1Gi/1Gi" || size(queue) != "100m/500m 512Mi/512Mi" || size(all[0]) != "250m/1 2Gi/2Gi" {
		t.Errorf("sizes %s, %s and %s", size(db), size(queue), size(all[0]))
	}
	if disk := func(c corev1.Container) string { return c.Resources.Limits.StorageEphemeral().String() }; disk(all[0]) != "12Gi" || disk(db) != "4Gi" || disk(queue) != "4Gi" {
		t.Errorf("the disk is %s, %s and %s: want 20Gi for all of them together", disk(all[0]), disk(db), disk(queue))
	}
}

// checkConfined checks that a service may do no more than a step may, and mounts nothing.
func checkConfined(t *testing.T, c corev1.Container) {
	t.Helper()
	sc := c.SecurityContext
	if *sc.AllowPrivilegeEscalation || !slices.Equal(sc.Capabilities.Drop, []corev1.Capability{"ALL"}) || sc.Capabilities.Add != nil || sc.Privileged != nil || sc.RunAsUser != nil {
		t.Errorf("%s: %+v", c.Name, sc)
	}
	if len(c.VolumeMounts) != 0 {
		t.Errorf("%s mounts %v", c.Name, c.VolumeMounts)
	}
}

// A step has the size it asks for; what it leaves out is the operator's, and a request is never above its limit.
func TestAStepsPodHasTheSizeItAsksFor(t *testing.T) {
	e, _, _ := testExecutor(t, nil, newFakeHost(t), nil)
	for name, c := range map[string]struct {
		size agent.Size
		want string
	}{
		"nothing":           {agent.Size{}, "250m/2 2Gi/2Gi"},
		"all":               {agent.Size{CPUMillis: 500, CPULimitMillis: 1500, MemoryBytes: 1 << 30, MemoryLimitBytes: 3 << 30}, "500m/1500m 1Gi/3Gi"},
		"promises":          {agent.Size{CPUMillis: 500, CPULimitMillis: 500, MemoryBytes: 1 << 30, MemoryLimitBytes: 1 << 30}, "500m/500m 1Gi/1Gi"},
		"only small limits": {agent.Size{CPULimitMillis: 100, MemoryLimitBytes: 1 << 29}, "100m/100m 512Mi/512Mi"},
		"only large limits": {agent.Size{CPULimitMillis: 4000, MemoryLimitBytes: 8 << 30}, "250m/4 2Gi/8Gi"},
	} {
		s := stepOf(t, "true")
		s.Size = c.size
		r := e.podFor(s, "launchway-abc").Spec.Containers[0].Resources
		if got := fmt.Sprintf("%s/%s %s/%s", r.Requests.Cpu(), r.Limits.Cpu(), r.Requests.Memory(), r.Limits.Memory()); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// A step above the operator's most makes no pod, and the operator's own size is the most when none is set.
func TestAStepAboveTheMostMakesNoPod(t *testing.T) {
	client := fakeCluster(runningStatus)
	e, _, _ := testExecutor(t, client, newFakeHost(t), nil)
	s := stepOf(t, "true")
	s.Size.MemoryBytes = 3 << 30
	if _, err := e.Run(t.Context(), io.Discard, io.Discard, s); !errors.Is(err, agent.ErrTooLarge) {
		t.Fatalf("%v: want ErrTooLarge", err)
	}
	for _, a := range client.Actions() {
		t.Errorf("the cluster was asked to %s %s", a.GetVerb(), a.GetResource().Resource)
	}
	e, _, _ = testExecutor(t, fakeCluster(runningStatus), newFakeHost(t), func(c *Config) { c.MaxMemoryBytes = 3 << 30 })
	if out, err := e.Run(t.Context(), io.Discard, io.Discard, s); err != nil || out.Exit != 0 {
		t.Errorf("%+v, %v: a step at the most did not run", out, err)
	}
}

// servicesOn is an executor whose checks of a service answer as the test says: container and command to exit status and text.
func servicesOn(t *testing.T, host *fakeHost, status func(*corev1.Pod) corev1.PodStatus, answer func(container string, command []string) (int, string)) *Executor {
	t.Helper()
	e, _, _ := testExecutor(t, fakeCluster(status), host, nil)
	inner := e.exec
	e.exec = func(ctx context.Context, pod, container string, cmd []string, stdin io.Reader, stdout, stderr io.Writer) error {
		if cmd[0] != "cat" && (cmd[0] != "sh" || cmd[2] != "pg_isready") {
			return inner(ctx, pod, container, cmd, stdin, stdout, stderr)
		}
		code, text := answer(container, cmd)
		if _, err := io.WriteString(stdout, text); err != nil {
			return err
		}
		if code != 0 {
			return utilexec.CodeExitError{Err: errors.New("exit"), Code: code}
		}
		return nil
	}
	return e
}

// The step's commands start only when its services are ready. A check with a command runs in the service, and one of a port beside it.
func TestAStepsScriptStartsWhenItsServicesAreReady(t *testing.T) {
	host := newFakeHost(t)
	checks := map[string]int{}
	host.script = func(context.Context, io.Writer, io.Writer) (int, error) {
		if checks["service-db"] != 2 || checks[helperContainer] != 1 {
			t.Errorf("the step started after the checks %v", checks)
		}
		return 0, nil
	}
	e := servicesOn(t, host, runningStatus, func(container string, _ []string) (int, string) {
		checks[container]++
		if container == helperContainer {
			return 1, "  sl  local_address rem_address   st\n   0: 0100007F:18EB 00000000:0000 0A 0\n"
		}
		return 2 - checks[container], ""
	})
	s := stepOf(t, "true")
	s.Services = []agent.Service{
		{Name: "db", Image: "x", Ready: &agent.Ready{Run: "pg_isready", Every: time.Millisecond, Within: time.Minute}},
		{Name: "queue", Image: "y", Ready: &agent.Ready{TCP: 6379, Every: time.Millisecond, Within: time.Minute}},
	}
	if out, err := e.Run(t.Context(), io.Discard, io.Discard, s); err != nil || out.Exit != 0 {
		t.Fatalf("%+v, %v", out, err)
	}
}

// A service that ended is why the step does not run, though its pod runs: with its exit status, and that it was for memory.
func TestAServiceThatEndedInThePodFailsTheStep(t *testing.T) {
	host := newFakeHost(t)
	host.script = func(context.Context, io.Writer, io.Writer) (int, error) {
		t.Error("the step ran without its service")
		return 0, nil
	}
	e := servicesOn(t, host, func(pod *corev1.Pod) corev1.PodStatus {
		st := runningStatus(pod)
		for i, c := range st.ContainerStatuses {
			if c.Name == "service-db" {
				st.ContainerStatuses[i].Ready = false
				st.ContainerStatuses[i].State = corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 137, Reason: oomReason}}
			}
		}
		return st
	}, nil)
	s := stepOf(t, "true")
	s.Services = []agent.Service{{Name: "db", Image: "x"}}
	var log bytes.Buffer
	_, err := e.Run(t.Context(), io.Discard, &log, s)
	if not := (*agent.ServiceError)(nil); !errors.As(err, &not) || not.Service != "db" || !strings.Contains(not.Why, "ended before it was ready (exit 137, out of memory") {
		t.Fatalf("%v", err)
	}
	if !strings.Contains(log.String(), "db | fake logs") {
		t.Errorf("the log lacks the service's last lines: %q", log.String())
	}
}

// A step that failed says what its services did, between it that it ran strict, and one that succeeded says neither.
func TestAFailedStepInAPodSaysWhatItsServicesDid(t *testing.T) {
	strict := sandbox.StrictNote("a Station that runs steps in Kubernetes runs them strict; one that runs them in rootless Podman or Docker lets them install")
	for code, want := range map[int]string{0: "service db is ready (it runs)\n", 1: "service db is ready (it runs)\n" + strict + "service db still ran when the step failed\ndb | fake logs\n"} {
		host := newFakeHost(t)
		host.script = func(context.Context, io.Writer, io.Writer) (int, error) { return code, nil }
		e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
		s := stepOf(t, "true")
		s.Services = []agent.Service{{Name: "db", Image: "x"}}
		var log bytes.Buffer
		if out, err := e.Run(t.Context(), io.Discard, &log, s); err != nil || out.Exit != code || log.String() != want {
			t.Errorf("exit %d: %+v, %v, %q", code, out, err, log.String())
		}
	}
}

// What is kept of a check's output is bounded, whichever way it is written, and both streams may be written at once.
func TestOnlyTheFirstBytesOfACheckAreKept(t *testing.T) {
	f := &firstBytes{left: 1000}
	var both sync.WaitGroup
	for range 2 {
		both.Go(func() {
			if n, err := io.Copy(f, strings.NewReader(strings.Repeat("x", 900))); n != 900 || err != nil {
				t.Errorf("copied %d, %v", n, err)
			}
		})
	}
	both.Wait()
	if got := f.String(); got != strings.Repeat("x", 1000) {
		t.Errorf("%d bytes kept", len(got))
	}
}

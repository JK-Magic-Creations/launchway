package kubernetes

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/jk-magic-creations/launchway-kernel/station/sandbox"
)

// The check of a pod's user map passes only where the pod's root is mapped and nothing of the pod is root on the node.
func TestTheUserMapCheckRefusesTheNodesRoot(t *testing.T) {
	for name, c := range map[string]struct {
		userMap string
		ok      bool
	}{
		"users of its own":        {"         0  1048576      65536\n", true},
		"the node's users":        {"         0          0 4294967295\n", false},
		"a later line gives root": {"0 100000 1\n1000 0 1\n", false},
		"no root in the pod":      {"1000 100000 1\n", false},
		"empty":                   {"", false},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "uid_map"), []byte(c.userMap), 0o600); err != nil {
			t.Fatal(err)
		}
		check := exec.CommandContext(t.Context(), "sh", "-c", mapCheck, "sh", "uid_map")
		check.Dir = dir
		err := check.Run()
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func added(c corev1.Container) (out []string) {
	for _, name := range c.SecurityContext.Capabilities.Add {
		out = append(out, string(name))
	}
	return out
}

// Where the cluster gives pods users of their own, a step that is not strict is root in them, after the check; a strict one is as ever.
func TestAStepThatMayInstallHasUsersOfItsOwnAndAStrictOneIsAsEver(t *testing.T) {
	const helperImage = "helper.example.com/sh:1"
	full, _, _ := testExecutor(t, fakeCluster(func(*corev1.Pod) corev1.PodStatus { return corev1.PodStatus{Phase: corev1.PodSucceeded} }), newFakeHost(t), func(c *Config) { c.HelperImage = helperImage })
	full.setUsers(verdict{})

	s := stepOf(t, "apt-get install -y make")
	pod := full.podFor(s, "launchway-a")
	if pod.Spec.HostUsers == nil || *pod.Spec.HostUsers || len(pod.Spec.InitContainers) != 1 || pod.Spec.InitContainers[0].Image != helperImage {
		t.Fatalf("the pod: %+v", pod.Spec)
	}
	step, helper := pod.Spec.Containers[0], pod.Spec.Containers[1]
	if *pod.Spec.SecurityContext.RunAsUser != 0 || *step.SecurityContext.ReadOnlyRootFilesystem || *step.SecurityContext.AllowPrivilegeEscalation ||
		!slices.Equal(added(step), sandbox.Capabilities()) || !slices.Equal(added(helper), []string{"DAC_OVERRIDE"}) || !*helper.SecurityContext.ReadOnlyRootFilesystem {
		t.Errorf("the step %+v, the helper %+v", step.SecurityContext, helper.SecurityContext)
	}
}

func TestAStrictStepsPodIsAsEverWhereOthersMayInstall(t *testing.T) {
	full, _, _ := testExecutor(t, fakeCluster(func(*corev1.Pod) corev1.PodStatus { return corev1.PodStatus{Phase: corev1.PodSucceeded} }), newFakeHost(t), nil)
	full.setUsers(verdict{})
	s := stepOf(t, "make")
	s.Strict = "the pool is set to strict steps"
	strict := full.podFor(s, "launchway-b")
	if strict.Spec.HostUsers != nil || len(strict.Spec.InitContainers) != 0 || *strict.Spec.SecurityContext.RunAsUser == 0 || len(added(strict.Spec.Containers[0])) != 0 ||
		!*strict.Spec.Containers[0].SecurityContext.ReadOnlyRootFilesystem {
		t.Errorf("the strict pod: %+v", strict.Spec)
	}
}

// runsAsAsked is the status of a pod whose users were checked and which runs.
func runsAsAsked(p *corev1.Pod) corev1.PodStatus {
	s := runningStatus(p)
	s.InitContainerStatuses = []corev1.ContainerStatus{{Name: usernsContainer, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{}}}}
	return s
}

func checkEnded(code int32) corev1.PodStatus {
	return corev1.PodStatus{Phase: corev1.PodFailed, InitContainerStatuses: []corev1.ContainerStatus{
		{Name: usernsContainer, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: code}}},
	}}
}

// atCreate is a cluster that changes every pod it is asked to make, or refuses it.
func atCreate(status func(*corev1.Pod) corev1.PodStatus, do func(*corev1.Pod) error) *fake.Clientset {
	c := fakeCluster(status)
	c.PrependReactor("create", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		if ca, ok := a.(k8stesting.CreateAction); ok {
			if p, is := ca.GetObject().(*corev1.Pod); is {
				if err := do(p); err != nil {
					return true, nil, err
				}
			}
		}
		return false, nil, nil
	})
	return c
}

func asAsked(*corev1.Pod) error { return nil }

// The pod that asks the cluster has the shape of a step's: an API server that refuses the step's capabilities refuses it too.
func TestThePodThatAsksTheClusterHasTheShapeOfAStepsPod(t *testing.T) {
	var asked *corev1.Pod
	c := atCreate(runsAsAsked, func(p *corev1.Pod) error { asked = p.DeepCopy(); return nil })
	e, _, _ := testExecutor(t, c, newFakeHost(t), func(cfg *Config) { cfg.HelperImage = "helper.example.com/sh:1" })
	if why := e.TryInstalls(t.Context()); why != "" {
		t.Fatalf("why %q", why)
	}
	step := e.podFor(stepOf(t, "true"), "launchway-a")
	if len(asked.Spec.Containers) != 2 || len(asked.Spec.Volumes) != len(step.Spec.Volumes) || *asked.Spec.HostUsers {
		t.Fatalf("asked for %+v", asked.Spec)
	}
	for i, c := range asked.Spec.Containers {
		if c.Image != "helper.example.com/sh:1" || !reflect.DeepEqual(c.SecurityContext, step.Spec.Containers[i].SecurityContext) ||
			!reflect.DeepEqual(c.VolumeMounts, step.Spec.Containers[i].VolumeMounts) {
			t.Errorf("container %s: %+v", c.Name, c)
		}
	}
}

// What the cluster cannot do leaves every step strict for good, and says why; only the check's own exit 1 is called the node's root.
func TestAClusterThatCannotLeavesStepsStrictAndSaysSo(t *testing.T) {
	refused := apierrors.NewForbidden(corev1.Resource("pods"), "p", errors.New(`violates PodSecurity "restricted:latest"`))
	for name, c := range map[string]struct {
		status func(*corev1.Pod) corev1.PodStatus
		do     func(*corev1.Pod) error
		want   string
	}{
		"admission refuses":    {runsAsAsked, func(*corev1.Pod) error { return refused }, "violates PodSecurity"},
		"the field is dropped": {runsAsAsked, func(p *corev1.Pod) error { p.Spec.HostUsers = nil; return nil }, "dropped hostUsers"},
		"the check is removed": {runsAsAsked, func(p *corev1.Pod) error { p.Spec.InitContainers = nil; return nil }, "removed or changed"},
		"the check is changed": {runsAsAsked, func(p *corev1.Pod) error { p.Spec.InitContainers[0].Command = []string{"true"}; return nil }, "removed or changed"},
		"root is the node's":   {func(*corev1.Pod) corev1.PodStatus { return checkEnded(1) }, asAsked, "root on the node"},
		"a volume cannot be mapped": {func(*corev1.Pod) corev1.PodStatus {
			return corev1.PodStatus{Phase: corev1.PodPending, ContainerStatuses: []corev1.ContainerStatus{
				{Name: stepContainer, State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CreateContainerError", Message: "idmap mounts not supported"}}},
			}}
		}, asAsked, "idmap mounts"},
	} {
		t.Run(name, func(t *testing.T) {
			e, _, _ := testExecutor(t, atCreate(c.status, c.do), newFakeHost(t), nil)
			why := e.TryInstalls(t.Context())
			installs, _ := e.users()
			if installs || !strings.Contains(why, "cannot give a pod users of its own") || !strings.Contains(why, c.want) {
				t.Fatalf("installs %v, why %q", installs, why)
			}
		})
	}
}

// A full quota, a slow image and an eviction say nothing of the cluster: it is asked again, and nothing is said of the node's root.
func TestACheckThatFindsOutNothingIsMadeAgain(t *testing.T) {
	quota := apierrors.NewForbidden(corev1.Resource("pods"), "p", errors.New("exceeded quota: steps, requested: limits.cpu=2"))
	evicted := checkEnded(137)
	evicted.Reason = "Evicted"
	slow := corev1.PodStatus{Phase: corev1.PodPending, InitContainerStatuses: []corev1.ContainerStatus{
		{Name: usernsContainer, State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff"}}},
	}}
	for name, first := range map[string]struct {
		status corev1.PodStatus
		err    error
	}{"quota": {err: quota}, "a slow image": {status: slow}, "evicted": {status: evicted}} {
		t.Run(name, func(t *testing.T) {
			var asked atomic.Int32
			c := atCreate(func(p *corev1.Pod) corev1.PodStatus {
				if asked.Load() == 1 {
					return first.status
				}
				return runsAsAsked(p)
			}, func(*corev1.Pod) error {
				if asked.Add(1) == 1 {
					return first.err
				}
				return nil
			})
			e, clk, _ := testExecutor(t, c, newFakeHost(t), nil)
			why := e.TryInstalls(t.Context())
			if !strings.Contains(why, "not known yet") || strings.Contains(why, "root on the node") {
				t.Fatalf("why %q", why)
			}
			e.askIfDue(t.Context())
			if asked.Load() != 1 {
				t.Fatal("asked again at once")
			}
			clk.Set(clk.Now().Add(probeAgain))
			e.askIfDue(t.Context())
			if installs, why := e.users(); !installs {
				t.Fatalf("why %q", why)
			}
		})
	}
}

// A cluster that can leaves the Station installing.
func TestAClusterThatCanLetsStepsInstall(t *testing.T) {
	e, _, _ := testExecutor(t, fakeCluster(runsAsAsked), newFakeHost(t), nil)
	why := e.TryInstalls(t.Context())
	if installs, _ := e.users(); why != "" || !installs {
		t.Fatalf("installs %v, why %q", installs, why)
	}
}

// A node that does not give the pod users of its own ends the pod at the check, and the step says so; nothing of it ran.
func TestAPodWhoseCheckFailedOrIsMissingDoesNotStart(t *testing.T) {
	failed := &corev1.Pod{Spec: corev1.PodSpec{NodeName: "node-1"}, Status: checkEnded(1)}
	_, err := podStarted(failed, true)
	if why := reasonOf(err); !strings.Contains(why, "nothing of the step was run") || !strings.Contains(why, "node-1") {
		t.Errorf("got %v", err)
	}
	unchecked := &corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{Name: stepContainer, Ready: true}}}}
	if ready, err := podStarted(unchecked, true); ready || err == nil {
		t.Errorf("ready %v, %v", ready, err)
	}
	evicted := &corev1.Pod{Status: checkEnded(1)}
	evicted.Status.Reason = "Evicted"
	if _, err := podStarted(evicted, true); err == nil || strings.Contains(reasonOf(err), "users of its own") {
		t.Errorf("evicted: %v", err)
	}
}

// A step's pod that the cluster changed is removed and nothing of the step is run.
func TestAStepWhosePodWasChangedIsNotRun(t *testing.T) {
	var change atomic.Bool
	host := newFakeHost(t)
	host.script = func(context.Context, io.Writer, io.Writer) (int, error) {
		t.Error("the step ran")
		return 0, nil
	}
	e, _, _ := testExecutor(t, atCreate(runsAsAsked, func(p *corev1.Pod) error {
		if change.Load() {
			p.Spec.HostUsers = nil
		}
		return nil
	}), host, nil)
	if why := e.TryInstalls(t.Context()); why != "" {
		t.Fatalf("why %q", why)
	}
	change.Store(true)
	_, err := e.Run(t.Context(), io.Discard, io.Discard, stepOf(t, "true"))
	if !strings.Contains(reasonOf(err), "nothing of the step is run") {
		t.Fatalf("got %v", err)
	}
}

// reasonOf is why a step could not start.
func reasonOf(err error) string {
	var start *StartError
	if errors.As(err, &start) {
		return start.Reason
	}
	return ""
}

// The namespace may come to refuse such pods while the Station runs: the step that meets that asks again and runs strict, and so do
// those after it.
func TestAStepRefusedSinceTheStationStartedRunsStrict(t *testing.T) {
	var restricted atomic.Bool
	var made []*corev1.Pod
	e, _, _ := testExecutor(t, atCreate(runsAsAsked, func(p *corev1.Pod) error {
		if restricted.Load() && p.Spec.HostUsers != nil {
			return apierrors.NewForbidden(corev1.Resource("pods"), p.Name, errors.New(`violates PodSecurity "restricted:latest"`))
		}
		made = append(made, p.DeepCopy())
		return nil
	}), newFakeHost(t), nil)
	if why := e.TryInstalls(t.Context()); why != "" {
		t.Fatalf("why %q", why)
	}
	restricted.Store(true)
	if _, err := e.Run(t.Context(), io.Discard, io.Discard, stepOf(t, "true")); err != nil {
		t.Fatal(err)
	}
	installs, why := e.users()
	if last := made[len(made)-1]; installs || !strings.Contains(why, "violates PodSecurity") || last.Spec.HostUsers != nil || len(last.Spec.InitContainers) != 0 {
		t.Fatalf("installs %v, why %q, the pod %+v", installs, why, last.Spec)
	}
}

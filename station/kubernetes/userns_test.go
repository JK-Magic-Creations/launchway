package kubernetes

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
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
	full.installs = true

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
	full.installs = true
	s := stepOf(t, "make")
	s.Strict = "the pool is set to strict steps"
	strict := full.podFor(s, "launchway-b")
	if strict.Spec.HostUsers != nil || len(strict.Spec.InitContainers) != 0 || *strict.Spec.SecurityContext.RunAsUser == 0 || len(added(strict.Spec.Containers[0])) != 0 ||
		!*strict.Spec.Containers[0].SecurityContext.ReadOnlyRootFilesystem {
		t.Errorf("the strict pod: %+v", strict.Spec)
	}
}

// A cluster that drops the field, or that cannot run the check, leaves every step strict, and a failed step says why.
func TestAClusterThatCannotLeavesStepsStrictAndSaysSo(t *testing.T) {
	for name, mutate := range map[string]func(*corev1.Pod){
		"the API server drops the field": func(p *corev1.Pod) { p.Spec.HostUsers = nil },
		"the check fails":                nil,
	} {
		t.Run(name, func(t *testing.T) {
			phase := corev1.PodSucceeded
			if mutate == nil {
				phase, mutate = corev1.PodFailed, func(*corev1.Pod) {}
			}
			c := fakeCluster(func(*corev1.Pod) corev1.PodStatus { return corev1.PodStatus{Phase: phase} })
			c.PrependReactor("create", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
				if ca, ok := a.(k8stesting.CreateAction); ok {
					if p, is := ca.GetObject().(*corev1.Pod); is {
						mutate(p)
					}
				}
				return false, nil, nil
			})
			e, _, _ := testExecutor(t, c, newFakeHost(t), nil)
			why := e.TryInstalls(t.Context())
			if e.installs || !strings.Contains(why, "cannot give a pod users of its own") {
				t.Fatalf("installs %v, why %q", e.installs, why)
			}
		})
	}
}

// A cluster that can leaves the Station installing.
func TestAClusterThatCanLetsStepsInstall(t *testing.T) {
	c := fakeCluster(func(*corev1.Pod) corev1.PodStatus { return corev1.PodStatus{Phase: corev1.PodSucceeded} })
	e, _, _ := testExecutor(t, c, newFakeHost(t), nil)
	if why := e.TryInstalls(t.Context()); why != "" || !e.installs {
		t.Fatalf("installs %v, why %q", e.installs, why)
	}
}

// A node that does not give the pod users of its own ends the pod at the check, and the step says so; nothing of it ran.
func TestAPodWhoseCheckFailedDoesNotStart(t *testing.T) {
	pod := &corev1.Pod{Spec: corev1.PodSpec{NodeName: "node-1"}, Status: corev1.PodStatus{Phase: corev1.PodFailed, InitContainerStatuses: []corev1.ContainerStatus{
		{State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1}}},
	}}}
	_, err := podStarted(pod)
	if err == nil || !strings.Contains(err.Error(), "nothing of the step was run") || !strings.Contains(err.Error(), "node-1") {
		t.Errorf("got %v", err)
	}
}

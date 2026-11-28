package executor

import (
	"context"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func warmStep(run, step, image string) Spec {
	return Spec{RunID: run, StepID: step, Attempt: 1, Name: step, WorkspaceID: "ws-" + run, Container: "image-1",
		Containers: []ContainerSpec{{Name: "image-1", Image: image}}}
}

// wouldBePod is the pod the executor would make for the step.
func wouldBePod(t *testing.T, k *Kubernetes, s Spec) (*corev1.Pod, Spec) {
	t.Helper()
	pod, _, err := k.preparePod(t.Context(), &s, stepPodName(s, k.owner), func(string, ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	return pod, s
}

// runUp makes every pod of the namespace that has a name starting with prefix a running one, as the cluster would.
func runUp(t *testing.T, k *Kubernetes, kind string) {
	t.Helper()
	for _, p := range podsOfKind(t, k, kind) {
		p := p
		p.Status.Phase = corev1.PodRunning
		p.Status.ContainerStatuses = nil
		for _, c := range p.Spec.Containers {
			p.Status.ContainerStatuses = append(p.Status.ContainerStatuses, corev1.ContainerStatus{Name: c.Name, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}})
		}
		if _, err := k.client.CoreV1().Pods(k.o.Namespace).UpdateStatus(t.Context(), &p, metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
}

func waitForPods(t *testing.T, k *Kubernetes, kind string, n int) []corev1.Pod {
	t.Helper()
	var got []corev1.Pod
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if got = podsOfKind(t, k, kind); len(got) == n {
			return got
		}
	}
	t.Fatalf("%d %s pods, want %d", len(got), kind, n)
	return nil
}

// The pod the step would get and the warm pod are the same spec, so the step is run in the warm pod; then the
// warm pod is the step's, and a new one is made to keep the number.
func TestAStepThatMatchesTakesAWarmPodAndItIsReplaced(t *testing.T) {
	k := newWarmKube(t, KubernetesOptions{Namespace: "steps", Warm: WarmOptions{Pods: 2}})
	s := warmStep("run_1", "build", "docker.io/library/golang:1.24")
	pod, s := wouldBePod(t, k, s)
	k.noteWarmShape(&s, pod) // a step of this kind ran
	k.tendWarmPods(t.Context())
	warm := waitForPods(t, k, labelWarm, 2)
	runUp(t, k, labelWarm)
	k.tendWarmPods(t.Context()) // sees them running

	var said []string
	sys := func(f string, a ...any) { said = append(said, f) }
	got := k.claimWarm(t.Context(), pod, s, sys)
	if got == "" {
		t.Fatalf("no warm pod was taken; pods: %d", len(warm))
	}
	claimed, err := k.client.CoreV1().Pods("steps").Get(t.Context(), got, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if claimed.Labels[labelRun] != "run_1" || claimed.Labels[labelKind] != "step" || claimed.Annotations[annoStep] != "build" || claimed.Annotations[annoReady] != "ws-run_1" {
		t.Fatalf("the claimed pod is not marked as the step's: %v %v", claimed.Labels, claimed.Annotations)
	}
	if !k.isActive(got) {
		t.Fatal("the claimed pod is not held for the step, so a clean-up could take it")
	}
	if !strings.Contains(strings.Join(said, " "), "warm pod") {
		t.Fatalf("the log does not say a warm pod was used: %v", said)
	}
	// The claimed pod is the step's alone: it is not a warm pod any more, and a second step does not get it.
	k.clearActive(got)
	other := warmStep("run_2", "build", "docker.io/library/golang:1.24")
	pod2, other := wouldBePod(t, k, other)
	second := k.claimWarm(t.Context(), pod2, other, sys)
	if second == "" || second == got {
		t.Fatalf("the second step got %q after the first got %q", second, got)
	}
	// Replacement: the pool is brought back to two pods in the background; claimed pods are not counted.
	waitForPods(t, k, labelWarm, 2)
	if third := k.claimWarm(t.Context(), pod2, other, sys); third != "" {
		t.Fatalf("a pod that was not running yet was taken: %q", third)
	}
}

// A step whose pod would differ in any way makes its own pod.
func TestAStepThatDoesNotMatchExactlyFallsBack(t *testing.T) {
	k := newWarmKube(t, KubernetesOptions{Namespace: "steps", Warm: WarmOptions{Pods: 1}})
	s := warmStep("run_1", "build", "docker.io/library/golang:1.24")
	pod, s := wouldBePod(t, k, s)
	k.noteWarmShape(&s, pod)
	k.tendWarmPods(t.Context())
	waitForPods(t, k, labelWarm, 1)
	runUp(t, k, labelWarm)
	k.tendWarmPods(t.Context())
	sys := func(string, ...any) {}

	for name, mutate := range map[string]func(*Spec){
		"another image":     func(s *Spec) { s.Containers[0].Image = "docker.io/library/golang:1.25" },
		"another memory":    func(s *Spec) { s.Containers[0].Memory = "256Mi" },
		"another cpu":       func(s *Spec) { s.Containers[0].CPU = "250m" },
		"another limit":     func(s *Spec) { s.Containers[0].MemoryLimit = "512Mi" },
		"another container": func(s *Spec) { s.Containers[0].Name = "image-2"; s.Container = "image-2" },
		"a service": func(s *Spec) {
			s.Containers = append(s.Containers, ContainerSpec{Name: "db", Image: "postgres:17", Service: true})
		},
		"a sandbox": func(s *Spec) { s.Sandbox = &Sandbox{Name: "custom"} },
	} {
		other := warmStep("run_2", "test", "docker.io/library/golang:1.24")
		other.Containers = append([]ContainerSpec(nil), other.Containers...)
		mutate(&other)
		p, other, err := func() (*corev1.Pod, Spec, error) {
			pod, _, err := k.preparePod(t.Context(), &other, "x", sys)
			return pod, other, err
		}()
		if err != nil {
			continue // a spec the executor itself refuses cannot be claimed either
		}
		if got := k.claimWarm(t.Context(), p, other, sys); got != "" {
			t.Errorf("%s: took the warm pod %s", name, got)
		}
	}
	// The same step still matches, and the warm pod was untouched by the misses.
	if got := k.claimWarm(t.Context(), pod, s, sys); got == "" {
		t.Fatal("the matching step found no warm pod after the others missed")
	}
}

// Only a pod that is running and ready is taken; one that vanished or failed is dropped, and the step makes its own.
func TestAWarmPodThatIsNotUsableIsDroppedAndTheStepMakesItsOwn(t *testing.T) {
	k := newWarmKube(t, KubernetesOptions{Namespace: "steps", Warm: WarmOptions{Pods: 1}})
	s := warmStep("run_1", "build", "img")
	pod, s := wouldBePod(t, k, s)
	k.noteWarmShape(&s, pod)
	k.tendWarmPods(t.Context())
	warm := waitForPods(t, k, labelWarm, 1)
	sys := func(string, ...any) {}
	if got := k.claimWarm(t.Context(), pod, s, sys); got != "" {
		t.Fatalf("a pod that is not running was taken: %s", got)
	}
	runUp(t, k, labelWarm)
	k.tendWarmPods(t.Context())
	// It vanished between the pool's last look and the claim.
	if err := k.client.CoreV1().Pods("steps").Delete(t.Context(), warm[0].Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := k.claimWarm(t.Context(), pod, s, sys); got != "" {
		t.Fatalf("a pod that vanished was taken: %s", got)
	}
	if k.isActive(warm[0].Name) {
		t.Fatal("a dropped pod is still held")
	}
}

// Idle pods are replaced, pods this Station no longer knows are deleted, and the pool never exceeds warm.pods.
func TestWarmPodsAreRecycledAndBounded(t *testing.T) {
	k := newWarmKube(t, KubernetesOptions{Namespace: "steps", Warm: WarmOptions{Pods: 2, PodIdle: "1m"}})
	for _, step := range []string{"a", "b", "c"} { // three kinds of step, two pods
		s := warmStep("run_1", step, "img-"+step)
		pod, s := wouldBePod(t, k, s)
		k.noteWarmShape(&s, pod)
		k.noteWarmShape(&s, pod)
	}
	k.tendWarmPods(t.Context())
	pods := waitForPods(t, k, labelWarm, 2)
	k.tendWarmPods(t.Context())
	waitForPods(t, k, labelWarm, 2)

	// A pod left by an earlier process is not in the pool: it goes.
	stray := pods[0].DeepCopy()
	stray.Name, stray.ResourceVersion = "launchway-warm-old", ""
	if _, err := k.client.CoreV1().Pods("steps").Create(t.Context(), stray, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	k.tendWarmPods(t.Context())
	for _, p := range podsOfKind(t, k, labelWarm) {
		if p.Name == "launchway-warm-old" {
			t.Fatal("a pod nobody keeps was left")
		}
	}

	// A pod that has waited too long is replaced by a new one.
	k.warm.pool.mu.Lock()
	old := ""
	for name, e := range k.warm.pool.pods {
		e.made, old = time.Now().Add(-time.Hour), name
	}
	k.warm.pool.mu.Unlock()
	k.tendWarmPods(t.Context())
	for _, p := range waitForPods(t, k, labelWarm, 2) {
		if p.Name == old && len(k.warm.pool.pods) == 0 {
			t.Fatal("an idle pod was kept")
		}
	}
}

// With warm.pods at zero nothing is kept or claimed, and a step that is too big is not kept warm.
func TestWarmPodsAreOffAtZeroAndSkipBigSteps(t *testing.T) {
	k := newWarmKube(t, KubernetesOptions{Namespace: "steps", Warm: WarmOptions{Images: true}})
	s := warmStep("run_1", "build", "img")
	pod, s := wouldBePod(t, k, s)
	k.noteWarmShape(&s, pod)
	if k.claimWarm(t.Context(), pod, s, func(string, ...any) {}) != "" {
		t.Fatal("claimed with no pool")
	}
	k = newWarmKube(t, KubernetesOptions{Namespace: "steps", Warm: WarmOptions{Pods: 1, PodMaxMemory: "1Gi"}})
	big := warmStep("run_1", "build", "img")
	big.Containers[0].Memory = "4Gi"
	pod, big = wouldBePod(t, k, big)
	k.noteWarmShape(&big, pod)
	k.tendWarmPods(t.Context())
	if n := len(podsOfKind(t, k, labelWarm)); n != 0 {
		t.Fatalf("%d warm pods for a step above warm.pod_max_memory", n)
	}
}

// A warm pod is made like the step's pod: the same security context and the same pull secrets, and no run label.
func TestAWarmPodIsMadeLikeAStepPod(t *testing.T) {
	k := newWarmKube(t, KubernetesOptions{Namespace: "steps", ImagePullSecrets: []string{"reg"}, PriorityClassName: "builds-low", Warm: WarmOptions{Pods: 1}})
	s := warmStep("run_1", "build", "img")
	pod, s := wouldBePod(t, k, s)
	k.noteWarmShape(&s, pod)
	k.tendWarmPods(t.Context())
	w := waitForPods(t, k, labelWarm, 1)[0]
	if _, has := w.Labels[labelRun]; has {
		t.Fatal("a warm pod carries a run label")
	}
	if podSignature(&w) != podSignature(pod) {
		t.Fatal("the warm pod's spec is not the step pod's")
	}
	if w.Spec.PriorityClassName != "builds-low" || len(w.Spec.ImagePullSecrets) != 1 || w.Spec.SecurityContext == nil || w.Spec.SecurityContext.RunAsNonRoot == nil {
		t.Fatalf("spec %+v", w.Spec)
	}
}

// A warm pod for a tag that is not pinned by digest is not used once it is older than warm.pod_idle; one pinned by
// digest is.
func TestAWarmPodForAMovableTagIsNotUsedWhenOld(t *testing.T) {
	k := newWarmKube(t, KubernetesOptions{Namespace: "steps", Warm: WarmOptions{Pods: 2, PodIdle: "1m"}})
	sys := func(string, ...any) {}
	for _, img := range []string{"docker.io/library/golang:1.24", "docker.io/library/golang@sha256:" + strings.Repeat("a", 64)} {
		s := warmStep("run_1", "build", img)
		pod, s := wouldBePod(t, k, s)
		k.noteWarmShape(&s, pod)
		k.tendWarmPods(t.Context())
		runUp(t, k, labelWarm)
		k.tendWarmPods(t.Context())
		k.warm.pool.mu.Lock()
		for _, e := range k.warm.pool.pods {
			e.made = time.Now().Add(-2 * time.Minute)
		}
		k.warm.pool.mu.Unlock()
		got := k.claimWarm(t.Context(), pod, s, sys)
		if digest := strings.Contains(img, "@sha256:"); (got != "") != digest {
			t.Errorf("%s: claimed %q", img, got)
		}
	}
}

// The reaper deletes warm and pull pods that nothing keeps, with or without warm settings, and leaves young ones.
func TestTheReaperDeletesLeakedWarmAndPullPods(t *testing.T) {
	for _, withWarm := range []bool{false, true} {
		k := testKube(t, KubernetesOptions{Namespace: "steps"})
		if withWarm {
			k = newWarmKube(t, KubernetesOptions{Namespace: "steps", Warm: WarmOptions{Pods: 1}})
		}
		k.client = newFakeAPI()
		mk := func(name, kind, owner string, age time.Duration) {
			p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "steps", CreationTimestamp: metav1.NewTime(time.Now().Add(-age)),
				Labels: map[string]string{labelManaged: "launchway", labelKind: kind, labelOwner: owner}},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Image: "x"}}}}
			if _, err := k.client.CoreV1().Pods("steps").Create(t.Context(), p, metav1.CreateOptions{}); err != nil {
				t.Fatal(err)
			}
		}
		mk("own-old-warm", labelWarm, k.owner, 2*time.Hour)
		mk("own-old-pull", labelPrepull, k.owner, 2*time.Hour)
		mk("own-young", labelWarm, k.owner, time.Minute)
		mk("other-young", labelPrepull, "someone", 10*time.Minute)
		mk("other-old", labelWarm, "someone", 3*time.Hour)
		if err := k.Cleanup(t.Context(), func(context.Context, []string) (map[string]RunInfo, error) { return nil, nil }); err != nil {
			t.Fatal(err)
		}
		left := map[string]bool{}
		for _, kind := range []string{labelWarm, labelPrepull} {
			for _, p := range podsOfKind(t, k, kind) {
				left[p.Name] = true
			}
		}
		if len(left) != 2 || !left["own-young"] || !left["other-young"] {
			t.Errorf("warm settings %v: left %v, want own-young and other-young", withWarm, left)
		}
	}
}

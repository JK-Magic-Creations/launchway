package executor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestWarmOptionsDefaultsAndChecks(t *testing.T) {
	p, err := WarmOptions{}.plan()
	if err != nil || p.Every != 30*time.Second || p.MaxImages != 20 || p.MaxBytes != 20<<30 || p.Pods != 0 || p.PodIdle != 30*time.Minute {
		t.Fatalf("%+v %v", p, err)
	}
	if (WarmOptions{}).On() || !(WarmOptions{Images: true}).On() || !(WarmOptions{Pods: 1}).On() {
		t.Fatal("On")
	}
	p, err = WarmOptions{Images: true, Interval: "10s", MaxImages: 3, MaxBytes: "1Gi", Pods: 2, PodMaxMemory: "512Mi", PodMaxCPU: "500m"}.plan()
	if err != nil || p.Every != 10*time.Second || p.MaxImages != 3 || p.MaxBytes != 1<<30 || p.PodMaxMemory != 512<<20 || p.PodMaxCPU != 500 {
		t.Fatalf("%+v %v", p, err)
	}
	for name, o := range map[string]WarmOptions{
		"pods":      {Pods: 51},
		"negative":  {Pods: -1},
		"images":    {MaxImages: 501},
		"interval":  {Interval: "1s"},
		"junk":      {Interval: "soon"},
		"bytes":     {MaxBytes: "lots"},
		"pod_idle":  {PodIdle: "1s"},
		"max cpu":   {PodMaxCPU: "-1"},
		"zero byte": {MaxBytes: "0"},
	} {
		if _, err := o.plan(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The set keeps at most max images and lets go of the least recently used first, never of one that is still
// wanted, and a touched image is the last to go.
func TestWarmSetKeepsToItsBoundsLeastRecentlyUsedFirst(t *testing.T) {
	s := newWarmSet(3, 0)
	clock := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	for _, ref := range []string{"a", "b", "c"} {
		if gone := s.add(ref, 0, true, nil); len(gone) != 0 {
			t.Fatalf("adding %s let go of %v", ref, gone)
		}
	}
	s.touch("a") // a is now the most recently used; b the least
	gone := s.add("d", 0, true, nil)
	if len(gone) != 1 || gone[0].ref != "b" {
		t.Fatalf("let go of %v, want b", gone)
	}
	// c is the least recently used now, but it is wanted: d and a go before it? a was touched later, so e makes
	// room by letting go of the oldest that is not protected.
	gone = s.add("e", 0, true, []string{"c"})
	if len(gone) != 1 || gone[0].ref != "a" {
		t.Fatalf("let go of %v, want a (c is protected)", refsOf(gone))
	}
	if got := strings.Join(s.refs(), ","); got != "e,d,c" {
		t.Fatalf("kept %s", got)
	}
}

func refsOf(items []*warmItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.ref)
	}
	return out
}

func TestWarmSetBoundsBytesAndLeavesProtectedImagesAlone(t *testing.T) {
	s := newWarmSet(10, 100)
	s.add("a", 60, true, nil)
	s.add("b", 30, true, nil)
	gone := s.add("c", 50, true, nil) // 140 bytes: the least recently used goes
	if len(gone) != 1 || gone[0].ref != "a" {
		t.Fatalf("let go of %v", refsOf(gone))
	}
	// Everything but the new image is protected: nothing can go, so the set stays over rather than lose what is wanted.
	gone = s.add("d", 90, true, []string{"b", "c"})
	if len(gone) != 0 {
		t.Fatalf("a protected image went: %v", refsOf(gone))
	}
}

func TestWarmSetWantedCutsTheListAtItsBound(t *testing.T) {
	s := newWarmSet(2, 0)
	s.add("a", 0, true, nil)
	keep, missing := s.wanted([]string{"a", "", "a", "b", "c"})
	if strings.Join(keep, ",") != "a,b" || strings.Join(missing, ",") != "b" {
		t.Fatalf("keep %v missing %v", keep, missing)
	}
}

// engineStub stands in for the container engine's command line.
type engineStub struct {
	mu     sync.Mutex
	have   map[string]int64 // image → size
	calls  []string
	failOn map[string]bool
}

func (e *engineStub) run(ctx context.Context, args ...string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls = append(e.calls, strings.Join(args, " "))
	ref := args[len(args)-1]
	switch {
	case args[0] == "image" && args[1] == "inspect":
		if n, ok := e.have[ref]; ok {
			return fmt.Sprint(n), nil
		}
		return "", errors.New("no such image")
	case args[0] == "pull":
		if e.failOn[ref] {
			return "", errors.New("denied")
		}
		e.have[ref] = 100
	case args[0] == "image" && args[1] == "rm":
		delete(e.have, ref)
	}
	return "", nil
}

func newTestWarmContainer(t *testing.T, o WarmOptions, have map[string]int64) (*Container, *engineStub) {
	t.Helper()
	c := &Container{Bin: "podman"}
	if err := c.ConfigureWarm(o); err != nil {
		t.Fatal(err)
	}
	st := &engineStub{have: have, failOn: map[string]bool{}}
	c.warm.run = st.run
	return c, st
}

// A container engine pulls what is missing, leaves alone what is there, skips what cannot be pulled, and removes
// only images it pulled itself when it is over its bounds.
func TestContainerWarmPullsWhatIsMissingWithinBounds(t *testing.T) {
	c, st := newTestWarmContainer(t, WarmOptions{Images: true, MaxImages: 2}, map[string]int64{"there": 10})
	st.failOn["denied"] = true
	c.Warm(t.Context(), []string{"there", "new1"})
	if st.have["new1"] == 0 || !c.warm.set.has("there") {
		t.Fatalf("engine has %v, kept %v", st.have, c.warm.set.refs())
	}
	for _, call := range st.calls {
		if strings.Contains(call, "pull") && strings.Contains(call, "there") {
			t.Fatalf("pulled an image that was there: %v", st.calls)
		}
	}
	// A third image does not fit: the least recently used goes, and "there", which this Station did not pull, stays
	// on the machine.
	c.touchWarm("new1")
	c.Warm(t.Context(), []string{"new1", "new2"})
	if _, ok := st.have["there"]; !ok {
		t.Fatal("an image that was there before was removed")
	}
	if st.have["new2"] == 0 {
		t.Fatalf("new2 was not pulled: %v", st.have)
	}
	if got := strings.Join(c.warm.set.refs(), ","); got != "new2,new1" {
		t.Fatalf("kept %s", got)
	}
	// An image that cannot be pulled is skipped, and the others are still warmed.
	c.warm.set = newWarmSet(5, 0)
	c.Warm(t.Context(), []string{"denied", "new3"})
	if c.warm.set.has("denied") || st.have["new3"] == 0 {
		t.Fatalf("kept %v, engine has %v", c.warm.set.refs(), st.have)
	}
}

func TestContainerWarmIsOffByDefaultAndStopsWithItsContext(t *testing.T) {
	c := &Container{Bin: "podman"}
	if err := c.ConfigureWarm(WarmOptions{}); err != nil || c.WarmEvery() != 0 {
		t.Fatalf("%v %v", err, c.WarmEvery())
	}
	c.Warm(t.Context(), []string{"x"}) // must not panic
	c.touchWarm("x")
	c, st := newTestWarmContainer(t, WarmOptions{Images: true}, map[string]int64{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c.Warm(ctx, []string{"x"})
	if len(st.calls) != 0 {
		t.Fatalf("a canceled round ran %v", st.calls)
	}
	if want, limit := c.WantsImageList(); !want || limit != 20 {
		t.Fatalf("%v %d", want, limit)
	}
}

func newWarmKube(t *testing.T, o KubernetesOptions) *Kubernetes {
	t.Helper()
	k := testKube(t, o)
	k.client = newFakeAPI()
	k.startWait = 10 * time.Minute
	p, err := o.Warm.plan()
	if err != nil {
		t.Fatal(err)
	}
	k.warm = newKubeWarm(p)
	return k
}

func podsOfKind(t *testing.T, k *Kubernetes, kind string) []corev1.Pod {
	t.Helper()
	list, err := k.client.CoreV1().Pods(k.o.Namespace).List(t.Context(), metav1.ListOptions{LabelSelector: labelKind + "=" + kind})
	if err != nil {
		t.Fatal(err)
	}
	return list.Items
}

// A prepull pod is made as a step's pod is, so it pulls only what a step could, and it is not mistaken for a run's.
func TestKubernetesWarmMakesPullPodsThatAreLikeStepPods(t *testing.T) {
	k := newWarmKube(t, KubernetesOptions{Namespace: "steps", ImagePullSecrets: []string{"reg"}, PriorityClassName: "builds-low",
		NodeSelector: map[string]string{"pool": "ci"}, Warm: WarmOptions{Images: true, Node: "node-1"}})
	k.Warm(t.Context(), []string{"docker.io/library/alpine:3.22"})
	pods := podsOfKind(t, k, labelPrepull)
	if len(pods) != 1 {
		t.Fatalf("%d pull pods", len(pods))
	}
	p := pods[0]
	if _, has := p.Labels[labelRun]; has {
		t.Fatal("a pull pod has a run label, so the reaper of runs would look at it")
	}
	if len(p.Spec.Containers) != 1 || p.Spec.Containers[0].Image != "docker.io/library/alpine:3.22" || p.Spec.Containers[0].ImagePullPolicy != corev1.PullIfNotPresent {
		t.Fatalf("containers %+v", p.Spec.Containers)
	}
	if len(p.Spec.ImagePullSecrets) != 1 || p.Spec.ImagePullSecrets[0].Name != "reg" || p.Spec.PriorityClassName != "builds-low" || p.Spec.NodeSelector["pool"] != "ci" {
		t.Fatalf("spec %+v", p.Spec)
	}
	if p.Spec.SecurityContext == nil || p.Spec.SecurityContext.RunAsNonRoot == nil || !*p.Spec.SecurityContext.RunAsNonRoot ||
		p.Spec.Containers[0].SecurityContext == nil || *p.Spec.Containers[0].SecurityContext.AllowPrivilegeEscalation {
		t.Fatalf("not restricted: %+v", p.Spec.SecurityContext)
	}
	if p.Spec.Affinity == nil || p.Spec.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms[0].MatchExpressions[0].Values[0] != "node-1" {
		t.Fatalf("not pinned to the node: %+v", p.Spec.Affinity)
	}
	if len(p.Spec.Volumes) != 0 || len(p.Spec.InitContainers) != 0 {
		t.Fatal("a pull pod needs no volumes")
	}
}

// No more than prepullSlots pods exist at a time; a finished pod is deleted and makes room; an image that cannot be
// pulled is forgotten and left alone for a while; an image already requested is not asked for twice.
func TestKubernetesWarmIsBoundedAndTidiesUp(t *testing.T) {
	k := newWarmKube(t, KubernetesOptions{Namespace: "steps", Warm: WarmOptions{Images: true, MaxImages: 5}})
	imgs := []string{"i1", "i2", "i3", "i4"}
	k.Warm(t.Context(), imgs)
	pods := podsOfKind(t, k, labelPrepull)
	if len(pods) != prepullSlots {
		t.Fatalf("%d pull pods, want %d", len(pods), prepullSlots)
	}
	k.Warm(t.Context(), imgs) // nothing finished: no more
	if n := len(podsOfKind(t, k, labelPrepull)); n != prepullSlots {
		t.Fatalf("%d pull pods after a second round", n)
	}
	// One succeeded, one cannot pull.
	pods[0].Status.Phase = corev1.PodSucceeded
	pods[1].Status.ContainerStatuses = []corev1.ContainerStatus{{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff"}}}}
	for i := range pods[:2] {
		if _, err := k.client.CoreV1().Pods("steps").UpdateStatus(t.Context(), &pods[i], metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	bad := pods[1].Spec.Containers[0].Image
	k.Warm(t.Context(), imgs)
	got := map[string]bool{}
	for _, p := range podsOfKind(t, k, labelPrepull) {
		got[p.Spec.Containers[0].Image] = true
	}
	if len(got) != prepullSlots || got[bad] {
		t.Fatalf("pull pods now %v; the one that could not pull (%s) must not be retried at once", got, bad)
	}
	if k.warm.set.has(bad) {
		t.Fatal("an image that could not be pulled is still counted as kept")
	}
}

func TestKubernetesWarmIsOffWithoutOptions(t *testing.T) {
	k := testKube(t, KubernetesOptions{})
	if k.WarmEvery() != 0 {
		t.Fatal("every")
	}
	if want, _ := k.WantsImageList(); want {
		t.Fatal("wants")
	}
	k.Warm(t.Context(), []string{"x"})
	k.touchWarm("x")
	k = newWarmKube(t, KubernetesOptions{Warm: WarmOptions{Pods: 1}})
	if want, _ := k.WantsImageList(); want {
		t.Fatal("a Station with only warm pods asks for no image list")
	}
	if k.WarmEvery() != 30*time.Second {
		t.Fatal("every")
	}
}

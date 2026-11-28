package executor

import "testing"

// A step on the release lane gets the urgent class when one is set, others keep the build class, and a warm pod
// for the lane is a different pod from one for builds.
func TestReleaseLanePriorityClass(t *testing.T) {
	k := newWarmKube(t, KubernetesOptions{Namespace: "steps", PriorityClassName: "builds", UrgentPriorityClassName: "releases", Warm: WarmOptions{Pods: 1}})
	build := warmStep("run_1", "build", "img")
	pod, build := wouldBePod(t, k, build)
	if pod.Spec.PriorityClassName != "builds" {
		t.Fatalf("build class %q", pod.Spec.PriorityClassName)
	}
	rel := warmStep("run_1", "ship", "img")
	rel.Urgent = true
	relPod, rel := wouldBePod(t, k, rel)
	if relPod.Spec.PriorityClassName != "releases" {
		t.Fatalf("release class %q", relPod.Spec.PriorityClassName)
	}
	if podSignature(pod) == podSignature(relPod) {
		t.Fatal("a build and a release step would share a warm pod")
	}
	k.noteWarmShape(&build, pod)
	k.tendWarmPods(t.Context())
	waitForPods(t, k, labelWarm, 1)
	runUp(t, k, labelWarm)
	k.tendWarmPods(t.Context())
	if got := k.claimWarm(t.Context(), relPod, rel, func(string, ...any) {}); got != "" {
		t.Fatalf("a release step took the build's warm pod %s", got)
	}
	noLane := testKube(t, KubernetesOptions{PriorityClassName: "builds"})
	p2, _ := noLane.podSpec("p", "r", nil)
	noLane.applyLane(p2, true)
	if p2.Spec.PriorityClassName != "builds" {
		t.Fatalf("without an urgent class the pod has %q", p2.Spec.PriorityClassName)
	}
	if err := (KubernetesOptions{UrgentPriorityClassName: "Bad_Name"}).checkPriorityClass(); err == nil {
		t.Fatal("a bad urgent class name was accepted")
	}
}

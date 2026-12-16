package kubernetes

import (
	"context"
	"slices"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// reapPod is a pod of a Station, made at created, in the phase given.
func reapPod(name, station string, created time.Time, phase corev1.PodPhase) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "launch", CreationTimestamp: metav1.NewTime(created),
			Labels: map[string]string{labelManaged: managedBy, labelStation: station}},
		Status: corev1.PodStatus{Phase: phase},
	}
}

// podNames returns the names of the pods in the namespace, sorted.
func podNames(t *testing.T, client kubernetes.Interface) []string {
	t.Helper()
	list, err := client.CoreV1().Pods("launch").List(context.Background(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range list.Items {
		out = append(out, p.Name)
	}
	slices.Sort(out)
	return out
}

func TestTheReaperRemovesStalePodsAndKeepsWhatIsRunning(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	client := fakeCluster(runningStatus,
		reapPod("old-running", "station-test", now.Add(-25*time.Hour), corev1.PodRunning),
		reapPod("finished", "station-test", now, corev1.PodFailed),
		reapPod("active", "station-test", now.Add(-25*time.Hour), corev1.PodRunning),
		reapPod("young", "station-test", now.Add(-time.Minute), corev1.PodRunning),
		reapPod("other-station", "station-other", now.Add(-25*time.Hour), corev1.PodRunning),
	)
	e, clk, _ := testExecutor(t, client, newFakeHost(t), nil)
	clk.Set(now)
	st := e.track(func() {}, "active")
	defer e.untrack(st)
	if err := e.Reap(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, want := podNames(t, client), []string{"active", "other-station", "young"}; !slices.Equal(got, want) {
		t.Errorf("pods left %v: want %v (the active step, the young pod and the other Station's pod)", got, want)
	}
}

func TestAFinishedPodStaysForKeepFailed(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	client := fakeCluster(runningStatus, reapPod("failed", "station-test", now, corev1.PodFailed))
	e, clk, _ := testExecutor(t, client, newFakeHost(t), func(c *Config) { c.KeepFailed = time.Hour })
	clk.Set(now.Add(30 * time.Minute))
	if err := e.Reap(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := podNames(t, client); !slices.Equal(got, []string{"failed"}) {
		t.Errorf("pods left %v: a failed pod stays for keep_failed", got)
	}
	clk.Advance(31 * time.Minute)
	if err := e.Reap(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := podNames(t, client); len(got) != 0 {
		t.Errorf("pods left %v: the failed pod goes once keep_failed has passed", got)
	}
}

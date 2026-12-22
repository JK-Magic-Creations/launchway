package kubernetes

import (
	"context"
	"io"
	"slices"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	k8stesting "k8s.io/client-go/testing"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// stepPod is a pod of this Station labelled as the pod of a step in the workspace.
func stepPod(name string, s agent.Step) *corev1.Pod {
	return labelledPod(name, "station-test", s, map[string]string{labelManaged: managedBy})
}

// labelledPod is a pod with the labels given, and the workspace label of the step when station is not empty.
func labelledPod(name, station string, s agent.Step, labels map[string]string) *corev1.Pod {
	if labels == nil {
		labels = map[string]string{}
	}
	labels[labelWorkspace] = workspaceHash(s.Workspace)
	if station != "" {
		labels[labelStation] = station
	}
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "launch", UID: types.UID("uid-" + name), Labels: labels}}
}

func TestCleanupRemovesTheStepsPodsByTheWorkspaceLabel(t *testing.T) {
	mine := stepOf(t, "true")
	other := stepOf(t, "true")
	client := fakeCluster(nil, stepPod("mine", mine), stepPod("other", other))
	e, _, _ := testExecutor(t, client, newFakeHost(t), nil)
	if err := e.Cleanup(context.Background(), mine); err != nil {
		t.Fatal(err)
	}
	if got := podNames(t, client); len(got) != 1 || got[0] != "other" {
		t.Errorf("pods left %v: want only the other step's pod", got)
	}
}

// TestCleanupNeverTouchesAPodOfAnotherStationOrNotManaged checks that a pod with this step's workspace label is left alone when another
// Station made it, or when Launchway does not manage it.
func TestCleanupNeverTouchesAPodOfAnotherStationOrNotManaged(t *testing.T) {
	mine := stepOf(t, "true")
	client := fakeCluster(nil,
		stepPod("mine", mine),
		labelledPod("other-station", "station-other", mine, map[string]string{labelManaged: managedBy}),
		labelledPod("not-managed", "station-test", mine, nil),
	)
	e, _, _ := testExecutor(t, client, newFakeHost(t), nil)
	if err := e.Cleanup(context.Background(), mine); err != nil {
		t.Fatal(err)
	}
	if got, want := podNames(t, client), []string{"not-managed", "other-station"}; !slices.Equal(got, want) {
		t.Errorf("pods left %v: want %v", got, want)
	}
}

// TestCleanupDoesNotDeleteAPodReplacedAfterItWasListed checks that a pod replaced under the same name between the list and the delete is
// not deleted: the delete names the UID that was listed.
func TestCleanupDoesNotDeleteAPodReplacedAfterItWasListed(t *testing.T) {
	mine := stepOf(t, "true")
	listed := stepPod("p", mine)
	replacement := labelledPod("p", "station-test", mine, map[string]string{labelManaged: managedBy})
	replacement.UID = types.UID("replacement")
	client := fakeCluster(nil, replacement)
	// The first list sees the pod as it was; later lists, the test's own, see the replacement.
	listedOnce := false
	client.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		if listedOnce {
			return false, nil, nil
		}
		listedOnce = true
		return true, &corev1.PodList{Items: []corev1.Pod{*listed}}, nil
	})
	e, _, _ := testExecutor(t, client, newFakeHost(t), nil)
	if err := e.Cleanup(context.Background(), mine); err != nil {
		t.Fatalf("a pod replaced under a listed name is not an error: %v", err)
	}
	if got := podNames(t, client); len(got) != 1 || got[0] != "p" {
		t.Errorf("pods left %v: want the replacement kept", got)
	}
}

// TestThePodsAnEarlierRunLeftAreEnded: all of this Station's, whatever their workspace, and nobody else's.
func TestThePodsAnEarlierRunLeftAreEnded(t *testing.T) {
	one, two := stepOf(t, "true"), stepOf(t, "true")
	client := fakeCluster(nil,
		stepPod("one", one), stepPod("two", two),
		labelledPod("other-station", "station-other", one, map[string]string{labelManaged: managedBy}),
		labelledPod("not-managed", "station-test", one, nil),
	)
	e, _, _ := testExecutor(t, client, newFakeHost(t), nil)
	if err := e.EndLeft(context.Background(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if got, want := podNames(t, client), []string{"not-managed", "other-station"}; !slices.Equal(got, want) {
		t.Errorf("pods left %v: want %v", got, want)
	}
}

// TestAPodThatCouldNotBeRemovedDoesNotChangeHowItsStepEnded: the commands ended with 0.
func TestAPodThatCouldNotBeRemovedDoesNotChangeHowItsStepEnded(t *testing.T) {
	client := fakeCluster(runningStatus)
	client.PrependReactor("delete", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "stuck", nil)
	})
	e, _, _ := testExecutor(t, client, newFakeHost(t), nil)
	if out, err := e.Run(context.Background(), io.Discard, io.Discard, stepOf(t, "true")); err != nil || out != (agent.Outcome{}) {
		t.Errorf("%+v, %v", out, err)
	}
}

func TestForceCleanupTolerates404And409ForAPodThatIsGoneOrGoing(t *testing.T) {
	s := stepOf(t, "true")
	client := fakeCluster(nil, stepPod("gone", s), stepPod("going", s))
	client.PrependReactor("delete", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		name := deleteName(a)
		if name == "gone" {
			return true, nil, apierrors.NewNotFound(schema.GroupResource{Resource: "pods"}, name)
		}
		return true, nil, apierrors.NewConflict(schema.GroupResource{Resource: "pods"}, name, nil)
	})
	e, _, _ := testExecutor(t, client, newFakeHost(t), nil)
	if err := e.ForceCleanup(context.Background(), s); err != nil {
		t.Errorf("a pod already gone or going is an error: %v", err)
	}
}

func TestForceCleanupReportsAnyOtherFailure(t *testing.T) {
	s := stepOf(t, "true")
	client := fakeCluster(nil, stepPod("stuck", s))
	client.PrependReactor("delete", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "stuck", nil)
	})
	e, _, _ := testExecutor(t, client, newFakeHost(t), nil)
	if err := e.ForceCleanup(context.Background(), s); err == nil {
		t.Error("a pod the Station cannot remove was reported as removed")
	}
}

// deleteName is the name of the pod a delete action names, or empty for another action.
func deleteName(a k8stesting.Action) string {
	if da, ok := a.(k8stesting.DeleteAction); ok {
		return da.GetName()
	}
	return ""
}

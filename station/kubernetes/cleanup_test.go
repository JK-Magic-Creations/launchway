package kubernetes

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stesting "k8s.io/client-go/testing"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// stepPod is a pod labelled as the pod of a step in the workspace.
func stepPod(name string, s agent.Step) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "launch",
		Labels: map[string]string{labelWorkspace: workspaceHash(s.Workspace)}}}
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

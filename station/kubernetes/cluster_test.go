package kubernetes

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stesting "k8s.io/client-go/testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

func TestANodeWithNoRoomIsACapacityWaitWhenTheStartWaitEnds(t *testing.T) {
	unschedulable := func(*corev1.Pod) corev1.PodStatus {
		return corev1.PodStatus{Phase: corev1.PodPending, Conditions: []corev1.PodCondition{{
			Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Reason: corev1.PodReasonUnschedulable, Message: "0/3 nodes are available",
		}}}
	}
	client := fakeCluster(unschedulable)
	e, clk, _ := testExecutor(t, client, newFakeHost(t), nil)
	// Each look at the pod moves the clock past the start wait, so the first look after the wait ends the wait.
	client.PrependReactor("get", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		clk.Advance(11 * time.Minute)
		return false, nil, nil
	})
	_, err := e.Run(context.Background(), io.Discard, io.Discard, stepOf(t, "true"))
	c, ok := AsCapacity(err)
	if !ok || c.Code != WaitClusterFull || !errors.Is(err, ErrCapacity) {
		t.Fatalf("err %v: want a cluster-full CapacityError", err)
	}
	if !strings.Contains(c.Reason, "0/3 nodes") {
		t.Errorf("reason %q does not say what the scheduler said", c.Reason)
	}
}

// A step that waits for a node is not running: its own timeout, shorter than the wait, does not end it as timed out, and it is the lack of
// room that is reported, when the start wait is over or sooner when the room left to it is.
func TestTheWaitForANodeIsNotTheStepsTimeAndEndsWithTheRoomLeft(t *testing.T) {
	for name, c := range map[string]struct {
		roomLeft, want time.Duration
	}{
		"the start wait":           {0, 10 * time.Minute},
		"more room than the wait":  {30 * time.Minute, 10 * time.Minute},
		"less room than the wait":  {3 * time.Minute, 3 * time.Minute},
		"no room left for waiting": {time.Nanosecond, time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			client := fakeCluster(func(*corev1.Pod) corev1.PodStatus {
				return corev1.PodStatus{Phase: corev1.PodPending, Conditions: []corev1.PodCondition{{
					Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Reason: corev1.PodReasonUnschedulable,
				}}}
			})
			e, clk, _ := testExecutor(t, client, newFakeHost(t), func(cfg *Config) { cfg.Pacer = beatsAtOnce{} })
			looks := 0
			client.PrependReactor("get", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
				looks++
				clk.Advance(time.Minute)
				return false, nil, nil
			})
			s := stepOf(t, "true")
			s.Timeout, s.RoomLeft = time.Millisecond, c.roomLeft
			out, err := e.Run(t.Context(), io.Discard, io.Discard, s)
			if got, ok := AsCapacity(err); !ok || got.Code != WaitClusterFull || out.TimedOut {
				t.Fatalf("outcome %+v (%v): want a wait for room in the cluster", out, err)
			}
			if waited := time.Duration(looks) * time.Minute; waited != c.want {
				t.Errorf("waited %v, want %v", waited, c.want)
			}
		})
	}
}

func TestAPodThatStopsAtOnceIsNotARunningStep(t *testing.T) {
	stopped := func(*corev1.Pod) corev1.PodStatus {
		return corev1.PodStatus{Phase: corev1.PodFailed}
	}
	e, _, _ := testExecutor(t, fakeCluster(stopped), newFakeHost(t), nil)
	_, err := e.Run(context.Background(), io.Discard, io.Discard, stepOf(t, "true"))
	if !errors.Is(err, ErrCannotStart) {
		t.Errorf("err %v: want ErrCannotStart", err)
	}
}

func TestTheQuotaHasNoRoomForThePodNowIsACapacityWait(t *testing.T) {
	quota := &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{Name: "steps", Namespace: "launch"},
		Status: corev1.ResourceQuotaStatus{
			Hard: corev1.ResourceList{corev1.ResourceRequestsCPU: resource.MustParse("400m")},
			Used: corev1.ResourceList{corev1.ResourceRequestsCPU: resource.MustParse("380m")},
		},
	}
	client := fakeCluster(runningStatus, quota)
	e, _, _ := testExecutor(t, client, newFakeHost(t), nil)
	_, err := e.Run(context.Background(), io.Discard, io.Discard, stepOf(t, "true"))
	c, ok := AsCapacity(err)
	if !ok || c.Code != WaitQuotaFull {
		t.Fatalf("err %v: want a quota-full CapacityError: the pod asks 300m of CPU with 20m left", err)
	}
	list, err := client.CoreV1().Pods("launch").List(context.Background(), metav1.ListOptions{})
	if err != nil || len(list.Items) != 0 {
		t.Errorf("%d pods were made against a full quota (%v): the pre-check must stop them before creation", len(list.Items), err)
	}
}

func TestAPodThatCanNeverFitTheQuotaFailsAtOnce(t *testing.T) {
	quota := &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{Name: "tiny", Namespace: "launch"},
		Status:     corev1.ResourceQuotaStatus{Hard: corev1.ResourceList{corev1.ResourceRequestsMemory: resource.MustParse("64Mi")}},
	}
	e, _, _ := testExecutor(t, fakeCluster(runningStatus, quota), newFakeHost(t), nil)
	_, err := e.Run(context.Background(), io.Discard, io.Discard, stepOf(t, "true"))
	if c, ok := AsCapacity(err); (ok && c == nil) || !errors.Is(err, ErrCannotStart) {
		t.Errorf("err %v: want a plain ErrCannotStart: no pod of this size fits the quota at all", err)
	}
}

func TestAContainerAboveTheLimitRangeMaxIsRefused(t *testing.T) {
	lr := &corev1.LimitRange{
		ObjectMeta: metav1.ObjectMeta{Name: "small", Namespace: "launch"},
		Spec: corev1.LimitRangeSpec{Limits: []corev1.LimitRangeItem{{
			Type: corev1.LimitTypeContainer,
			Max:  corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("32Mi")},
		}}},
	}
	e, _, _ := testExecutor(t, fakeCluster(runningStatus, lr), newFakeHost(t), func(c *Config) { c.Memory = "64Mi" })
	_, err := e.Run(context.Background(), io.Discard, io.Discard, stepOf(t, "true"))
	var se *StartError
	if !errors.As(err, &se) || !strings.Contains(se.Reason, "LimitRange") {
		t.Errorf("err %v: want the LimitRange named", err)
	}
}

func TestAClusterThatForbidsReadingTheLimitsIsCheckedAgainstNothing(t *testing.T) {
	client := fakeCluster(runningStatus)
	forbid := func(verb string) k8stesting.ReactionFunc {
		return func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: verb}, "", errors.New("no"))
		}
	}
	client.PrependReactor("list", "limitranges", forbid("limitranges"))
	client.PrependReactor("list", "resourcequotas", forbid("resourcequotas"))
	e, _, _ := testExecutor(t, client, newFakeHost(t), nil)
	if _, err := e.Run(context.Background(), io.Discard, io.Discard, stepOf(t, "true")); err != nil {
		t.Errorf("a forbidden list stopped the step: %v", err)
	}
}

// beatsAtOnce is a pacer whose next beat has always come, so a wait looks again at once and the test's clock alone says how long it was.
type beatsAtOnce struct{}

func (beatsAtOnce) Beat(time.Duration) wait.Beat { return beatsAtOnce{} }

func (beatsAtOnce) Ticks() <-chan time.Time {
	c := make(chan time.Time)
	close(c)
	return c
}

func (beatsAtOnce) Stop() {}

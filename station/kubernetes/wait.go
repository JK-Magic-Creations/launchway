package kubernetes

import (
	"context"
	"errors"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// Codes of the waits the executor reports; a CapacityError carries one.
const (
	WaitQuotaFull   = "quota_full"   // the namespace's ResourceQuota has no room for the pod
	WaitClusterFull = "cluster_full" // no node has room for the pod
)

// ErrCapacity marks a step that cannot start for lack of room that will probably come back: it may be tried again later.
var ErrCapacity = errors.New("kubernetes: there is no room to start the step yet")

// CapacityError is the error for a step that has to wait for room: the namespace's quota or the cluster's nodes have none for its pod.
type CapacityError struct {
	Code   string
	Reason string
	Err    error
}

// Error is the reason the step waits.
func (e *CapacityError) Error() string { return e.Reason }

// Unwrap returns the API server's error, if there is one.
func (e *CapacityError) Unwrap() error { return e.Err }

// Is says a CapacityError is an ErrCapacity, and the agent's ErrNoRoom, by which the step is tried again.
func (*CapacityError) Is(target error) bool {
	return target == ErrCapacity || target == agent.ErrNoRoom
}

// AsCapacity returns the capacity wait in err, if it is one.
func AsCapacity(err error) (*CapacityError, bool) {
	var c *CapacityError
	if errors.As(err, &c) {
		return c, true
	}
	return nil, false
}

// startPoll is how often the pod is looked at while it starts, and startWait the longest it may take.
const startPoll = time.Second

// waitRunning waits until the step's containers run, for at most the start wait. It names what the pod waits for, and returns an error at
// once for an image that cannot be pulled (ImagePullBackOff and its kin), a container that cannot be created, or a pod that stopped. A
// pod the cluster has no room for is a CapacityError when the start wait is over, or sooner when roomLeft, if not zero, is over first.
func (e *Executor) waitRunning(ctx context.Context, name string, roomLeft time.Duration, checked bool) error {
	beat := e.pacer.Beat(startPoll)
	defer beat.Stop()
	start := e.clk.Now()
	for {
		pod, err := e.client.CoreV1().Pods(e.cfg.Namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return &StartError{Reason: "looking up pod " + name, Err: err}
		}
		ready, err := podStarted(pod, checked)
		if err != nil {
			return err
		}
		if ready {
			return nil
		}
		since := e.clk.Since(start)
		noRoom := unschedulable(pod)
		if since >= e.startWait || noRoom && roomLeft > 0 && since >= roomLeft {
			if noRoom {
				return &CapacityError{Code: WaitClusterFull, Reason: "waiting for room in the cluster: no node has room for the step's pod yet (" + podProblem(pod) + ")"}
			}
			return cannotStart("the pod did not start within %s: %s", e.startWait, podProblem(pod))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-beat.Ticks():
		}
	}
}

// podStarted says whether every container of the pod runs. An error says the pod will not start: a stopped pod, an image that cannot be
// pulled, or a container that cannot be created. A service that has ended started too: that it ended is said with its last lines, by the wait
// for the services. A pod that was to check its users (checked) has not started unless the check ended well.
func podStarted(pod *corev1.Pod, checked bool) (bool, error) {
	if err := usersRefused(pod); err != nil {
		return false, err
	}
	if pod.Status.Phase == corev1.PodFailed || pod.Status.Phase == corev1.PodSucceeded {
		return false, cannotStart("the pod stopped: %s", podProblem(pod))
	}
	if err := containersRefused(pod); err != nil {
		return false, err
	}
	if pod.Status.Phase != corev1.PodRunning {
		return false, nil
	}
	for _, st := range pod.Status.ContainerStatuses {
		if !st.Ready && (!isService(st.Name) || st.State.Terminated == nil) {
			return false, nil
		}
	}
	if checked && checkExit(pod) != 0 {
		return false, cannotStart("the cluster did not run the check of the pod's users: nothing of the step is run")
	}
	return len(pod.Status.ContainerStatuses) > 0, nil
}

// containersRefused is why a container of the pod will not run: an image that cannot be pulled, one that cannot be made, or one of
// the step's that ended at once.
func containersRefused(pod *corev1.Pod) error {
	for _, st := range pod.Status.ContainerStatuses {
		w := st.State.Waiting
		if w == nil {
			if t := st.State.Terminated; t != nil && !isService(st.Name) {
				return cannotStart("the container %s (%s) stopped at once (exit %d): its image needs sh and sleep", st.Name, st.Image, t.ExitCode)
			}
			continue
		}
		switch w.Reason {
		case "ErrImagePull", "ImagePullBackOff", "InvalidImageName", "ErrImageNeverPull":
			return cannotStart("cannot pull %s: %s: %s", st.Image, w.Reason, oneLine(w.Message))
		case "CreateContainerConfigError", "CreateContainerError":
			return cannotStart("cannot start a container for %s: %s: %s", st.Image, w.Reason, oneLine(w.Message))
		}
	}
	return nil
}

// unschedulable says the scheduler has found no node with room for the pod.
func unschedulable(p *corev1.Pod) bool {
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse && c.Reason == corev1.PodReasonUnschedulable {
			return true
		}
	}
	return false
}

// podProblem says in a few words what a pod waits for.
func podProblem(p *corev1.Pod) string {
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodScheduled && c.Status != corev1.ConditionTrue && c.Message != "" {
			return "not scheduled yet: " + oneLine(c.Message)
		}
	}
	return string(p.Status.Phase)
}

// oneLine is a message on one line, cut short, for an error.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

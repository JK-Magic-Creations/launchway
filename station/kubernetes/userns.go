package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"slices"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/sandbox"
)

// A step may install packages only in a pod with users of its own (hostUsers: false), where root in the pod is nobody privileged on the
// node. The cluster is not taken at its word: an API server without the feature drops the field, and a node may ignore it. So a
// container of the helper image, which the operator chose, reads the pod's user map before any program of the step's image runs, and a
// pod where root is the node's root ends there.

const (
	// usernsContainer is the init container of a step's pod that checks who its root is on the node.
	usernsContainer = "userns-check"
	// mapCheck ends with 0 only where the pod's root is mapped and no id of the pod is id 0 of the node. $1 is the user map.
	mapCheck = `rooted=; while read -r in out n; do [ "$out" != 0 ] || exit 1; [ "$in" != 0 ] || rooted=1; done < "$1"; [ -n "$rooted" ]`
	// notGiven is why steps run strict on a Station that was not told otherwise.
	notGiven = "this Station does not give a step's pod users of its own"
	// noUsers is what every refusal of a cluster says first.
	noUsers = "the cluster cannot give a pod users of its own (hostUsers: false needs Kubernetes 1.30 or later with user namespaces, and a kernel and runtime that support them)"
)

// verdict is what one check of the cluster found. again says it found out nothing, so that it is asked again: a quota that is full, an
// image that is slow to come, a pod that was evicted.
type verdict struct {
	why   string
	again bool
}

func cannot(why string) verdict { return verdict{why: noUsers + ": " + why} }

func notKnown(why string) verdict {
	return verdict{why: "whether the cluster can give a pod users of its own is not known yet, and is asked again: " + why, again: true}
}

// TryInstalls makes one pod shaped as that of a step that may install packages, with the helper image in place of the step's, and
// waits until it runs: the same users, capabilities and volumes, so that admission and the node answer for a step's pod as they would.
// Where they do, steps that are not strict may install packages; else every step runs strict, and the answer says why, which a failed
// step is told too. Where nothing was found out, a step that comes later asks again. It is called once, before any step runs.
func (e *Executor) TryInstalls(ctx context.Context) string {
	return e.learnUsers(ctx)
}

// learnUsers asks the cluster and keeps the answer.
func (e *Executor) learnUsers(ctx context.Context) string {
	v := e.probeUsers(ctx)
	if ctx.Err() == nil {
		e.setUsers(v)
	}
	return v.why
}

// askIfDue asks again where the last check found out nothing and was a while ago. One step asks; those that come meanwhile do not wait.
func (e *Executor) askIfDue(ctx context.Context) {
	e.mu.Lock()
	due := e.askUsers && e.clk.Since(e.askedAt) >= probeAgain
	if due {
		e.askedAt = e.clk.Now()
	}
	e.mu.Unlock()
	if !due {
		return
	}
	if why := e.learnUsers(ctx); why == "" {
		e.log.Info("the cluster gives a step's pod users of its own: steps that are not strict may install packages")
	} else {
		e.log.Warn("steps run strict and cannot install packages", "why", why)
	}
}

func (e *Executor) setUsers(v verdict) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.installs, e.strictWhy, e.askUsers, e.askedAt = v.why == "", v.why, v.again, e.clk.Now()
}

// users is whether a step may be given users of its own, and why not.
func (e *Executor) users() (bool, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.installs, e.strictWhy
}

// probePod is the pod of a step that may install packages, with the helper image in both containers and the helper's small size.
func (e *Executor) probePod(name string) *corev1.Pod {
	pod := e.podFor(agent.Step{Image: e.cfg.HelperImage, Workspace: "/launchway-probe", Strict: "the check of the cluster"}, name)
	for i := range pod.Spec.Containers {
		pod.Spec.Containers[i].Resources = helperResources()
	}
	e.asInstaller(pod)
	return pod
}

func (e *Executor) probeUsers(ctx context.Context) verdict {
	name, err := newPodName()
	if err != nil {
		e.log.Warn("no name for the pod that checks the cluster's user namespaces", "error", err)
		return notKnown("no name could be made for the pod that checks it")
	}
	made, err := e.create(ctx, e.probePod(name))
	switch {
	case admissionRefused(err):
		return cannot("the namespace refuses such a pod: " + apiSaid(err))
	case err != nil:
		e.log.Warn("the pod that checks the cluster's user namespaces was not made", "error", err)
		return notKnown(apiSaid(err))
	}
	defer func() {
		if derr := e.deletePod(ctx, name, made.UID); derr != nil {
			e.log.Warn("the pod that checked the cluster's user namespaces was not removed", "pod", name, "error", derr)
		}
	}()
	if why := e.changed(made); why != "" {
		return cannot(why)
	}
	return e.awaitCheck(ctx, name)
}

// keptAsAsked refuses the pod of a step that was to have users of its own and was made otherwise.
func (e *Executor) keptAsAsked(st *stepRun, made *corev1.Pod) error {
	if !st.installer {
		return nil
	}
	if why := e.changed(made); why != "" {
		return cannotStart("%s: nothing of the step is run", why)
	}
	return nil
}

// admissionRefused says the API server will not have such a pod, a full quota apart.
func admissionRefused(err error) bool {
	return apierrors.IsForbidden(err) && !isQuotaRefusal(err) || apierrors.IsInvalid(err)
}

// apiSaid is why the cluster did not do what was asked, from the fields that say it.
func apiSaid(err error) string {
	var status *apierrors.StatusError
	if errors.As(err, &status) {
		return oneLine(status.ErrStatus.Message)
	}
	var start *StartError
	if errors.As(err, &start) {
		return oneLine(start.Reason)
	}
	return "the API server gave no answer"
}

// changed is how a pod that was made differs from the one that was asked for, in what keeps the node's root out of it; "" when not.
func (e *Executor) changed(made *corev1.Pod) string {
	if made.Spec.HostUsers == nil || *made.Spec.HostUsers {
		return "the cluster dropped hostUsers: false from the pod"
	}
	want := e.usersCheck()
	for _, c := range made.Spec.InitContainers {
		if c.Name != want.Name {
			continue
		}
		if c.Image == want.Image && slices.Equal(c.Command, want.Command) && len(c.Args) == 0 {
			return ""
		}
	}
	return "the cluster removed or changed the container that checks the pod's users"
}

// awaitCheck waits until the pod of probeUsers runs, or is known not to.
func (e *Executor) awaitCheck(ctx context.Context, name string) verdict {
	beat := e.pacer.Beat(startPoll)
	defer beat.Stop()
	start := e.clk.Now()
	for {
		pod, err := e.client.CoreV1().Pods(e.cfg.Namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			e.log.Warn("the pod that checks the cluster's user namespaces could not be read", "pod", name, "error", err)
			return notKnown(apiSaid(err))
		}
		if v, done := judge(pod); done {
			return v
		}
		if e.clk.Since(start) >= probeWait {
			return notKnown(fmt.Sprintf("the pod that checks it did not run within %s: %s", probeWait, podProblem(pod)))
		}
		select {
		case <-ctx.Done():
			return notKnown("the check was stopped")
		case <-beat.Ticks():
		}
	}
}

// judge reads the pod of the check: done is false while it has nothing to say yet.
func judge(pod *corev1.Pod) (verdict, bool) {
	for _, st := range slices.Concat(pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses) {
		if w := st.State.Waiting; w != nil && cannotBeMade(w.Reason) {
			return cannot(w.Reason + ": " + oneLine(w.Message)), true
		}
		if t := st.State.Terminated; t != nil && (t.Reason == "StartError" || t.Reason == "ContainerCannotRun") {
			return cannot(t.Reason + ": " + oneLine(t.Message)), true
		}
	}
	if pod.Status.Reason == "" && checkExit(pod) == 1 {
		return cannot("root in the pod is root on the node"), true
	}
	ready, err := podStarted(pod, true)
	switch {
	case err != nil:
		return notKnown(apiSaid(err)), true
	case ready:
		return verdict{}, true
	}
	return verdict{}, false
}

func cannotBeMade(reason string) bool {
	return reason == "CreateContainerError" || reason == "CreateContainerConfigError" || reason == "RunContainerError"
}

// noCheck is what checkExit says of a pod whose check has not ended.
const noCheck = -1

// checkExit is what the check of the pod's users ended with.
func checkExit(pod *corev1.Pod) int {
	for _, st := range pod.Status.InitContainerStatuses {
		if st.Name == usernsContainer && st.State.Terminated != nil {
			return int(st.State.Terminated.ExitCode)
		}
	}
	return noCheck
}

// usersCheck is the container that reads the user map of its pod.
func (e *Executor) usersCheck() corev1.Container {
	return corev1.Container{
		Name: usernsContainer, Image: e.cfg.HelperImage, ImagePullPolicy: corev1.PullIfNotPresent,
		Command: []string{"sh", "-c", mapCheck, "sh", "/proc/self/uid_map"}, Resources: helperResources(),
		SecurityContext: &corev1.SecurityContext{
			RunAsUser: ptr(int64(0)), RunAsNonRoot: ptr(false), AllowPrivilegeEscalation: ptr(false), ReadOnlyRootFilesystem: ptr(true),
			Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
		},
	}
}

// asInstaller makes a step's pod one in which a package manager works: users of its own, checked before anything of the step runs; the
// step's container root in them, with the few rights it needs and a file system it may write to; the helper root too, so that it reads
// what the step wrote; and the services as the user they always are.
func (e *Executor) asInstaller(pod *corev1.Pod) {
	pod.Spec.HostUsers = ptr(false)
	pod.Spec.SecurityContext.RunAsNonRoot, pod.Spec.SecurityContext.RunAsUser, pod.Spec.SecurityContext.RunAsGroup = ptr(false), ptr(int64(0)), ptr(int64(0))
	pod.Spec.InitContainers = []corev1.Container{e.usersCheck()}
	for i := range pod.Spec.Containers {
		c := &pod.Spec.Containers[i]
		sc := c.SecurityContext.DeepCopy()
		switch c.Name {
		case stepContainer:
			sc.ReadOnlyRootFilesystem = ptr(false)
			for _, name := range sandbox.Capabilities() {
				sc.Capabilities.Add = append(sc.Capabilities.Add, corev1.Capability(name))
			}
		case helperContainer:
			sc.Capabilities.Add = []corev1.Capability{"DAC_OVERRIDE"}
		default:
			sc.RunAsNonRoot, sc.RunAsUser, sc.RunAsGroup = ptr(true), ptr(int64(uid)), ptr(int64(uid))
		}
		c.SecurityContext = sc
	}
}

// usersRefused is why a pod whose check found the node's root did not start: nothing of the step ran. A pod that was evicted, or a
// check that was killed, is not said to be that.
func usersRefused(pod *corev1.Pod) error {
	if pod.Status.Reason == "" && checkExit(pod) == 1 {
		return cannotStart("the node %s did not give the step's pod users of its own, so its root would be the node's: nothing of the step was run. Keep steps to nodes that can with a node selector, or start the Station with --strict-steps", pod.Spec.NodeName)
	}
	for _, st := range pod.Status.InitContainerStatuses {
		if w := st.State.Waiting; w != nil && (w.Reason == "ErrImagePull" || w.Reason == "ImagePullBackOff" || cannotBeMade(w.Reason)) {
			return cannotStart("cannot start a container for %s: %s: %s", st.Image, w.Reason, oneLine(w.Message))
		}
	}
	return nil
}

package kubernetes

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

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

// TryInstalls makes one pod of the helper image with users of its own and reads who its root is on the node. Where that is nobody
// privileged, steps that are not strict may install packages; else every step runs strict, and the answer says why, which a failed
// step is told too. It is called once, before any step runs.
func (e *Executor) TryInstalls(ctx context.Context) string {
	why := e.probeUsers(ctx)
	if why == "" {
		e.installs = true
		return ""
	}
	e.strictWhy = why
	return why
}

// probeUsers is why the cluster cannot, or "" when it can.
func (e *Executor) probeUsers(ctx context.Context) (why string) {
	name, err := newPodName()
	if err != nil {
		return noUsers + ": " + err.Error()
	}
	check := e.usersCheck()
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: map[string]string{labelManaged: managedBy, labelStation: e.cfg.Station, labelPod: name}},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever, HostUsers: ptr(false), AutomountServiceAccountToken: ptr(false),
			NodeSelector: e.cfg.NodeSelector, PriorityClassName: e.cfg.PriorityClassName, Containers: []corev1.Container{check},
			SecurityContext: &corev1.PodSecurityContext{SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
		},
	}
	for _, s := range e.cfg.ImagePullSecrets {
		pod.Spec.ImagePullSecrets = append(pod.Spec.ImagePullSecrets, corev1.LocalObjectReference{Name: s})
	}
	made, err := e.create(ctx, pod)
	if err != nil {
		return noUsers + ": " + oneLine(err.Error())
	}
	defer func() {
		if derr := e.deletePod(ctx, name, made.UID); derr != nil {
			e.log.Warn("the pod that checked the cluster's user namespaces was not removed", "pod", name, "error", derr)
		}
	}()
	if made.Spec.HostUsers == nil || *made.Spec.HostUsers {
		return noUsers + ": the API server drops the field"
	}
	return e.awaitCheck(ctx, name)
}

// awaitCheck waits for the pod of probeUsers to end.
func (e *Executor) awaitCheck(ctx context.Context, name string) string {
	beat := e.pacer.Beat(startPoll)
	defer beat.Stop()
	start := e.clk.Now()
	for {
		pod, err := e.client.CoreV1().Pods(e.cfg.Namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return noUsers + ": " + oneLine(err.Error())
		}
		switch {
		case pod.Status.Phase == corev1.PodSucceeded:
			return ""
		case pod.Status.Phase == corev1.PodFailed:
			return noUsers + ": root in the pod is root on the node"
		case e.clk.Since(start) >= probeWait:
			return fmt.Sprintf("%s: the pod that checks it did not end within %s: %s", noUsers, probeWait, podProblem(pod))
		}
		select {
		case <-ctx.Done():
			return noUsers + ": the check was stopped"
		case <-beat.Ticks():
		}
	}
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

// usersRefused is why a pod whose check did not pass did not start: nothing of the step ran.
func usersRefused(pod *corev1.Pod) error {
	for _, st := range pod.Status.InitContainerStatuses {
		if t := st.State.Terminated; t != nil && t.ExitCode != 0 {
			return cannotStart("the node %s did not give the step's pod users of its own, so its root would be the node's: nothing of the step was run. Keep steps to nodes that can with a node selector, or start the Station with --strict-steps", pod.Spec.NodeName)
		}
		if w := st.State.Waiting; w != nil && (w.Reason == "ErrImagePull" || w.Reason == "ImagePullBackOff" || w.Reason == "CreateContainerError" || w.Reason == "CreateContainerConfigError") {
			return cannotStart("cannot start a container for %s: %s: %s", st.Image, w.Reason, oneLine(w.Message))
		}
	}
	return nil
}

package kubernetes

import (
	"context"
	"fmt"
	"io"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// oomReason is the reason the kubelet records for a container the kernel killed for memory.
const oomReason = "OOMKilled"

// memoryNote says in plain words that a step was killed for memory, and what its limit was when the container has one.
func memoryNote(spec *corev1.Container) string {
	if spec != nil {
		if q, ok := spec.Resources.Limits[corev1.ResourceMemory]; ok {
			return fmt.Sprintf("the step was killed because it used more memory than its limit (%s), which /tmp counts against: give it more with resources: { memory: .. }, up to the Station's --step-memory-max-mib, or raise the Station's --step-memory-mib (chart value executor.kubernetes.stepMemoryMiB), or reduce parallelism", q.String())
		}
	}
	return "the step was killed because it used more memory than its container may use: raise the Station's --step-memory-mib (chart value executor.kubernetes.stepMemoryMiB), which /tmp counts against, or reduce parallelism"
}

// killedForMemory says whether the kernel killed the step for memory, read from the step's container in its pod, which is still there.
// Only the reason the container recorded counts: exit status 137 alone is a kill of unknown cause, reported as a killed step and not as
// out of memory. The note is "" when the kill was not for memory, or when the pod cannot be read.
func (e *Executor) killedForMemory(ctx context.Context, name string) (bool, string) {
	pod, err := e.client.CoreV1().Pods(e.cfg.Namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		e.log.Warn("reading a step's pod", "pod", name, "error", err)
		return false, ""
	}
	var st *corev1.ContainerStatus
	for i := range pod.Status.ContainerStatuses {
		if pod.Status.ContainerStatuses[i].Name == stepContainer {
			st = &pod.Status.ContainerStatuses[i]
		}
	}
	if st == nil || st.State.Terminated == nil || st.State.Terminated.Reason != oomReason {
		return false, ""
	}
	var spec *corev1.Container
	for i := range pod.Spec.Containers {
		if pod.Spec.Containers[i].Name == stepContainer {
			spec = &pod.Spec.Containers[i]
		}
	}
	return true, memoryNote(spec)
}

// say writes a line of a step's note to its stderr, and logs a write that fails.
func (e *Executor) say(w io.Writer, line string) {
	if _, err := fmt.Fprintln(w, line); err != nil {
		e.log.Warn("writing a step's note", "error", err)
	}
}

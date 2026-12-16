package kubernetes

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// memoryKillNote says in plain words that a step was killed for using more memory than its limit; "" when nothing points that way. A
// step runs beside the container's main process, so often only exit status 137 tells, and then the limit is what makes memory the likely
// reason. The reason the kubelet recorded, OOMKilled, is the certain one.
func memoryKillNote(st *corev1.ContainerStatus, spec *corev1.Container, code int) string {
	oom := false
	if st != nil {
		if t := st.State.Terminated; t != nil && t.Reason == "OOMKilled" {
			oom = true
		}
		if t := st.LastTerminationState.Terminated; t != nil && t.Reason == "OOMKilled" {
			oom = true
		}
	}
	limit := ""
	if spec != nil {
		if q, ok := spec.Resources.Limits[corev1.ResourceMemory]; ok {
			limit = q.String()
		}
	}
	switch {
	case oom && limit != "":
		return fmt.Sprintf("the step was killed because it used more memory than its limit (%s): raise the Station's memory setting or reduce parallelism", limit)
	case oom:
		return "the step was killed because it used more memory than its container may use: raise the Station's memory setting or reduce parallelism"
	case code == oomStatus && limit != "":
		return fmt.Sprintf("the step was killed (exit code 137), most likely because it used more memory than its limit (%s): raise the Station's memory setting or reduce parallelism", limit)
	}
	return ""
}

// explainKill reads the step's container in its pod, which is still there, and says why the step was killed, if the pod says so.
func (e *Executor) explainKill(ctx context.Context, name string, code int) string {
	if code != oomStatus {
		return ""
	}
	pod, err := e.client.CoreV1().Pods(e.cfg.Namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return ""
	}
	var st *corev1.ContainerStatus
	for i := range pod.Status.ContainerStatuses {
		if pod.Status.ContainerStatuses[i].Name == stepContainer {
			st = &pod.Status.ContainerStatuses[i]
		}
	}
	var spec *corev1.Container
	for i := range pod.Spec.Containers {
		if pod.Spec.Containers[i].Name == stepContainer {
			spec = &pod.Spec.Containers[i]
		}
	}
	return memoryKillNote(st, spec, code)
}

package executor

import (
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

// PriorityClassName is copied into the spec of every step pod, so that under memory pressure the node
// evicts builds before services: give it a PriorityClass with a low value. Empty: the pod has none and
// nothing changes. checkPriorityClass refuses a name Kubernetes would not accept (a DNS subdomain).
func (o KubernetesOptions) checkPriorityClass() error {
	for key, name := range map[string]string{"priority_class_name": o.PriorityClassName, "urgent_priority_class_name": o.UrgentPriorityClassName} {
		if name == "" {
			continue
		}
		if errs := validation.IsDNS1123Subdomain(name); len(errs) > 0 {
			return fmt.Errorf("kubernetes: %s %q is not a name Kubernetes accepts (a DNS subdomain: lower-case letters, digits, '-' and '.'): %s",
				key, name, strings.Join(errs, "; "))
		}
	}
	return nil
}

// applyLane gives the pod of a step on the release lane its urgent priority class, when one is set.
func (k *Kubernetes) applyLane(pod *corev1.Pod, urgent bool) {
	if urgent && k.o.UrgentPriorityClassName != "" {
		pod.Spec.PriorityClassName = k.o.UrgentPriorityClassName
	}
}

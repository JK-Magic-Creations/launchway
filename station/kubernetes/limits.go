package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Before a step's pod is made, what its containers ask for is checked against the namespace's LimitRanges and ResourceQuotas, so that a pod
// that can never be admitted fails at once with the limit it broke, and a pod that is not admitted yet is a wait for room. A namespace that
// does not let the Station read its LimitRanges or ResourceQuotas is checked against nothing; the API server still has the last word.

// podAsk is what one container asks of the cluster.
type podAsk struct {
	name string
	res  corev1.ResourceRequirements
}

// checkLimits fails a pod that asks for more than the namespace's LimitRanges or ResourceQuotas allow, and waits for a pod that the quotas
// have no room for yet (see checkQuotas).
func (e *Executor) checkLimits(ctx context.Context, pod *corev1.Pod) error {
	ns := e.cfg.Namespace
	var asks []podAsk
	for _, c := range pod.Spec.Containers {
		asks = append(asks, podAsk{name: c.Name, res: c.Resources})
	}
	lrs, err := e.client.CoreV1().LimitRanges(ns).List(ctx, metav1.ListOptions{})
	switch {
	case err == nil:
		if lerr := checkLimitRanges(ns, lrs.Items, asks); lerr != nil {
			return lerr
		}
	case apierrors.IsForbidden(err):
	default:
		return &StartError{Reason: "listing the LimitRanges of namespace " + ns, Err: err}
	}
	rqs, err := e.client.CoreV1().ResourceQuotas(ns).List(ctx, metav1.ListOptions{})
	switch {
	case err == nil:
		return checkQuotas(ns, rqs.Items, asks)
	case apierrors.IsForbidden(err):
		return nil
	default:
		return &StartError{Reason: "listing the ResourceQuotas of namespace " + ns, Err: err}
	}
}

// checkLimitRanges holds each container, and the pod as a whole, to the maximum and minimum the namespace's LimitRanges give.
func checkLimitRanges(ns string, lrs []corev1.LimitRange, asks []podAsk) error {
	for _, lr := range lrs {
		for _, item := range lr.Spec.Limits {
			switch item.Type {
			case corev1.LimitTypeContainer:
				for _, a := range asks {
					for _, r := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
						if err := checkRange(a, r, item, lr.Name, ns); err != nil {
							return err
						}
					}
				}
			case corev1.LimitTypePod:
				for _, r := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
					for _, kind := range []string{"request", "limit"} {
						total, n := sumAsks(asks, kind, r)
						if hi, ok := item.Max[r]; ok && n > 0 && total.Cmp(hi) > 0 {
							return cannotStart("the pod asks for %s %s %s in all, which is above the %s that LimitRange %q in namespace %s allows per pod", r, kind, total.String(), hi.String(), lr.Name, ns)
						}
					}
				}
			}
		}
	}
	return nil
}

// checkRange checks one container against one Container item of a LimitRange.
func checkRange(a podAsk, r corev1.ResourceName, item corev1.LimitRangeItem, name, ns string) error {
	for _, kind := range []struct {
		name string
		list corev1.ResourceList
	}{{"request", a.res.Requests}, {"limit", a.res.Limits}} {
		got, ok := kind.list[r]
		if !ok {
			continue
		}
		if hi, ok := item.Max[r]; ok && got.Cmp(hi) > 0 {
			return cannotStart("container %s asks for %s %s %s, which is above the %s that LimitRange %q in namespace %s allows per container", a.name, r, kind.name, got.String(), hi.String(), name, ns)
		}
		if lo, ok := item.Min[r]; ok && got.Cmp(lo) < 0 {
			return cannotStart("container %s asks for %s %s %s, which is below the %s that LimitRange %q in namespace %s requires per container", a.name, r, kind.name, got.String(), lo.String(), name, ns)
		}
	}
	return nil
}

// sumAsks adds up what the containers ask for of a resource, as requests or as limits, and says how many containers ask. A container
// without a limit counts by its request, and one without a request by its limit, as Kubernetes defaults the request to the limit.
func sumAsks(asks []podAsk, kind string, r corev1.ResourceName) (resource.Quantity, int) {
	var total resource.Quantity
	n := 0
	for _, a := range asks {
		list, other := a.res.Requests, a.res.Limits
		if kind == "limit" {
			list, other = a.res.Limits, a.res.Requests
		}
		q, ok := list[r]
		if !ok {
			q, ok = other[r]
		}
		if ok {
			total.Add(q)
			n++
		}
	}
	return total, n
}

// quotaKeys are the names a ResourceQuota may use for each thing a pod asks for.
func quotaKeys() []struct {
	kind string
	r    corev1.ResourceName
	keys []corev1.ResourceName
} {
	return []struct {
		kind string
		r    corev1.ResourceName
		keys []corev1.ResourceName
	}{
		{"request", corev1.ResourceCPU, []corev1.ResourceName{corev1.ResourceRequestsCPU, corev1.ResourceCPU}},
		{"request", corev1.ResourceMemory, []corev1.ResourceName{corev1.ResourceRequestsMemory, corev1.ResourceMemory}},
		{"limit", corev1.ResourceCPU, []corev1.ResourceName{corev1.ResourceLimitsCPU}},
		{"limit", corev1.ResourceMemory, []corev1.ResourceName{corev1.ResourceLimitsMemory}},
	}
}

// checkQuotas holds the pod to what each ResourceQuota holds in all. A pod that asks for more than the whole quota can never start and is
// an error. A pod that does not fit beside what the namespace already uses is a CapacityError, the wait for room.
func checkQuotas(ns string, rqs []corev1.ResourceQuota, asks []podAsk) error {
	for _, rq := range rqs {
		for _, q := range quotaKeys() {
			total, n := sumAsks(asks, q.kind, q.r)
			if n == 0 {
				continue
			}
			for _, key := range q.keys {
				hard, ok := rq.Status.Hard[key]
				if !ok {
					continue
				}
				if total.Cmp(hard) > 0 {
					return cannotStart("the pod asks for %s %s in all, which is above the %s that ResourceQuota %q in namespace %s allows: no pod of this size can run there", key, total.String(), hard.String(), rq.Name, ns)
				}
				left := hard.DeepCopy()
				used := rq.Status.Used[key]
				left.Sub(used)
				if total.Cmp(left) > 0 {
					return &CapacityError{Code: WaitQuotaFull, Reason: fmt.Sprintf("waiting for room in namespace %s: ResourceQuota %q has %s of its %s left, and the pod asks for %s",
						ns, rq.Name, left.String(), hard.String(), total.String())}
				}
			}
		}
	}
	return nil
}

// isQuotaRefusal says the API server refused a pod because the namespace's ResourceQuota is used up.
func isQuotaRefusal(err error) bool {
	var se *apierrors.StatusError
	return apierrors.IsForbidden(err) && errors.As(err, &se) && strings.Contains(se.ErrStatus.Message, "exceeded quota")
}

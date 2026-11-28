package executor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// The Kubernetes executor keeps images ready by running a pod for each image that does nothing: the node pulls
// the image to start it, and keeps it. The pod is made as a step's pod is (same security context, same pull
// secrets, same node selector and priority class), so it can pull exactly what a step could and nothing else, and
// it is deleted as soon as it has finished. At most prepullSlots such pods exist at a time.

const (
	labelPrepull = "prepull" // the value of labelKind on a pod that only pulls an image
	labelWarm    = "warm"    // the value of labelKind on an idle step pod (see warmpods.go)

	prepullSlots = 2
	// warmRefresh is how long an image is trusted to still be on the node, unless a step used it: the node may
	// have cleaned it up since.
	warmRefresh = 6 * time.Hour
	// warmRetry is how long an image that could not be pulled is left alone.
	warmRetry = 15 * time.Minute
)

// kubeWarm is the fast-start state of the Kubernetes executor.
type kubeWarm struct {
	plan warmPlan
	set  *warmSet
	busy sync.Mutex // one round at a time

	mu       sync.Mutex
	warmedAt map[string]time.Time // image → when its pod was made
	failed   map[string]time.Time // image → when it could not be pulled
	pool     *warmPool            // idle step pods (warmpods.go); nil when warm.pods is 0
}

func newKubeWarm(p warmPlan) *kubeWarm {
	w := &kubeWarm{plan: p, set: newWarmSet(p.MaxImages, 0), warmedAt: map[string]time.Time{}, failed: map[string]time.Time{}}
	if p.Pods > 0 {
		w.pool = newWarmPool(p)
	}
	return w
}

// WarmEvery implements Warmer.
func (k *Kubernetes) WarmEvery() time.Duration {
	if k.warm == nil {
		return 0
	}
	return k.warm.plan.Every
}

// WantsImageList implements Warmer.
func (k *Kubernetes) WantsImageList() (bool, int) {
	if k.warm == nil || !k.warm.plan.Images {
		return false, 0
	}
	return true, k.warm.plan.MaxImages
}

// touchWarm says that a step uses the image.
func (k *Kubernetes) touchWarm(images ...string) {
	if k.warm == nil {
		return
	}
	for _, ref := range images {
		k.warm.set.touch(ref)
	}
}

// Warm keeps the listed images on the node and the idle step pods ready; see Warmer.
func (k *Kubernetes) Warm(ctx context.Context, images []string) {
	w := k.warm
	if w == nil || !w.busy.TryLock() {
		return
	}
	defer w.busy.Unlock()
	if w.plan.Images {
		k.warmImages(ctx, images)
	}
	if w.pool != nil {
		k.tendWarmPods(ctx)
	}
}

// warmImages makes the prepull pods that are wanted and removes those that are done.
func (k *Kubernetes) warmImages(ctx context.Context, images []string) {
	w := k.warm
	live := k.reapPrepull(ctx)
	now := time.Now()
	w.mu.Lock()
	for ref, at := range w.warmedAt {
		if now.Sub(at) > warmRefresh && w.set.has(ref) {
			w.set.forget(ref) // maybe cleaned up by the node: ask again
		}
	}
	w.mu.Unlock()
	keep, missing := w.set.wanted(images)
	for _, ref := range missing {
		if live >= prepullSlots || ctx.Err() != nil {
			return
		}
		w.mu.Lock()
		failedAt, failed := w.failed[ref]
		w.mu.Unlock()
		if failed && now.Sub(failedAt) < warmRetry {
			continue
		}
		if _, err := k.client.CoreV1().Pods(k.o.Namespace).Create(ctx, k.prepullPod(ref), metav1.CreateOptions{}); err != nil {
			continue // quota, a name that exists or a refusal: the step that needs the image says what is wrong
		}
		live++
		w.mu.Lock()
		w.warmedAt[ref] = now
		w.mu.Unlock()
		w.set.add(ref, 0, true, keep) // what it lets go of was only remembered, never on disk of ours to remove
	}
}

// prepullPod is the pod that makes the node pull an image.
func (k *Kubernetes) prepullPod(ref string) *corev1.Pod {
	sum := sha256.Sum256([]byte(ref + "\x00" + k.owner))
	name := fmt.Sprintf("launchway-pull-%s-%s", hex.EncodeToString(sum[:4]), strconv.FormatInt(time.Now().Unix(), 36))
	pod, _ := k.podSpec(name, "", []ContainerSpec{{Name: "pull", Image: ref}})
	c := pod.Spec.Containers[1]
	c.Command = []string{"sh", "-c", "exit 0"}
	c.VolumeMounts, c.Resources = nil, k.resources(ContainerSpec{})
	pod.Spec.Containers, pod.Spec.InitContainers, pod.Spec.Volumes = []corev1.Container{c}, nil, nil
	pod.Spec.AutomountServiceAccountToken = ptr(false)
	pod.Spec.ServiceAccountName = ""
	delete(pod.Labels, labelRun) // the step pods' reaper looks at pods that have a run
	pod.Labels[labelKind] = labelPrepull
	k.pinToWarmNode(pod)
	return pod
}

// pinToWarmNode makes a pod go to the node warm.node names, when it names one.
func (k *Kubernetes) pinToWarmNode(pod *corev1.Pod) {
	if k.warm == nil || k.warm.plan.Node == "" {
		return
	}
	pod.Spec.Affinity = &corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{
		RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{NodeSelectorTerms: []corev1.NodeSelectorTerm{{
			MatchExpressions: []corev1.NodeSelectorRequirement{{Key: "kubernetes.io/hostname", Operator: corev1.NodeSelectorOpIn, Values: []string{k.warm.plan.Node}}},
		}}}}}
}

// reapPrepull deletes the prepull pods that are done or cannot pull, and says how many are still working.
func (k *Kubernetes) reapPrepull(ctx context.Context) int {
	w := k.warm
	sel := fmt.Sprintf("%s=launchway,%s=%s,%s=%s", labelManaged, labelOwner, k.owner, labelKind, labelPrepull)
	list, err := k.client.CoreV1().Pods(k.o.Namespace).List(ctx, metav1.ListOptions{LabelSelector: sel})
	if err != nil {
		return prepullSlots // cannot tell: do nothing this round
	}
	live := 0
	for _, p := range list.Items {
		if p.DeletionTimestamp != nil {
			continue
		}
		ref := ""
		if len(p.Spec.Containers) > 0 {
			ref = p.Spec.Containers[0].Image
		}
		done := p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed
		stuck := false
		for _, st := range p.Status.ContainerStatuses {
			if r := st.State.Waiting; r != nil && (r.Reason == "ErrImagePull" || r.Reason == "ImagePullBackOff" || r.Reason == "InvalidImageName") {
				stuck = true
			}
		}
		old := !p.CreationTimestamp.IsZero() && time.Since(p.CreationTimestamp.Time) > k.startWait
		if !done && !stuck && !old {
			live++
			continue
		}
		if stuck || (old && !done) {
			w.set.forget(ref)
			w.mu.Lock()
			w.failed[ref] = time.Now()
			w.mu.Unlock()
		}
		if err := k.client.CoreV1().Pods(k.o.Namespace).Delete(ctx, p.Name, metav1.DeleteOptions{GracePeriodSeconds: ptr(int64(0))}); err != nil && !apierrors.IsNotFound(err) {
			live++
		}
	}
	return live
}

// reapWarmLeaks deletes the idle and pull pods that nothing is going to delete: this Station's own that are older
// than warm.pod_idle (30 minutes when warm is off, as it may have been on before a restart), and any Station's that
// are older than an hour, whatever warm settings this Station has. Warm pods and pull pods carry no run, so the
// run-based clean-up never sees them.
func (k *Kubernetes) reapWarmLeaks(ctx context.Context) {
	idle := 30 * time.Minute
	if k.warm != nil {
		idle = k.warm.plan.PodIdle
	}
	sel := fmt.Sprintf("%s=launchway,%s in (%s,%s)", labelManaged, labelKind, labelWarm, labelPrepull)
	list, err := k.client.CoreV1().Pods(k.o.Namespace).List(ctx, metav1.ListOptions{LabelSelector: sel})
	if err != nil {
		return
	}
	for _, p := range list.Items {
		limit := max(idle, time.Hour)
		if p.Labels[labelOwner] == k.owner {
			limit = idle
		}
		if p.DeletionTimestamp != nil || p.CreationTimestamp.IsZero() || time.Since(p.CreationTimestamp.Time) <= limit {
			continue
		}
		_ = k.client.CoreV1().Pods(k.o.Namespace).Delete(ctx, p.Name, metav1.DeleteOptions{GracePeriodSeconds: ptr(int64(0))})
	}
}

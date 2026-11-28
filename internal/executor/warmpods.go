package executor

// Warm step pods (warm.pods above zero, Kubernetes only).
//
// Starting a pod takes the scheduler, the node's runtime and, when the image is not there, a pull: seconds that
// the step waits. A Station that keeps warm pods has a few pods already running for the kinds of step it ran
// most lately, and a step that matches one runs in it.
//
// What "matches" means is exact: the pod the step would get and the warm pod must have the same pod spec, to
// the byte: the same image and container name, the same requests and limits, the same security context, user
// entry, volumes, service account, pull secrets, node selector and priority class. Anything else, a step that
// has services, a custom step's sandbox, or a spec that differs in any way, makes its own pod, as without warm
// pods. Isolation stays as it is: a warm pod is claimed by one step, and is deleted when that step ends; it is
// never reused. The pods that replace the claimed ones are made in the background.
//
// A warm pod idles with the same command as a step pod (a sleep), so a step is run in it as in any step pod:
// the Station copies the workspace in and executes the script with exec. What makes it a step's pod is a label
// and some annotations, patched on when it is claimed.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// warmShapeAge is how long after its last use a kind of step is still kept warm.
const warmShapeAge = 24 * time.Hour

// warmShape is a kind of step: what its pod would be.
type warmShape struct {
	key        string // the pod spec's signature
	containers []ContainerSpec
	priority   string // the pod's priority class
	uses       int
	last       time.Time
}

// warmEntry is one warm pod.
type warmEntry struct {
	name  string
	key   string
	made  time.Time
	ready bool
}

// warmPool is the idle step pods a Station keeps and the kinds of step it keeps them for.
type warmPool struct {
	plan   warmPlan
	tendMu sync.Mutex // one tending at a time

	mu     sync.Mutex
	shapes map[string]*warmShape
	pods   map[string]*warmEntry // pod name → entry, for pods that are not claimed
	serial int
	// claimed and missed count steps that found a warm pod and steps that did not, for the log.
	claimed, missed int
}

func newWarmPool(p warmPlan) *warmPool {
	return &warmPool{plan: p, shapes: map[string]*warmShape{}, pods: map[string]*warmEntry{}}
}

// podSignature is what two pods must share for one to stand in for the other: their whole spec.
func podSignature(p *corev1.Pod) string {
	b, _ := json.Marshal(p.Spec)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// eligible says whether a step could run in a warm pod, and whether the pod would be small enough to keep.
func (w *warmPool) eligible(s *Spec, pod *corev1.Pod) bool {
	if s.Sandbox != nil || len(s.Containers) != 1 || s.Containers[0].Service || len(pod.Spec.Containers) != 2 {
		return false
	}
	for _, c := range pod.Spec.Containers {
		if m := c.Resources.Requests.Memory(); m != nil && m.Value() > w.plan.PodMaxMemory {
			return false
		}
		if c := c.Resources.Requests.Cpu(); c != nil && c.MilliValue() > w.plan.PodMaxCPU {
			return false
		}
	}
	return true
}

// note records that a step of this shape ran, so that pods are kept for the shapes that run most.
func (w *warmPool) note(s *Spec, pod *corev1.Pod) {
	if !w.eligible(s, pod) {
		return
	}
	key := podSignature(pod)
	w.mu.Lock()
	defer w.mu.Unlock()
	sh := w.shapes[key]
	if sh == nil {
		sh = &warmShape{key: key, containers: append([]ContainerSpec(nil), s.Containers...), priority: pod.Spec.PriorityClassName}
		w.shapes[key] = sh
		if len(w.shapes) > 100 { // bound the memory: forget the one used longest ago
			var oldest *warmShape
			for _, x := range w.shapes {
				if x != sh && (oldest == nil || x.last.Before(oldest.last)) {
					oldest = x
				}
			}
			if oldest != nil {
				delete(w.shapes, oldest.key)
			}
		}
	}
	sh.uses++
	sh.last = time.Now()
}

// wanted says, shape by shape, how many warm pods to keep: the most used shapes first, one pod each in turn until
// warm.pods is reached.
// The caller holds w.mu.
func (w *warmPool) wanted(now time.Time) (order []*warmShape, count map[string]int) {
	for _, sh := range w.shapes {
		if now.Sub(sh.last) <= warmShapeAge {
			order = append(order, sh)
		}
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].uses != order[j].uses {
			return order[i].uses > order[j].uses
		}
		if !order[i].last.Equal(order[j].last) {
			return order[i].last.After(order[j].last)
		}
		return order[i].key < order[j].key
	})
	count = map[string]int{}
	for i := 0; len(order) > 0 && i < w.plan.Pods; i++ {
		count[order[i%len(order)].key]++
	}
	return order, count
}

// noteWarmShape records the kind of step that is about to start, for the pods to keep.
func (k *Kubernetes) noteWarmShape(s *Spec, pod *corev1.Pod) {
	if k.warm != nil && k.warm.pool != nil {
		k.warm.pool.note(s, pod)
	}
}

// claimWarm takes a warm pod for the step, if one has exactly the pod spec the step would get, and makes it the
// step's pod: it is marked as this run's and this step's. It returns the pod's name, or "" when there is none (or
// it cannot be used), and then the caller makes a pod as usual. The pod is the step's alone from now on.
func (k *Kubernetes) claimWarm(ctx context.Context, pod *corev1.Pod, s Spec, sys func(string, ...any)) string {
	if k.warm == nil || k.warm.pool == nil {
		return ""
	}
	pool := k.warm.pool
	if !pool.eligible(&s, pod) {
		return ""
	}
	key := podSignature(pod)
	pool.mu.Lock()
	var got *warmEntry
	for _, e := range pool.pods {
		// A tag can move, so a pod for a tag that is not pinned by digest is not used past warm.pod_idle, whatever
		// tending has done yet; a digest cannot move.
		if e.key == key && e.ready && (digestInRef.MatchString(s.Containers[0].Image) || time.Since(e.made) <= pool.plan.PodIdle) &&
			(got == nil || e.made.Before(got.made)) {
			got = e
		}
	}
	if got == nil {
		pool.missed++
		pool.mu.Unlock()
		return ""
	}
	delete(pool.pods, got.name) // claimed: nobody else may take it, and tending will not touch it
	pool.claimed++
	k.setActive(got.name, s.RunID) // before it carries the run's label, so that no clean-up takes it
	pool.mu.Unlock()
	go k.tendWarmAgain() // replace it

	pods := k.client.CoreV1().Pods(k.o.Namespace)
	if p, err := pods.Get(ctx, got.name, metav1.GetOptions{}); err != nil || p.DeletionTimestamp != nil || p.Status.Phase != corev1.PodRunning || !allReady(p) {
		k.clearActive(got.name)
		k.dropWarm(got.name)
		return ""
	}
	patch, _ := json.Marshal(map[string]any{"metadata": map[string]any{
		"labels":      map[string]string{labelRun: s.RunID, labelKind: "step"},
		"annotations": map[string]string{annoStep: s.StepID, annoAttempt: strconv.Itoa(s.Attempt), annoReady: s.WorkspaceID},
	}})
	if _, err := pods.Patch(ctx, got.name, types.MergePatchType, patch, metav1.PatchOptions{}); err != nil {
		k.clearActive(got.name)
		k.dropWarm(got.name)
		return ""
	}
	sys("Using the warm pod %s/%s, which was already running", k.o.Namespace, got.name)
	return got.name
}

// dropWarm deletes a warm pod that cannot be used, in the background's time.
func (k *Kubernetes) dropWarm(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := k.client.CoreV1().Pods(k.o.Namespace).Delete(ctx, name, metav1.DeleteOptions{GracePeriodSeconds: ptr(int64(0))})
	_ = err // a pod that is gone is what was wanted; one that stays is deleted by the next tending
}

// tendWarmAgain tends the pods once, after a pod was claimed.
func (k *Kubernetes) tendWarmAgain() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	k.tendWarmPods(ctx)
}

// tendWarmPods brings the warm pods to what is wanted: it forgets and deletes pods that are gone, failed, stuck
// or have idled too long, deletes pods this Station made earlier that it no longer knows, and makes the pods that
// are missing, never more than warm.pods in all.
func (k *Kubernetes) tendWarmPods(ctx context.Context) {
	pool := k.warm.pool
	pool.tendMu.Lock()
	defer pool.tendMu.Unlock()
	sel := fmt.Sprintf("%s=launchway,%s=%s,%s=%s", labelManaged, labelOwner, k.owner, labelKind, labelWarm)
	list, err := k.client.CoreV1().Pods(k.o.Namespace).List(ctx, metav1.ListOptions{LabelSelector: sel})
	if err != nil {
		return
	}
	pods := k.client.CoreV1().Pods(k.o.Namespace)
	del := func(name string) {
		if err := pods.Delete(ctx, name, metav1.DeleteOptions{GracePeriodSeconds: ptr(int64(0))}); err != nil && !apierrors.IsNotFound(err) {
			return
		}
	}
	listed := map[string]bool{}
	pool.mu.Lock()
	for i := range list.Items {
		p := &list.Items[i]
		e := pool.pods[p.Name]
		switch {
		case p.DeletionTimestamp != nil:
			delete(pool.pods, p.Name)
			continue
		case e == nil: // not ours to keep: a pod of an earlier process, or one that was just claimed
			if !k.isActive(p.Name) && p.Labels[labelKind] == labelWarm {
				pool.mu.Unlock()
				del(p.Name)
				pool.mu.Lock()
			}
			continue
		}
		listed[p.Name] = true
		age := time.Since(e.made)
		switch {
		case p.Status.Phase == corev1.PodFailed || p.Status.Phase == corev1.PodSucceeded,
			age > pool.plan.PodIdle,
			!e.ready && age > k.startWait:
			delete(pool.pods, p.Name)
			pool.mu.Unlock()
			del(p.Name)
			pool.mu.Lock()
		case p.Status.Phase == corev1.PodRunning && allReady(p):
			e.ready = true
		}
	}
	for name := range pool.pods {
		if !listed[name] {
			delete(pool.pods, name) // gone from the namespace
		}
	}
	order, want := pool.wanted(time.Now())
	have := map[string]int{}
	for _, e := range pool.pods {
		have[e.key]++
	}
	total := len(pool.pods)
	pool.mu.Unlock()

	// More pods than warm.pods allows, or pods of a kind no longer wanted when room is needed: delete the extras.
	for _, e := range k.excessWarm(want, have, total) {
		del(e)
	}
	for _, sh := range order {
		for have[sh.key] < want[sh.key] && ctx.Err() == nil {
			if err := k.makeWarmPod(ctx, sh); err != nil {
				return // quota or a refusal: try again next round
			}
			have[sh.key]++
		}
	}
}

// excessWarm names the warm pods to delete so that the pool stays within what is wanted: pods of kinds that are
// not wanted at all go when a wanted pod is missing room, and any beyond warm.pods go.
func (k *Kubernetes) excessWarm(want, have map[string]int, total int) []string {
	pool := k.warm.pool
	pool.mu.Lock()
	defer pool.mu.Unlock()
	var out []string
	missing := 0
	for key, n := range want {
		if have[key] < n {
			missing += n - have[key]
		}
	}
	over := total + missing - pool.plan.Pods
	if over <= 0 {
		return nil
	}
	var entries []*warmEntry
	for _, e := range pool.pods {
		if have[e.key] > want[e.key] {
			entries = append(entries, e)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].made.Before(entries[j].made) })
	for _, e := range entries {
		if over <= 0 {
			break
		}
		if have[e.key] > want[e.key] {
			have[e.key]--
			delete(pool.pods, e.name)
			out = append(out, e.name)
			over--
		}
	}
	return out
}

// makeWarmPod makes one idle pod of a kind of step.
func (k *Kubernetes) makeWarmPod(ctx context.Context, sh *warmShape) error {
	pool := k.warm.pool
	pool.mu.Lock()
	pool.serial++
	name := fmt.Sprintf("launchway-warm-%s-%d", hex.EncodeToString([]byte(sh.key[:3])), time.Now().UnixNano()%1_000_000_000+int64(pool.serial))
	pool.mu.Unlock()
	pod, _ := k.podSpec(name, "", sh.containers)
	pod.Spec.PriorityClassName = sh.priority
	if podSignature(pod) != sh.key {
		return fmt.Errorf("the warm pod would not match the steps it is for") // the settings changed under it: never keep a pod that cannot be claimed
	}
	delete(pod.Labels, labelRun) // the clean-up of runs looks at pods that have one
	pod.Labels[labelKind] = labelWarm
	if err := checkPod(pod); err != nil {
		return err
	}
	if _, err := k.client.CoreV1().Pods(k.o.Namespace).Create(ctx, pod, metav1.CreateOptions{}); err != nil {
		return err
	}
	pool.mu.Lock()
	pool.pods[name] = &warmEntry{name: name, key: sh.key, made: time.Now()}
	pool.mu.Unlock()
	return nil
}

package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// Reap deletes this Station's pods that no longer need to exist. A pod that finished (succeeded or failed) goes once KeepFailed has passed
// since it finished. A pod older than MaxPodAge goes whatever its phase, so that the pods of a Station that crashed do not hold quota for
// ever. A pod with a step of this process running in it is never removed.
func (e *Executor) Reap(ctx context.Context) error {
	list, err := e.client.CoreV1().Pods(e.cfg.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labelManaged + "=" + managedBy + "," + labelStation + "=" + e.cfg.Station,
	})
	if err != nil {
		return fmt.Errorf("kubernetes: listing the pods to reap: %w", err)
	}
	var errs []error
	for _, p := range list.Items {
		if e.active(p.Name) || !e.reapable(&p) {
			continue
		}
		if err := e.deletePod(ctx, p.Name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// reapable says whether a pod of this Station, not running a step of this process, goes now.
func (e *Executor) reapable(p *corev1.Pod) bool {
	if e.clk.Since(p.CreationTimestamp.Time) > e.cfg.MaxPodAge {
		return true
	}
	if p.Status.Phase != corev1.PodSucceeded && p.Status.Phase != corev1.PodFailed {
		return false
	}
	return e.clk.Since(finishedAt(p)) >= e.cfg.KeepFailed
}

// finishedAt is when the pod's last container ended, or when the pod was made if no container ended.
func finishedAt(p *corev1.Pod) time.Time {
	last := p.CreationTimestamp.Time
	for _, st := range p.Status.ContainerStatuses {
		if t := st.State.Terminated; t != nil && t.FinishedAt.After(last) {
			last = t.FinishedAt.Time
		}
	}
	return last
}

// StartReaper runs Reap every ReapEvery until ctx ends, on the executor's pacer. The task ends with ctx and its Wait returns the error that
// ended the rhythm, which is ctx's. A reap that fails is logged and tried again at the next beat.
func (e *Executor) StartReaper(ctx context.Context) *spawn.Task {
	return spawn.Go(ctx, "reap the Station's pods", func(c context.Context) error {
		return wait.EveryOn(c, e.pacer, e.cfg.ReapEvery, func(c context.Context) {
			if err := e.Reap(c); err != nil && c.Err() == nil {
				e.log.Warn("reaping the Station's pods", "error", err)
			}
		})
	})
}

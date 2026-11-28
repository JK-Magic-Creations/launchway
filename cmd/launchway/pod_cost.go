package main

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/jk-magic-creations/launchway/internal/runner"
)

// The annotation a Deployment's controller reads when it must remove pods: lower costs go first.
const (
	podDeletionCost = "controller.kubernetes.io/pod-deletion-cost"
	costBusy        = "1000"
	costIdle        = "0"
)

// podCostPatcher keeps the pod-deletion-cost annotation of this Station's own pod right: high while
// the Station holds a step, low when it is idle, so that scaling in removes idle pods first. Only
// the latest wanted state is sent, and a failure is logged and tried again at the next change.
type podCostPatcher struct {
	client    kubernetes.Interface
	namespace string
	pod       string
	log       *slog.Logger
	mu        sync.Mutex
	want      string
	kick      chan struct{}
}

func newPodCostPatcher(c kubernetes.Interface, ns, pod string, log *slog.Logger) *podCostPatcher {
	return &podCostPatcher{client: c, namespace: ns, pod: pod, log: log, want: costIdle, kick: make(chan struct{}, 1)}
}

// Set is the Station's BusyChange: it never blocks.
func (p *podCostPatcher) Set(busy bool) {
	p.mu.Lock()
	p.want = costIdle
	if busy {
		p.want = costBusy
	}
	p.mu.Unlock()
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

// Run sends changes until ctx ends. It starts by marking the pod idle.
func (p *podCostPatcher) Run(ctx context.Context) {
	sent := ""
	for {
		p.mu.Lock()
		want := p.want
		p.mu.Unlock()
		if want != sent {
			body := []byte(`{"metadata":{"annotations":{"` + podDeletionCost + `":"` + want + `"}}}`)
			pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			_, err := p.client.CoreV1().Pods(p.namespace).Patch(pctx, p.pod, types.MergePatchType, body, metav1.PatchOptions{})
			cancel()
			if err != nil {
				p.log.Warn("could not set the pod's deletion cost; scaling in may remove a busy Station first", "err", err)
				select {
				case <-time.After(15 * time.Second):
				case <-ctx.Done():
					return
				}
				continue
			}
			sent = want
		}
		select {
		case <-p.kick:
		case <-ctx.Done():
			return
		}
	}
}

// startPodCost wires a Station to its own pod when the chart asked for it (LAUNCHWAY_POD_DELETION_COST
// with POD_NAME and POD_NAMESPACE from the downward API). Outside a cluster it does nothing.
func startPodCost(ctx context.Context, r *runner.Runner, log *slog.Logger) {
	pod, ns := os.Getenv("POD_NAME"), os.Getenv("POD_NAMESPACE")
	if os.Getenv("LAUNCHWAY_POD_DELETION_COST") != "true" || pod == "" || ns == "" {
		return
	}
	cfg, err := rest.InClusterConfig()
	if err != nil {
		log.Warn("the pod's deletion cost is not kept: no Kubernetes API", "err", err)
		return
	}
	c, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		log.Warn("the pod's deletion cost is not kept", "err", err)
		return
	}
	p := newPodCostPatcher(c, ns, pod, log)
	r.BusyChange = p.Set
	go p.Run(ctx)
}

// shutdownGrace reads LAUNCHWAY_SHUTDOWN_GRACE, how long running steps may finish after a stop signal.
func shutdownGrace() time.Duration {
	d, _ := time.ParseDuration(os.Getenv("LAUNCHWAY_SHUTDOWN_GRACE"))
	return max(d, 0)
}

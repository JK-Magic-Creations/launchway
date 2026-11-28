package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestPodCostFollowsBusyState(t *testing.T) {
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "st-1", Namespace: "ci"}}
	c := fake.NewSimpleClientset(pod)
	p := newPodCostPatcher(c, "ci", "st-1", slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.Run(ctx)
	cost := func(want string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			got, _ := c.CoreV1().Pods("ci").Get(ctx, "st-1", metav1.GetOptions{})
			if got.Annotations[podDeletionCost] == want {
				return
			}
		}
		t.Fatalf("the deletion cost never became %s", want)
	}
	cost(costIdle)
	p.Set(true)
	cost(costBusy)
	p.Set(false)
	cost(costIdle)
}

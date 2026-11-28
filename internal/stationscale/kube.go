package stationscale

import (
	"context"
	"fmt"
	"os"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// The kinds of object that run Stations.
const (
	KindDeployment  = "Deployment"
	KindStatefulSet = "StatefulSet"
)

// Scaler reads and sets a workload's replica count.
type Scaler interface {
	Replicas(ctx context.Context, kind, namespace, name string) (int, error)
	SetReplicas(ctx context.Context, kind, namespace, name string, n int) error
}

// KubeScaler uses the scale subresource and nothing else: the only rights it needs are get and update
// on deployments/scale or statefulsets/scale, for the named objects.
type KubeScaler struct{ client kubernetes.Interface }

// NewKubeScaler wraps a Kubernetes client.
func NewKubeScaler(c kubernetes.Interface) *KubeScaler { return &KubeScaler{c} }

// InCluster builds a client from the Pod's service account.
func InCluster() (*KubeScaler, error) {
	cfg, err := rest.InClusterConfig()
	if err != nil {
		return nil, fmt.Errorf("no Kubernetes API to talk to: %w", err)
	}
	c, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &KubeScaler{c}, nil
}

// PodNamespace is the namespace this Pod runs in, or "" outside a cluster.
func PodNamespace() string {
	b, err := os.ReadFile("/var/run/secrets/kubernetes.io/serviceaccount/namespace")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Replicas is the replica count the workload is asked to have.
func (k *KubeScaler) Replicas(ctx context.Context, kind, ns, name string) (int, error) {
	switch kind {
	case KindDeployment:
		s, err := k.client.AppsV1().Deployments(ns).GetScale(ctx, name, metav1.GetOptions{})
		if err != nil {
			return 0, err
		}
		return int(s.Spec.Replicas), nil
	case KindStatefulSet:
		s, err := k.client.AppsV1().StatefulSets(ns).GetScale(ctx, name, metav1.GetOptions{})
		if err != nil {
			return 0, err
		}
		return int(s.Spec.Replicas), nil
	}
	return 0, fmt.Errorf("unknown kind %q", kind)
}

// SetReplicas asks for n replicas. The update carries the resource version it read, so a change made
// by someone else in between is refused rather than overwritten.
func (k *KubeScaler) SetReplicas(ctx context.Context, kind, ns, name string, n int) error {
	switch kind {
	case KindDeployment:
		api := k.client.AppsV1().Deployments(ns)
		s, err := api.GetScale(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		s.Spec.Replicas = int32(n)
		_, err = api.UpdateScale(ctx, name, s, metav1.UpdateOptions{})
		return err
	case KindStatefulSet:
		api := k.client.AppsV1().StatefulSets(ns)
		s, err := api.GetScale(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		s.Spec.Replicas = int32(n)
		_, err = api.UpdateScale(ctx, name, s, metav1.UpdateOptions{})
		return err
	}
	return fmt.Errorf("unknown kind %q", kind)
}

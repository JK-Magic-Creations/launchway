package argocd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynfake "k8s.io/client-go/dynamic/fake"

	"github.com/jk-magic-creations/launchway/internal/appconfig"
)

func configCluster(t *testing.T, objs ...*unstructured.Unstructured) (*dynfake.FakeDynamicClient, *Agent) {
	t.Helper()
	var rt []runtime.Object
	for _, o := range objs {
		rt = append(rt, o)
	}
	dyn := dynfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{
		configMaps: "ConfigMapList", deployments: "DeploymentList", statefulSets: "StatefulSetList", daemonSets: "DaemonSetList", rollouts: "RolloutList",
	}, rt...)
	cl := NewCluster(dyn, "argocd")
	a := &Agent{Config: Config{Targets: map[string]Target{"prod": {ConfigNamespaces: []string{"shop"}}}},
		Connect: func(string, Target) (*Cluster, error) { return cl, nil }}
	return dyn, a
}

func deployment(ns, name string) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{"apiVersion": "apps/v1", "kind": "Deployment",
		"metadata": map[string]any{"name": name, "namespace": ns},
		"spec": map[string]any{"template": map[string]any{"metadata": map[string]any{"labels": map[string]any{"app": name}},
			"spec": map[string]any{"volumes": []any{map[string]any{"name": "c", "configMap": map[string]any{"name": "cart-config"}}}}}}}}
}

func cfgJob(reload string) *appconfig.Job {
	return &appconfig.Job{Project: "shop", Service: "cart", Environment: "production", Target: "prod", Hash: "h1",
		Texts: map[string]string{"LEVEL": "info", "POOL": "20"},
		Spec: appconfig.DeliverySpec{Runtime: appconfig.RuntimeKubernetes, Kubernetes: &appconfig.KubeSpec{
			Namespace: "shop", ConfigMap: "cart-config", Reload: reload, WorkloadKind: "Deployment", WorkloadName: "cart"}}}
}

func noLog(string, ...any) {}

func TestDeliverConfigWritesAConfigMapLabelledAsOwnedAndRollsTheWorkload(t *testing.T) {
	ctx := context.Background()
	dyn, a := configCluster(t, deployment("shop", "cart"))
	res, obs, err := a.DeliverConfig(ctx, cfgJob(appconfig.ReloadRestart), noLog)
	if err != nil {
		t.Fatal(err)
	}
	if obs["LEVEL"] != "info" || len(obs) != 2 || !strings.Contains(res, "Deployment cart is rolling") {
		t.Fatalf("%q %v", res, obs)
	}
	cm, _ := dyn.Resource(configMaps).Namespace("shop").Get(ctx, "cart-config", metav1Get)
	if cm.GetLabels()[appconfig.ManagedLabel] != "launchway" || cm.GetLabels()[appconfig.LabelConfig] != "shop.cart" || cm.GetAnnotations()[appconfig.HashAnnotation] != "h1" {
		t.Fatalf("labels: %v %v", cm.GetLabels(), cm.GetAnnotations())
	}
	dep, _ := dyn.Resource(deployments).Namespace("shop").Get(ctx, "cart", metav1Get)
	anns, _, _ := unstructured.NestedStringMap(dep.Object, "spec", "template", "metadata", "annotations")
	if anns[appconfig.HashAnnotation] != "h1" {
		t.Fatalf("the pod template does not carry the hash: %v", anns)
	}
	// The same settings again roll nothing; new settings roll again and
	// replace the data whole (a removed setting is gone).
	if res, _, err := a.DeliverConfig(ctx, cfgJob(appconfig.ReloadRestart), noLog); err != nil || strings.Contains(res, "rolling") {
		t.Fatalf("a repeated delivery rolled the workload: %q %v", res, err)
	}
	j := cfgJob(appconfig.ReloadRestart)
	j.Hash, j.Texts = "h2", map[string]string{"LEVEL": "debug"}
	if res, obs, err := a.DeliverConfig(ctx, j, noLog); err != nil || !strings.Contains(res, "rolling") || len(obs) != 1 || obs["LEVEL"] != "debug" {
		t.Fatalf("%q %v %v", res, obs, err)
	}
}

var metav1Get = metav1GetOptions()

func TestFileAndNoneStrategiesLeaveTheWorkloadAlone(t *testing.T) {
	ctx := context.Background()
	for _, reload := range []string{appconfig.ReloadFile, appconfig.ReloadNone} {
		dyn, a := configCluster(t, deployment("shop", "cart"))
		if _, _, err := a.DeliverConfig(ctx, cfgJob(reload), noLog); err != nil {
			t.Fatal(err)
		}
		dep, _ := dyn.Resource(deployments).Namespace("shop").Get(ctx, "cart", metav1Get)
		if _, ok, _ := unstructured.NestedStringMap(dep.Object, "spec", "template", "metadata", "annotations"); ok {
			t.Fatalf("%s: the workload was changed", reload)
		}
	}
}

func TestARolloutIsRolledThroughItsPodTemplate(t *testing.T) {
	ctx := context.Background()
	ro := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "argoproj.io/v1alpha1", "kind": "Rollout",
		"metadata": map[string]any{"name": "cart", "namespace": "shop"}, "spec": map[string]any{"template": map[string]any{"metadata": map[string]any{},
			"spec": map[string]any{"containers": []any{map[string]any{"name": "a", "envFrom": []any{map[string]any{"configMapRef": map[string]any{"name": "cart-config"}}}}}}}}}}
	dyn, a := configCluster(t, ro)
	j := cfgJob(appconfig.ReloadRestart)
	j.Spec.Kubernetes.WorkloadKind = "Rollout"
	if res, _, err := a.DeliverConfig(ctx, j, noLog); err != nil || !strings.Contains(res, "Rollout cart is rolling") {
		t.Fatalf("%q %v", res, err)
	}
	got, _ := dyn.Resource(rollouts).Namespace("shop").Get(ctx, "cart", metav1Get)
	if anns, _, _ := unstructured.NestedStringMap(got.Object, "spec", "template", "metadata", "annotations"); anns[appconfig.HashAnnotation] != "h1" {
		t.Fatalf("%v", anns)
	}
}

func TestDeliveryRefusesWhatItDoesNotOwnAndWhereItMayNot(t *testing.T) {
	ctx := context.Background()
	foreign := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": map[string]any{"name": "cart-config", "namespace": "shop"}, "data": map[string]any{"mine": "x"}}}
	_, a := configCluster(t, foreign, deployment("shop", "cart"))
	if _, _, err := a.DeliverConfig(ctx, cfgJob(appconfig.ReloadFile), noLog); err == nil || !strings.Contains(err.Error(), "not made by Launchway") {
		t.Fatalf("a ConfigMap Launchway did not make was taken over: %v", err)
	}
	_, a = configCluster(t)
	j := cfgJob(appconfig.ReloadFile)
	j.Spec.Kubernetes.Namespace = "kube-system"
	if _, _, err := a.DeliverConfig(ctx, j, noLog); err == nil || !strings.Contains(err.Error(), "config_namespaces") {
		t.Fatalf("a namespace the runner may not write: %v", err)
	}
	j = cfgJob(appconfig.ReloadRestart)
	if _, _, err := a.DeliverConfig(ctx, j, noLog); err == nil || errors.Is(err, ErrUnavailable) {
		t.Fatalf("a workload that is not there: %v", err)
	}
}

func TestObserveConfigSeesWhatSomeoneChangedByHand(t *testing.T) {
	ctx := context.Background()
	dyn, a := configCluster(t)
	if _, _, err := a.DeliverConfig(ctx, cfgJob(appconfig.ReloadFile), noLog); err != nil {
		t.Fatal(err)
	}
	cm, _ := dyn.Resource(configMaps).Namespace("shop").Get(ctx, "cart-config", metav1Get)
	_ = unstructured.SetNestedField(cm.Object, "trace", "data", "LEVEL")
	_ = unstructured.SetNestedField(cm.Object, "1", "data", "ADDED")
	if _, err := dyn.Resource(configMaps).Namespace("shop").Update(ctx, cm, metav1UpdateOptions()); err != nil {
		t.Fatal(err)
	}
	got, err := a.ObserveConfig(ctx, cfgJob(appconfig.ReloadFile))
	if err != nil {
		t.Fatal(err)
	}
	drift := appconfig.FindDrift(cfgJob(appconfig.ReloadFile).Texts, got)
	kinds := ""
	for _, d := range drift {
		kinds += d.Name + ":" + d.Kind + " "
	}
	if kinds != "ADDED:extra LEVEL:changed " {
		t.Fatalf("drift: %s", kinds)
	}
	// A ConfigMap that was deleted is seen as empty: everything is missing.
	_ = dyn.Resource(configMaps).Namespace("shop").Delete(ctx, "cart-config", metav1DeleteOptions())
	got, _ = a.ObserveConfig(ctx, cfgJob(appconfig.ReloadFile))
	if len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestDeliveryRefusesAnotherApplicationsConfigMapAndAWorkloadThatDoesNotReadIt(t *testing.T) {
	ctx := context.Background()
	other := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": map[string]any{"name": "cart-config", "namespace": "shop", "labels": map[string]any{appconfig.ManagedLabel: "launchway", appconfig.LabelConfig: "shop.other"}},
		"data":     map[string]any{"x": "1"}}}
	_, a := configCluster(t, other, deployment("shop", "cart"))
	if _, _, err := a.DeliverConfig(ctx, cfgJob(appconfig.ReloadFile), noLog); err == nil || !strings.Contains(err.Error(), "not made by Launchway for shop.cart") {
		t.Fatalf("a ConfigMap made for another application was written: %v", err)
	}
	stranger := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "apps/v1", "kind": "Deployment",
		"metadata": map[string]any{"name": "billing", "namespace": "shop"},
		"spec":     map[string]any{"template": map[string]any{"metadata": map[string]any{}, "spec": map[string]any{"containers": []any{map[string]any{"name": "b"}}}}}}}
	dyn, a := configCluster(t, stranger)
	j := cfgJob(appconfig.ReloadRestart)
	j.Spec.Kubernetes.WorkloadName = "billing"
	if _, _, err := a.DeliverConfig(ctx, j, noLog); err == nil || !strings.Contains(err.Error(), "does not use the ConfigMap") {
		t.Fatalf("a workload that does not read the ConfigMap was rolled: %v", err)
	}
	got, _ := dyn.Resource(deployments).Namespace("shop").Get(ctx, "billing", metav1Get)
	if _, ok, _ := unstructured.NestedStringMap(got.Object, "spec", "template", "metadata", "annotations"); ok {
		t.Fatal("the workload was changed")
	}
}

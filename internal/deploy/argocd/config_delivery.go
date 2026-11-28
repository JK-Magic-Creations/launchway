package argocd

import (
	"context"
	"fmt"
	"maps"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"

	"github.com/jk-magic-creations/launchway/internal/appconfig"
)

// Delivering application configuration: a ConfigMap Launchway owns (it carries
// the managed-by label and the application it is for, so a ConfigMap someone
// else made is never taken over), and, for the restart strategy, the settings'
// hash on the workload's pod template, so that the workload's own rolling
// strategy picks up the change.

var (
	configMaps   = schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	statefulSets = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "statefulsets"}
	daemonSets   = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "daemonsets"}
)

func workloadResource(kind string) (schema.GroupVersionResource, error) {
	switch kind {
	case "Deployment":
		return deployments, nil
	case "StatefulSet":
		return statefulSets, nil
	case "DaemonSet":
		return daemonSets, nil
	case "Rollout":
		return rollouts, nil
	}
	return schema.GroupVersionResource{}, fmt.Errorf("%s is not a workload Launchway rolls", kind)
}

// ConfigMapData reads the data of a ConfigMap and whether Launchway owns it.
func (c *Cluster) ConfigMapData(ctx context.Context, ns, name string) (data map[string]string, found, owned bool, err error) {
	obj, err := c.get(ctx, configMaps, ns, name)
	if err != nil || obj == nil {
		return nil, false, false, err
	}
	u := unstructured.Unstructured{Object: obj}
	data, _, _ = unstructured.NestedStringMap(obj, "data")
	return data, true, u.GetLabels()[appconfig.ManagedLabel] == appconfig.ManagedValue, nil
}

// ApplyConfigMap makes the ConfigMap hold exactly these texts. A ConfigMap that
// exists and is not Launchway's is refused.
func (c *Cluster) ApplyConfigMap(ctx context.Context, ns, name, owner, hash string, texts map[string]string) error {
	_, found, owned, err := c.ConfigMapData(ctx, ns, name)
	if err != nil {
		return err
	}
	if found && !owned {
		return fmt.Errorf("the ConfigMap %s/%s exists and Launchway does not own it (it has no %s=%s label): name another, or label it to hand it over", ns, name, appconfig.ManagedLabel, appconfig.ManagedValue)
	}
	data := map[string]any{}
	for k, v := range texts {
		data[k] = v
	}
	obj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": map[string]any{"name": name, "namespace": ns,
			"labels":      map[string]any{appconfig.ManagedLabel: appconfig.ManagedValue, appconfig.LabelConfig: owner},
			"annotations": map[string]any{appconfig.HashAnnotation: hash}},
		"data": data}}
	res := c.dyn.Resource(configMaps).Namespace(ns)
	if !found {
		_, err = res.Create(ctx, obj, metav1.CreateOptions{FieldManager: "launchway"})
	} else {
		_, err = res.Update(ctx, obj, metav1.UpdateOptions{FieldManager: "launchway"})
	}
	switch {
	case err == nil:
		return nil
	case apierrors.IsForbidden(err):
		return fmt.Errorf("the deploy runner may not write ConfigMaps in %s (check its RBAC and deploy.targets.<name>.config_namespaces): %v", ns, err)
	}
	return fmt.Errorf("%w: writing ConfigMap %s/%s: %v", ErrUnavailable, ns, name, err)
}

// RollWorkload puts the settings' hash on a workload's pod template. The
// workload's own strategy then replaces its pods; a workload already on this
// hash is left alone. It reports whether it changed the workload.
func (c *Cluster) RollWorkload(ctx context.Context, ns, kind, name, hash string) (bool, error) {
	gvr, err := workloadResource(kind)
	if err != nil {
		return false, err
	}
	obj, err := c.get(ctx, gvr, ns, name)
	if err != nil {
		return false, err
	}
	if obj == nil {
		return false, fmt.Errorf("there is no %s %s/%s to roll", kind, ns, name)
	}
	anns, _, _ := unstructured.NestedStringMap(obj, "spec", "template", "metadata", "annotations")
	if anns[appconfig.HashAnnotation] == hash {
		return false, nil
	}
	patch := fmt.Sprintf(`{"spec":{"template":{"metadata":{"annotations":{%q:%q}}}}}`, appconfig.HashAnnotation, hash)
	if _, err := c.dyn.Resource(gvr).Namespace(ns).Patch(ctx, name, types.MergePatchType, []byte(patch), metav1.PatchOptions{FieldManager: "launchway"}); err != nil {
		if apierrors.IsForbidden(err) {
			return false, fmt.Errorf("the deploy runner may not change %s %s/%s (check its RBAC): %v", kind, ns, name, err)
		}
		return false, fmt.Errorf("%w: rolling %s %s/%s: %v", ErrUnavailable, kind, ns, name, err)
	}
	return true, nil
}

// DeliverConfig makes a delivery: the ConfigMap, then the restart if that is the
// strategy. It returns what the cluster holds afterwards, for the drift check.
// An error wrapping ErrUnavailable means the cluster could not be reached.
func (a *Agent) DeliverConfig(ctx context.Context, j *appconfig.Job, log func(string, ...any)) (result string, observed map[string]string, err error) {
	k := j.Spec.Kubernetes
	if j.Spec.Runtime != appconfig.RuntimeKubernetes || k == nil {
		return "", nil, fmt.Errorf("a runner delivers to Kubernetes only")
	}
	cl, t, err := a.cluster(j.Target)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if !t.ConfigAllowed(k.Namespace) {
		return "", nil, fmt.Errorf("this runner may not deliver configuration to namespace %s (see deploy.targets.%s.config_namespaces)", k.Namespace, j.Target)
	}
	owner := j.Project + "." + j.Service
	if err := cl.ApplyConfigMap(ctx, k.Namespace, k.ConfigMap, owner, j.Hash, j.Texts); err != nil {
		return "", nil, err
	}
	log("ConfigMap %s/%s holds %d settings (%s)", k.Namespace, k.ConfigMap, len(j.Texts), j.Hash)
	result = fmt.Sprintf("ConfigMap %s/%s written", k.Namespace, k.ConfigMap)
	if k.Reload == appconfig.ReloadRestart {
		rolled, err := cl.RollWorkload(ctx, k.Namespace, k.WorkloadKind, k.WorkloadName, j.Hash)
		if err != nil {
			return "", nil, err
		}
		if rolled {
			result += fmt.Sprintf("; %s %s is rolling", k.WorkloadKind, k.WorkloadName)
		}
	}
	observed, _, _, err = cl.ConfigMapData(ctx, k.Namespace, k.ConfigMap)
	return result, maps.Clone(observed), err
}

// ObserveConfig reads what the cluster holds for a place, for the drift check.
func (a *Agent) ObserveConfig(ctx context.Context, j *appconfig.Job) (map[string]string, error) {
	k := j.Spec.Kubernetes
	if k == nil {
		return nil, fmt.Errorf("not a Kubernetes delivery")
	}
	cl, t, err := a.cluster(j.Target)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if !t.ConfigAllowed(k.Namespace) {
		return nil, fmt.Errorf("this runner may not read configuration in namespace %s", k.Namespace)
	}
	data, found, _, err := cl.ConfigMapData(ctx, k.Namespace, k.ConfigMap)
	if err != nil {
		return nil, err
	}
	if !found {
		return map[string]string{}, nil
	}
	return data, nil
}

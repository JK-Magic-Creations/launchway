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

// configMapState is what is found of a ConfigMap.
type configMapState struct {
	data            map[string]string
	found           bool
	owner           string // the launchway.dev/config label ("" when Launchway did not make it)
	resourceVersion string
}

func (c *Cluster) configMap(ctx context.Context, ns, name string) (configMapState, error) {
	obj, err := c.get(ctx, configMaps, ns, name)
	if err != nil || obj == nil {
		return configMapState{}, err
	}
	u := unstructured.Unstructured{Object: obj}
	data, _, _ := unstructured.NestedStringMap(obj, "data")
	st := configMapState{data: data, found: true, resourceVersion: u.GetResourceVersion()}
	if l := u.GetLabels(); l[appconfig.ManagedLabel] == appconfig.ManagedValue {
		st.owner = l[appconfig.LabelConfig]
	}
	return st, nil
}

// ConfigMapData reads the data of a ConfigMap and whether Launchway owns it.
func (c *Cluster) ConfigMapData(ctx context.Context, ns, name string) (data map[string]string, found, owned bool, err error) {
	st, err := c.configMap(ctx, ns, name)
	return st.data, st.found, st.owner != "", err
}

// ApplyConfigMap makes the ConfigMap hold exactly these texts. A ConfigMap that
// exists and was not made for this application (it lacks the managed-by label,
// or names another application) is refused, and an update is made against the
// version that was read, so a change made meanwhile is not overwritten.
func (c *Cluster) ApplyConfigMap(ctx context.Context, ns, name, owner, hash string, texts map[string]string) error {
	st, err := c.configMap(ctx, ns, name)
	if err != nil {
		return err
	}
	if st.found && st.owner != owner {
		return fmt.Errorf("the ConfigMap %s/%s exists and was not made by Launchway for %s (it needs %s=%s and %s=%s): name another, or label it to hand it over", ns, name, owner, appconfig.ManagedLabel, appconfig.ManagedValue, appconfig.LabelConfig, owner)
	}
	data := map[string]any{}
	for k, v := range texts {
		data[k] = v
	}
	meta := map[string]any{"name": name, "namespace": ns,
		"labels":      map[string]any{appconfig.ManagedLabel: appconfig.ManagedValue, appconfig.LabelConfig: owner},
		"annotations": map[string]any{appconfig.HashAnnotation: hash}}
	if st.found {
		meta["resourceVersion"] = st.resourceVersion
	}
	obj := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta, "data": data}}
	res := c.dyn.Resource(configMaps).Namespace(ns)
	if !st.found {
		_, err = res.Create(ctx, obj, metav1.CreateOptions{FieldManager: "launchway"})
	} else {
		_, err = res.Update(ctx, obj, metav1.UpdateOptions{FieldManager: "launchway"})
	}
	switch {
	case err == nil:
		return nil
	case apierrors.IsConflict(err) || apierrors.IsAlreadyExists(err):
		return fmt.Errorf("%w: the ConfigMap %s/%s changed while it was written; it will be tried again", ErrUnavailable, ns, name)
	case apierrors.IsForbidden(err):
		return fmt.Errorf("the deploy runner may not write ConfigMaps in %s (check its RBAC and deploy.targets.<name>.config_namespaces): %v", ns, err)
	}
	return fmt.Errorf("%w: writing ConfigMap %s/%s: %v", ErrUnavailable, ns, name, err)
}

// readsConfigMap says whether a workload's pod template uses the ConfigMap: as a
// volume, or through envFrom or an environment variable. Only such a workload is
// rolled, so a delivery cannot be made to restart a workload that has nothing to
// do with the application's settings.
func readsConfigMap(obj map[string]any, name string) bool {
	spec, _, _ := unstructured.NestedMap(obj, "spec", "template", "spec")
	vols, _, _ := unstructured.NestedSlice(spec, "volumes")
	for _, v := range vols {
		if m, _ := v.(map[string]any); m != nil {
			if n, _, _ := unstructured.NestedString(m, "configMap", "name"); n == name {
				return true
			}
			if projected, _, _ := unstructured.NestedSlice(m, "projected", "sources"); projected != nil {
				for _, src := range projected {
					if sm, _ := src.(map[string]any); sm != nil {
						if n, _, _ := unstructured.NestedString(sm, "configMap", "name"); n == name {
							return true
						}
					}
				}
			}
		}
	}
	for _, key := range []string{"containers", "initContainers"} {
		cs, _, _ := unstructured.NestedSlice(spec, key)
		for _, c := range cs {
			cm, _ := c.(map[string]any)
			if cm == nil {
				continue
			}
			from, _, _ := unstructured.NestedSlice(cm, "envFrom")
			for _, f := range from {
				if fm, _ := f.(map[string]any); fm != nil {
					if n, _, _ := unstructured.NestedString(fm, "configMapRef", "name"); n == name {
						return true
					}
				}
			}
			env, _, _ := unstructured.NestedSlice(cm, "env")
			for _, e := range env {
				if em, _ := e.(map[string]any); em != nil {
					if n, _, _ := unstructured.NestedString(em, "valueFrom", "configMapKeyRef", "name"); n == name {
						return true
					}
				}
			}
		}
	}
	return false
}

// RollWorkload (only if the workload uses the ConfigMap) puts the settings' hash on a workload's pod template. The
// workload's own strategy then replaces its pods; a workload already on this
// hash is left alone. It reports whether it changed the workload.
func (c *Cluster) RollWorkload(ctx context.Context, ns, kind, name, configMap, hash string) (bool, error) {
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
	if !readsConfigMap(obj, configMap) {
		return false, fmt.Errorf("%s %s/%s does not use the ConfigMap %s (as a volume, envFrom or an environment variable), so Launchway will not restart it", kind, ns, name, configMap)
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
		rolled, err := cl.RollWorkload(ctx, k.Namespace, k.WorkloadKind, k.WorkloadName, k.ConfigMap, j.Hash)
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

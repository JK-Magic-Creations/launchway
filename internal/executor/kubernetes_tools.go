package executor

import (
	"context"
	"errors"
	corev1 "k8s.io/api/core/v1"
	"sort"
	"strings"
)

// SetTools makes the Station place tools in each step's container. It
// refuses pod: per-run: a run's pod outlives its steps, so a step's processes
// (and what a helper started) could survive the step, and a step could leave
// something behind for the next one. A step's own pod is deleted when the
// step ends, with every process in it.
func (k *Kubernetes) SetTools(t *Tools) error {
	if t != nil && !k.perStep() {
		return errors.New("kubernetes: tools need pod: per-step; with pod: per-run a step's processes outlive the step in the run's pod")
	}
	k.tools = t
	return nil
}

// placeTools puts the Station's tools into ToolsMount in the pod, mode 0555,
// through upload: once for each pod, because a step's pod is its own.
func (k *Kubernetes) placeTools(ctx context.Context, pod string) error {
	files, err := k.tools.files()
	if err != nil {
		return err
	}
	var chmod []string
	for n := range files {
		chmod = append(chmod, shellQuote(ToolsMount+"/"+n))
	}
	sort.Strings(chmod)
	return k.uploadMode(ctx, pod, ToolsMount, files, toolMode, "chmod 0555 "+strings.Join(chmod, " "))
}

// The tools have a volume of their own, over /launchway/bin: the workspace helper writes it, the step's
// container only reads it, and a service container (a third party's image, running before the tools are
// placed) does not have it.
const toolsVolume = "tools"

func toolsVolumeSource() corev1.Volume {
	return corev1.Volume{Name: toolsVolume, VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{Medium: corev1.StorageMediumMemory}}}
}

func toolsMount(readOnly bool) corev1.VolumeMount {
	return corev1.VolumeMount{Name: toolsVolume, MountPath: ToolsMount, ReadOnly: readOnly}
}

// stepVolume is the volume of the step's own files in a pod (script, environment, outputs, and the tools).
const stepVolume = "launchway"

// serviceMounts are the mounts of a service container: those of the pod but the step's own volume.
func serviceMounts(all []corev1.VolumeMount) []corev1.VolumeMount {
	var out []corev1.VolumeMount
	for _, m := range all {
		if m.Name != stepVolume {
			out = append(out, m)
		}
	}
	return out
}

package executor

import (
	"context"
	"errors"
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

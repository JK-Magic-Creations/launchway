package argocd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/deploy/inspect"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

// Interactive sessions for the server (see internal/engine/access_sessions.go):
// a shell, a debug container, a port. Each is allowed by this runner's own
// settings first (everything is off unless the target says so), and only
// pods of the delivery's tree are reached.

// SessionRequest is what the server sends a runner to start a session.
type SessionRequest = inspect.SessionRequest

// Bounds on what one session asks.
const (
	maxCommandArgs = 32
	maxArgLen      = 1024
)

func (c *Cluster) podAccess() (inspect.PodAccess, error) {
	if c.Pods != nil {
		return c.Pods, nil
	}
	if c.cfg == nil {
		return nil, errors.New("this cluster connection cannot open sessions")
	}
	pa, err := inspect.NewClientPodAccess(c.cfg)
	if err != nil {
		return nil, err
	}
	c.Pods = pa
	return pa, nil
}

// allowSession says why a session kind is off for this Airfield, or "".
func allowSession(name string, t Target, kind string) string {
	in := t.Inspect
	switch {
	case !in.Read:
		return fmt.Sprintf("looking into deliveries is off for environment %s: set deploy.targets.%s.inspect.read: true", name, name)
	case kind == engine.InspectExec && !in.Exec:
		return "shells are off for this environment: set inspect.exec: true in this deploy runner's target (and the chart value delivery.deployRunner.rbac.inspect.exec)"
	case kind == engine.InspectForward && !in.Forward:
		return "opening a pod's port is off for this environment: set inspect.forward: true in this deploy runner's target (and the chart value delivery.deployRunner.rbac.inspect.forward)"
	case kind == engine.InspectDebug && !in.Debug:
		return "debug containers are off for this environment: set inspect.debug: true and inspect.debug_images in this deploy runner's target (and the chart value delivery.deployRunner.rbac.inspect.debug)"
	case kind == engine.InspectDebug && len(in.DebugImages) == 0:
		return "no debug image is allowed for this environment: list the images in inspect.debug_images"
	}
	return ""
}

// Session carries out an interactive session until it ends. relay is the
// runner's end of the server's relay; the result is a JSON summary of how
// it ended.
func (a *Agent) Session(ctx context.Context, j *engine.InspectJob, relay inspect.Relay) (string, error) {
	cl, t, err := a.cluster(j.Target)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if !t.AppAllowed(j.Project, j.Application) {
		return "", fmt.Errorf("this runner may not act on application %s for project %s", j.Application, j.Project)
	}
	if why := allowSession(j.Target, t, j.Kind); why != "" {
		return "", errors.New(why)
	}
	var req SessionRequest
	if err := json.Unmarshal(j.Params, &req); err != nil {
		return "", err
	}
	tree, _, err := a.inspectTree(ctx, cl, t, j)
	if err != nil {
		return "", err
	}
	pod, err := tree.PodNamed(req.Pod)
	if err != nil {
		return "", err
	}
	spec, err := sessionSpec(j.Kind, req, pod, t.Inspect.DebugImages, t.Inspect.DebugAsRoot)
	if err != nil {
		return "", err
	}
	pa, err := cl.podAccess()
	if err != nil {
		return "", err
	}
	end, err := inspect.RunSession(ctx, pa, relay, spec)
	out, _ := json.Marshal(end)
	return string(out), err
}

// sessionSpec checks a request against the pod and the Airfield's limits.
func sessionSpec(kind string, req SessionRequest, pod *inspect.Node, images []string, asRoot bool) (inspect.SessionSpec, error) {
	spec := inspect.SessionSpec{Kind: kind, Namespace: pod.Namespace, Pod: pod.Name, TTY: req.TTY, ReadOnly: req.ReadOnly, Cols: req.Cols, Rows: req.Rows,
		Idle: time.Duration(req.IdleSeconds) * time.Second, Max: time.Duration(req.MaxSeconds) * time.Second, MaxBytes: req.MaxBytes}
	if req.ReadOnly && (len(req.Command) > 0 || kind == engine.InspectDebug) {
		// A command can do anything on its own, typed input or none: watching
		// only means the default shell with nothing to read, never a command
		// and never a debug container.
		return spec, errors.New("a read-only session runs the default shell only: no command, no debug container")
	}
	if len(req.Command) > maxCommandArgs {
		return spec, fmt.Errorf("a command has at most %d words", maxCommandArgs)
	}
	for _, w := range req.Command {
		if len(w) > maxArgLen {
			return spec, errors.New("a word of the command is too long")
		}
	}
	spec.Command = req.Command
	if len(spec.Command) == 0 {
		spec.Command = []string{"/bin/sh"}
	}
	names := map[string]bool{}
	first := ""
	for _, c := range pod.Containers {
		if !c.Init {
			names[c.Name] = true
			if first == "" {
				first = c.Name
			}
		}
	}
	switch kind {
	case engine.InspectExec:
		spec.Container = req.Container
		if spec.Container == "" {
			spec.Container = first
		}
		if !names[spec.Container] {
			return spec, fmt.Errorf("pod %s has no running container %q", pod.Name, spec.Container)
		}
	case engine.InspectDebug:
		spec.Target = req.Container
		if spec.Target == "" {
			spec.Target = first
		}
		if !names[spec.Target] {
			return spec, fmt.Errorf("pod %s has no container %q to debug", pod.Name, spec.Target)
		}
		if !slices.Contains(images, req.Image) {
			return spec, fmt.Errorf("the image %q is not one this environment allows for debug containers", req.Image)
		}
		if !strings.Contains(req.Image, "@sha256:") {
			return spec, fmt.Errorf("the image %q is not pinned by digest (name@sha256:...): pin it in inspect.debug_images", req.Image)
		}
		spec.Image, spec.AsRoot = req.Image, asRoot
	case engine.InspectForward:
		spec.Port, spec.Mode = req.Port, req.Mode
		if spec.Mode == "" {
			spec.Mode = "http"
		}
		if spec.Mode != "http" && spec.Mode != "tcp" {
			return spec, errors.New("a forward is http or tcp")
		}
		if spec.Port < 1 || spec.Port > 65535 {
			return spec, fmt.Errorf("port %d is not a port", spec.Port)
		}
	default:
		return spec, fmt.Errorf("unknown session kind %q", kind)
	}
	return spec, nil
}

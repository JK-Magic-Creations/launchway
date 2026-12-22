package container

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// A step must not get what the machine it runs on may do in its cloud: the instance metadata service gives the machine's role to whoever
// asks from the machine's network, a container's included. A hop limit on the service does not help where the runtime sends from the
// host's own network stack, as rootless Podman does. So the step joins the network of a holder container that has made the metadata
// addresses unreachable first: the holder runs the Station's own program, which adds the routes, gives up every capability it had (it leaves user 0, which needs the two to change user) and
// waits. The step has no capability, so it cannot take a route away. A step whose holder does not say the routes are there does not run.

const (
	// labelGuard marks a holder, which is removed after the step that shares its network.
	labelGuard = "launchway.station.guard"
	// guardPath is where the Station's program is in the holder.
	guardPath = "/launchway-guard"
	// GuardReady is the line the holder writes when the routes are there.
	GuardReady = "launchway-guard: ready"
	// guardWait bounds the start of a holder, to its ready line.
	guardWait = stopWait
	// guardMemory and guardPids are a holder's limits: it sets a few routes and sleeps.
	guardMemory = 64 << 20
	guardPids   = 64
	guardSaid   = 1024
)

// ErrGuard: the holder that keeps a step from the metadata service could not be had, so the step was not started.
var ErrGuard = errors.New("container: the step was not started, as it could not be kept from the machine's cloud metadata service (--block-metadata)")

// guard makes and starts the holder of a step and waits for it to say its routes are there. It returns the holder's id whenever one was
// made, also with an error, so the caller removes it.
func (e *Executor) guard(ctx context.Context, s agent.Step) (string, error) {
	body := map[string]any{
		"Image":      s.Image,
		"Entrypoint": []string{guardPath},
		"Cmd":        []string{"netguard"},
		"User":       "0:0",
		"Labels":     map[string]string{labelWorkspace: s.Workspace, labelGuard: "true"},
		"HostConfig": map[string]any{
			"Binds":          []string{e.cfg.GuardProgram + ":" + guardPath + ":ro"},
			"Memory":         int64(guardMemory),
			"PidsLimit":      int64(guardPids),
			"CapDrop":        []string{"ALL"},
			"CapAdd":         []string{"NET_ADMIN", "SETUID", "SETGID"},
			"SecurityOpt":    []string{"no-new-privileges", "label=disable"},
			"ReadonlyRootfs": true,
			"NetworkMode":    "bridge",
			"LogConfig":      logConfig{Type: noLogs},
		},
	}
	var made struct {
		ID string `json:"Id"`
	}
	if err := e.call(ctx, http.MethodPost, "/containers/create", nil, body, &made); err != nil {
		return "", fmt.Errorf("%w: %w", ErrGuard, err)
	}
	if made.ID == "" {
		return "", fmt.Errorf("%w: the runtime gave no container id", ErrGuard)
	}
	if err := e.startGuard(ctx, made.ID); err != nil {
		return made.ID, fmt.Errorf("%w: %w", ErrGuard, err)
	}
	return made.ID, nil
}

func (e *Executor) startGuard(ctx context.Context, id string) (err error) {
	within, cancel := context.WithTimeout(ctx, guardWait)
	defer cancel()
	// The stream is joined before the start, so the line cannot be missed.
	resp, err := openWith(within, e.streams, http.MethodPost, "/containers/"+id+"/attach",
		url.Values{"stream": {"1"}, "stdout": {"1"}, "stderr": {"1"}}, nil)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if err := e.call(within, http.MethodPost, "/containers/"+id+"/start", nil, nil, nil); err != nil {
		return err
	}
	said := &readiness{}
	err = demux(resp.Body, said, said)
	if said.ready {
		return nil
	}
	return errors.Join(fmt.Errorf("the holder ended without its routes: %q. The Station's program (%s) must be a static one that the container runtime can mount", said.text, filepath.Base(e.cfg.GuardProgram)), err)
}

// readiness keeps the start of what a holder says, and ends the read at its ready line.
type readiness struct {
	text  []byte
	ready bool
}

// errHeard ends the read of a holder's output once it has said it is ready.
var errHeard = errors.New("container: the holder is ready")

func (r *readiness) Write(p []byte) (int, error) {
	r.text = append(r.text, p[:min(len(p), guardSaid-len(r.text))]...)
	if bytes.Contains(r.text, []byte(GuardReady+"\n")) {
		r.ready = true
		return 0, errHeard
	}
	return len(p), nil
}

// guardsLast puts the holders after the containers that share their networks: a holder cannot be removed before them.
func guardsLast(list []listed) []string {
	slices.SortStableFunc(list, func(a, b listed) int {
		return cmp.Compare(a.Labels[labelGuard], b.Labels[labelGuard])
	})
	ids := make([]string, 0, len(list))
	for _, c := range list {
		ids = append(ids, c.ID)
	}
	return ids
}

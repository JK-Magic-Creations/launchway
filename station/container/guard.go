package container

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// A step must not get what the machine it runs on may do in its cloud: the instance metadata service gives the machine's role to whoever
// asks from the machine's network, a container's included. A hop limit on the service does not help where the runtime sends from the
// host's own network stack, as rootless Podman does. So the step joins the network of a holder container that has made the metadata
// addresses unreachable first, and that lets nobody outside connect to the step or its services: they reach each other on localhost, no port
// is published, and a check of a service runs in its container. So steps are kept apart whatever firewall the runtime uses (network.go says
// what the runtime does by itself). The holder's image is made by the Station from its own program and nothing else, never from the step's:
// an image says what runs in its containers (a health check, a volume over a path), and the holder may change the network. The program
// sets a packet filter and routes, gives up every capability it had (it leaves user 0, which needs two more to change user) and waits.
// A step has no capability over that network, so it cannot take them away. A step whose holder does not say it is ready, or is not
// running once the step has started, does not run. Podman starts a holder that has died again when a container joins it, with a network that
// has no rules yet, so for that moment the container can run before they are set, until the check after its start ends it.

const (
	// labelGuard marks a holder, which is removed after the step that shares its network.
	labelGuard = "launchway.station.guard"
	// guardPath is the Station's program in the holder's image, and guardImageName where the image is kept.
	guardPath      = "/launchway-guard"
	guardImageName = "localhost/launchway-guard"
	// GuardReady is the line the holder writes when the routes are there.
	GuardReady = GuardVoice + "ready"
	// GuardVoice begins every line the program says as a holder, so what it says is told from what is said of it.
	GuardVoice = "launchway-guard: "
	// guardWait bounds the start of a holder, to its ready line.
	guardWait = stopWait
	// guardMemory and guardPids are a holder's limits: it sets its rules and sleeps.
	guardMemory = 64 << 20
	guardPids   = 64
	guardSaid   = 1024
)

// ErrCannotGuard means a holder was made and the runtime or the holder itself refused: this runtime cannot keep steps from the service.
var ErrCannotGuard = errors.New("container: a holder cannot run here")

// ErrGuard means the holder that keeps a step from the metadata service could not be had, so the step was not started.
var ErrGuard = errors.New("container: the step was not started, as it could not be kept from the machine's cloud metadata service (--block-metadata)")

// TryGuard makes one holder as a step would get it and removes it, so a Station learns at its start whether it can guard at all. An
// error that wraps ErrCannotGuard is the runtime's or the holder's own refusal; another is a runtime that did not answer.
func (e *Executor) TryGuard(ctx context.Context, workspaces string) error {
	// Labelled under the workspaces, so a trial that was not removed goes with the next Sweep.
	trial := agent.Step{Workspace: filepath.Join(workspaces, "guard-trial")}
	network := newNetworkName()
	defer func() {
		// Also after a failure: the runtime may have made it and then warned, or not answered.
		if rerr := e.removeNetwork(ctx, network); rerr != nil {
			e.cfg.Log.Warn("the network of a trial was not removed", "network", network, "error", rerr)
		}
	}()
	if err := e.makeNetwork(ctx, network, trial.Workspace); err != nil {
		return fmt.Errorf("%w: %w", ErrNetwork, err)
	}
	held, err := e.guard(ctx, trial, network)
	if held.id != "" {
		if rerr := e.remove(ctx, held.id); rerr != nil {
			e.cfg.Log.Warn("the holder of a trial was not removed", "container", held.id, "error", rerr)
		}
	}
	if err == nil {
		image, ierr := e.holderImage(ctx)
		if ierr == nil {
			ierr = e.removeOlderGuardImages(ctx, image)
		}
		if ierr != nil {
			e.cfg.Log.Warn("an older image of the holders was not removed", "error", ierr)
		}
	}
	return err
}

// removeOlderGuardImages removes the images that earlier programs of a Station made their holders from: only those under the holders'
// own name, and only those older than the one in use, so a newer Station on the same runtime keeps its own. What cannot be removed,
// an image in use for one, stays.
func (e *Executor) removeOlderGuardImages(ctx context.Context, current string) error {
	var images []struct {
		ID       string   `json:"Id"`
		RepoTags []string `json:"RepoTags"`
		Created  int64    `json:"Created"`
	}
	filters := url.Values{"filters": {`{"reference":["` + guardImageName + `"]}`}}
	if err := e.call(ctx, http.MethodGet, "/images/json", filters, nil, &images); err != nil {
		return err
	}
	var made int64
	for _, img := range images {
		if img.ID == current {
			made = img.Created
		}
	}
	var errs []error
	for _, img := range images {
		if img.ID == current || img.Created >= made {
			continue
		}
		for _, tag := range img.RepoTags {
			if name, ok := strings.CutPrefix(tag, guardImageName+":"); ok {
				errs = append(errs, e.call(ctx, http.MethodDelete, "/images/"+url.PathEscape(guardImageName+":"+name), nil, nil, nil))
			}
		}
	}
	return errors.Join(errs...)
}

// holder is a holder that said it is ready, and when it was started.
type holder struct{ id, started string }

// holderImage is the id of the image of the holders, made once from the Station's program. The id is used, not the name, so nothing
// that takes the name later is run.
func (e *Executor) holderImage(ctx context.Context) (string, error) {
	e.guardMu.Lock()
	defer e.guardMu.Unlock()
	if e.guardImage != "" {
		return e.guardImage, nil
	}
	archive, tag, err := rootArchive(cmp.Or(e.cfg.GuardProgram, e.cfg.SandboxProgram))
	if err != nil {
		return "", err
	}
	resp, err := e.open(ctx, http.MethodPost, "/images/create", url.Values{"fromSrc": {"-"}, "repo": {guardImageName}, "tag": {tag}}, tarBody(archive))
	if err != nil {
		return "", err
	}
	if err := errors.Join(readPull(resp.Body), resp.Body.Close()); err != nil {
		return "", err
	}
	var img struct {
		ID string `json:"Id"`
	}
	if err := e.call(ctx, http.MethodGet, "/images/"+url.PathEscape(guardImageName+":"+tag)+"/json", nil, nil, &img); err != nil {
		return "", err
	}
	if img.ID == "" {
		return "", errors.New("the runtime gave no id for the holder's image")
	}
	e.guardImage = img.ID
	return img.ID, nil
}

// forgetHolderImage makes the next holder import its image again: somebody removed it.
func (e *Executor) forgetHolderImage() {
	e.guardMu.Lock()
	defer e.guardMu.Unlock()
	e.guardImage = ""
}

// rootArchive is a root filesystem of the program alone (and an empty /etc for the runtime's resolver files), and a tag of its content.
func rootArchive(program string) ([]byte, string, error) {
	raw, err := os.ReadFile(filepath.Clean(program))
	if err != nil {
		return nil, "", fmt.Errorf("the Station's own program could not be read: %w", err)
	}
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	err = errors.Join(
		w.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "etc/", Mode: 0o755}),
		w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: guardPath[1:], Mode: 0o755, Size: int64(len(raw))}),
	)
	_, werr := w.Write(raw)
	if closed := errors.Join(err, werr, w.Close()); closed != nil {
		return nil, "", closed
	}
	sum := sha256.Sum256(raw)
	return out.Bytes(), hex.EncodeToString(sum[:8]), nil
}

// guard makes and starts the holder of a step and waits for it to say it is ready. It returns the holder whenever one was made, also
// with an error, so the caller removes it.
func (e *Executor) guard(ctx context.Context, s agent.Step, network string) (holder, error) {
	var made struct {
		ID string `json:"Id"`
	}
	for again := false; ; again = true {
		image, err := e.holderImage(ctx)
		if err != nil {
			return holder{}, fmt.Errorf("%w: %w", ErrGuard, err)
		}
		err = e.call(ctx, http.MethodPost, "/containers/create", nil, e.holderConfig(image, s.Workspace, network), &made)
		if isStatus(err, http.StatusNotFound) && !again {
			e.forgetHolderImage()
			continue
		}
		if err != nil {
			return holder{}, fmt.Errorf("%w: %w", ErrGuard, cannot(err))
		}
		break
	}
	if made.ID == "" {
		return holder{}, fmt.Errorf("%w: the runtime gave no container id", ErrGuard)
	}
	h := holder{id: made.ID}
	if err := e.startGuard(ctx, made.ID); err != nil {
		return h, fmt.Errorf("%w: %w", ErrGuard, err)
	}
	started, running, err := e.state(ctx, made.ID)
	if err != nil {
		return h, fmt.Errorf("%w: the holder could not be looked at: %w", ErrGuard, err)
	}
	if !running {
		return h, fmt.Errorf("%w: the holder did not stay", ErrGuard)
	}
	h.started = started
	return h, nil
}

// cannot marks the runtime's own refusal.
func cannot(err error) error {
	var r *refusal
	if errors.As(err, &r) {
		return fmt.Errorf("%w: %w", ErrCannotGuard, err)
	}
	return err
}

// stillGuarding says the holder that was made ready is the one running now.
func (e *Executor) stillGuarding(ctx context.Context, h holder) error {
	started, running, err := e.state(ctx, h.id)
	if err == nil && running && started == h.started {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: the holder could not be looked at: %w", ErrGuard, err)
	}
	return fmt.Errorf("%w: the holder stopped or was started again as the step started", ErrGuard)
}

func (e *Executor) state(ctx context.Context, id string) (started string, running bool, err error) {
	var c struct {
		State struct {
			Running   bool   `json:"Running"`
			StartedAt string `json:"StartedAt"`
		} `json:"State"`
	}
	err = e.call(ctx, http.MethodGet, "/containers/"+id+"/json", nil, nil, &c)
	return c.State.StartedAt, c.State.Running, err
}

func (*Executor) holderConfig(image, workspace, network string) map[string]any {
	return map[string]any{
		"Image":       image,
		"Entrypoint":  []string{guardPath},
		"Cmd":         []string{"netguard"},
		"User":        "0:0",
		"Healthcheck": map[string]any{"Test": []string{"NONE"}},
		"Labels":      map[string]string{labelWorkspace: workspace, labelGuard: "true"},
		"HostConfig": map[string]any{
			"Memory":         int64(guardMemory),
			"PidsLimit":      int64(guardPids),
			"CapDrop":        []string{"ALL"},
			"CapAdd":         []string{"NET_ADMIN", "SETUID", "SETGID"},
			"SecurityOpt":    []string{"no-new-privileges", "label=disable"},
			"ReadonlyRootfs": true,
			"NetworkMode":    network,
			"LogConfig":      logConfig{Type: noLogs},
		},
	}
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
	if serr := e.call(within, http.MethodPost, "/containers/"+id+"/start", nil, nil, nil); serr != nil {
		return cannot(serr)
	}
	said := &readiness{}
	err = demux(resp.Body, said, said)
	if said.ready {
		return nil
	}
	// Only a holder that ended and said why shows that none can run here. A wait that ran out, a stream that broke and an end with nothing
	// said can each be a passing fault, after which the guard must still be on.
	if err = errors.Join(err, within.Err()); err != nil {
		return fmt.Errorf("the holder was not heard to be ready: %q: %w", said.text, err)
	}
	if len(said.text) == 0 {
		return errors.New("the holder ended without a word")
	}
	if why, ok := bytes.CutPrefix(said.text, []byte(GuardVoice)); ok {
		return fmt.Errorf("%w: %s", ErrCannotGuard, bytes.TrimSpace(why))
	}
	return fmt.Errorf("%w: it ended without saying it is ready: %q. The Station's program must be a static one", ErrCannotGuard, said.text)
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

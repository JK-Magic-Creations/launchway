package container

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// besideBytes bounds what is read of a check's output and of a service's last lines.
const besideBytes = 64 << 10

// size is what a container is given.
type size struct {
	memory   int64
	nanoCPUs int64
}

// sizeOf is the size of the step's container: what the step asks for, or the operator's for what it does not say.
func (e *Executor) sizeOf(s agent.Step) size {
	out := size{memory: e.cfg.MemoryBytes, nanoCPUs: int64(e.cfg.CPUs * 1e9)}
	if m := s.Size.MemoryLimit(); m > 0 {
		out.memory = max(m, minMemory)
	}
	if c := s.Size.CPULimit(); c > 0 || len(s.Services) > 0 {
		out.nanoCPUs = e.share(s).Step * 1e6
	}
	return out
}

// share is how the CPUs are divided between the step and its services.
func (e *Executor) share(s agent.Step) agent.Share { return e.most().Share(s, int64(e.cfg.CPUs*1000)) }

// most is the most a step may ask for here.
func (e *Executor) most() agent.Most {
	return agent.Most{MemoryBytes: e.cfg.MaxMemoryBytes, CPUMillis: int64(e.cfg.MaxCPUs * 1000), ServicesMemoryBytes: e.cfg.ServicesMemoryBytes}
}

// beside is what runs beside a step's container: the step's network (network.go), the holder that guards it, if one does, and the containers of
// its services. All share one network namespace, the holder's when there is one and else the first service's, which the step joins: what
// listens on localhost in one is there for all. The services are made with the step's label, so what removes the step's containers removes them.
type beside struct {
	e     *Executor
	held  holder
	net   string
	names []string
	ids   map[string]string
}

// fence makes the step's network, and its holder when the Station guards it, and gives how to remove them, which is to be called whatever it
// returns. It comes before any other container of the step.
func (b *beside) fence(ctx, sctx context.Context, s agent.Step) (release func(), err error) {
	b.net = newNetworkName()
	release = func() {
		defer func() {
			// By name, so that a network the runtime made without answering goes too.
			if rerr := b.e.removeNetwork(ctx, b.net); rerr != nil {
				b.e.cfg.Log.Warn("the network of a step was not removed", "network", b.net, "error", rerr)
			}
		}()
		if id := b.held.id; id != "" {
			if rerr := b.e.remove(ctx, id); rerr != nil {
				b.e.cfg.Log.Warn("the holder of a step was not removed", "container", id, "error", rerr)
			}
		}
	}
	// Under ctx: a Cancel must not cut off the request that makes the network, which the runtime could then finish after the removal.
	if err = b.e.makeNetwork(ctx, b.net, s.Workspace); err != nil {
		return release, fmt.Errorf("%w: %w", ErrNetwork, err)
	}
	if b.e.cfg.GuardProgram != "" {
		b.held, err = b.e.guard(sctx, s, b.net)
	}
	return release, err
}

// guarded says the holder that was made ready still runs, after a container of the step has joined its network and started.
func (b *beside) guarded(ctx context.Context) error {
	if b.held.id == "" {
		return nil
	}
	return b.e.stillGuarding(ctx, b.held)
}

// network is what the next container of the step joins: the holder's namespace, else that of the first service, or the step's network itself
// when there is neither.
func (b *beside) network() string {
	if b.held.id != "" {
		return "container:" + b.held.id
	}
	if len(b.names) == 0 {
		return b.net
	}
	return "container:" + b.ids[b.names[0]]
}

// start makes and starts the services and waits until each is ready.
func (b *beside) start(ctx context.Context, log io.Writer, s agent.Step) error {
	cpus := b.e.share(s).Services
	for i, v := range s.Services {
		id, err := b.e.create(ctx, b.e.serviceBody(s, v, cpus[i], b.network()))
		if err != nil {
			return b.why(ctx, log, s, v.Name, err)
		}
		b.names = append(b.names, v.Name)
		b.ids[v.Name] = id
		if err := b.e.call(ctx, http.MethodPost, "/containers/"+id+"/start", nil, nil, nil); err != nil {
			return b.why(ctx, log, s, v.Name, err)
		}
		if err := b.guarded(ctx); err != nil {
			return err
		}
	}
	return agent.AwaitServices(ctx, log, s.Services, b)
}

// why is the error of a service, or of the step when no name is given, that could not be started. The usual reason is that the first one, whose network it joins, has ended: that
// one is then named with its last lines.
func (b *beside) why(ctx context.Context, log io.Writer, s agent.Step, name string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(b.names) > 0 && b.names[0] != name {
		if over, _, eerr := b.Ended(ctx, b.names[0]); eerr == nil && over {
			return agent.AwaitServices(ctx, log, s.Services[:1], b)
		}
	}
	if name == "" {
		return err
	}
	return &agent.ServiceError{Service: name, Why: "could not be started", Err: err}
}

// remove removes the services, the first last, as the others are on its network.
func (b *beside) remove(ctx context.Context) error {
	var errs []error
	for _, name := range slices.Backward(b.names) {
		if err := b.e.remove(ctx, b.ids[name]); err != nil && !isStatus(err, http.StatusNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// serviceBody is the container of a service. It is held as a step is, but for two things an ordinary database image needs: it may write to
// its own file system, which goes with it, and it starts as the image says, with the few rights over files and users that let an image that
// starts as root hand over to a user of its own. It sees neither the workspace nor anything else of the host.
func (*Executor) serviceBody(s agent.Step, v agent.Service, cpuMillis int64, network string) containerBody {
	return containerBody{
		Image:  v.Image,
		Cmd:    v.Command,
		Env:    append([]string{}, v.Env...),
		Labels: map[string]string{labelWorkspace: s.Workspace, labelService: v.Name},
		HostConfig: hostConfig{
			Memory:      max(v.Memory(), minMemory),
			NanoCpus:    cpuMillis * 1e6,
			PidsLimit:   pids,
			CapDrop:     []string{"ALL"},
			CapAdd:      []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "SETGID", "SETUID"},
			SecurityOpt: []string{"no-new-privileges"},
			NetworkMode: network,
			Tmpfs:       map[string]string{"/tmp": tmpfs},
			// The runtime keeps its output, of which the last lines are read when it does not start (Tail), in a file that is removed with it.
			LogConfig: logConfig{Type: fileLogs, Config: map[string]string{"max-size": "1m"}},
		},
	}
}

// Check runs a command in the service's container, which is on the network of every other.
func (b *beside) Check(ctx context.Context, service string, _ bool, command []string) (exit int, said string, err error) {
	exec, resp, _, err := b.e.startExec(ctx, b.ids[service], command)
	if err != nil {
		return 0, "", err
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, besideBytes))
	if err = errors.Join(err, resp.Body.Close()); err != nil {
		return 0, "", err
	}
	var done struct {
		ExitCode int `json:"ExitCode"`
	}
	if err = b.e.call(ctx, http.MethodGet, "/exec/"+exec+"/json", nil, nil, &done); err != nil {
		return 0, "", err
	}
	return done.ExitCode, plain(out), nil
}

// Ended says whether the service's container has ended.
func (b *beside) Ended(ctx context.Context, service string) (over bool, how string, err error) {
	var is struct {
		State struct {
			Status    string `json:"Status"`
			ExitCode  int    `json:"ExitCode"`
			OOMKilled bool   `json:"OOMKilled"`
		} `json:"State"`
	}
	if err := b.e.call(ctx, http.MethodGet, "/containers/"+b.ids[service]+"/json", nil, nil, &is); err != nil {
		return false, "", err
	}
	how = "exit " + strconv.Itoa(is.State.ExitCode)
	if is.State.OOMKilled {
		how += ", out of memory: give it more with memory:"
	}
	return hasStopped(is.State.Status), how, nil
}

// hasStopped says whether a container's status is one of a container that ran and has ended.
func hasStopped(status string) bool {
	return status == "exited" || status == "stopped" || status == "dead"
}

// Tail is the last lines the service wrote.
func (b *beside) Tail(ctx context.Context, service string, lines int) (string, error) {
	q := url.Values{"stdout": {"1"}, "stderr": {"1"}, "tail": {strconv.Itoa(lines)}}
	resp, err := b.e.open(ctx, http.MethodGet, "/containers/"+b.ids[service]+"/logs", q, nil)
	if err != nil {
		return "", err
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, besideBytes))
	return plain(out), errors.Join(err, resp.Body.Close())
}

// plain is the text in frames of a container's output (see demux), of both streams in the order they were written. What is not in frames is
// text already; a last frame that was cut keeps what there is of it.
func plain(raw []byte) string {
	var out bytes.Buffer
	for rest := raw; len(rest) > 0; {
		if len(rest) < 8 || rest[0] > 2 || rest[1] != 0 || rest[2] != 0 || rest[3] != 0 {
			out.Write(rest)
			break
		}
		n := min(int(binary.BigEndian.Uint32(rest[4:8])), len(rest)-8)
		out.Write(rest[8 : 8+n])
		rest = rest[8+n:]
	}
	return out.String()
}

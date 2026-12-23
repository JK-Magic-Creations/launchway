package container

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// Ended is what Run does with the copy of the output once the container ended with out.
func Ended(ctx context.Context, e *Executor, output *spawn.Task, out agent.Outcome, stderr io.Writer) (agent.Outcome, error) {
	return e.ended(ctx, output, out, stderr, 0)
}

// CountOf is how many containers of the step the runtime has.
func CountOf(ctx context.Context, e *Executor, s agent.Step) (int, error) {
	ids, err := e.containersOf(ctx, s)
	return len(ids), err
}

// SetRoom has the executor read the free room of its disks from room.
func SetRoom(e *Executor, room func(dir string) (Room, error)) { e.room = room }

// NamesOf is the names and the short ids of the step's containers, by which a runtime's own name service could know them.
func NamesOf(t *testing.T, e *Executor, s agent.Step) []string {
	t.Helper()
	filters := url.Values{"filters": {`{"label":["` + labelWorkspace + "=" + s.Workspace + `"]}`}}
	var list []struct {
		ID    string   `json:"Id"`
		Names []string `json:"Names"`
	}
	if err := e.call(t.Context(), http.MethodGet, "/containers/json", filters, nil, &list); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range list {
		names = append(names, c.ID[:min(12, len(c.ID))])
		for _, n := range c.Names {
			names = append(names, strings.TrimPrefix(n, "/"))
		}
	}
	return names
}

// Other is a container that is no step, on the runtime's default network, listening on port 7777.
type Other struct {
	Address string
	e       *Executor
	id      string
}

// Bystander starts one from the image, and removes it when the test ends.
func Bystander(t *testing.T, e *Executor, image string) Other {
	t.Helper()
	return On(t, e, image, "bridge", "nc", "-lk", "-p", "7777", "-e", "echo", "bystander")
}

// NetworkOf is the name of the step's network.
func NetworkOf(t *testing.T, e *Executor, s agent.Step) string {
	t.Helper()
	filters := url.Values{"filters": {`{"label":["` + labelWorkspace + "=" + s.Workspace + `"]}`}}
	var list []struct {
		Name string `json:"Name"`
	}
	if err := e.call(t.Context(), http.MethodGet, "/networks", filters, nil, &list); err != nil || len(list) != 1 {
		t.Fatalf("the networks of a step: %v, %v", list, err)
	}
	return list[0].Name
}

// On starts a container that is no step on the network named, with the command, and removes it when the test ends or Remove is called.
func On(t *testing.T, e *Executor, image, network string, command ...string) Other {
	t.Helper()
	id, err := e.create(t.Context(), containerBody{Image: image, Cmd: command, Env: []string{},
		Labels: map[string]string{}, HostConfig: hostConfig{Memory: 32 << 20, NetworkMode: network, SecurityOpt: []string{}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// The test's own context has ended by now.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if rerr := e.remove(ctx, id); rerr != nil && !isStatus(rerr, http.StatusNotFound) {
			t.Error(rerr)
		}
	})
	if err = e.start(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	var is struct {
		NetworkSettings struct {
			Networks map[string]struct {
				IPAddress string `json:"IPAddress"`
			} `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	if err = e.call(t.Context(), http.MethodGet, "/containers/"+id+"/json", nil, nil, &is); err != nil {
		t.Fatal(err)
	}
	for _, n := range is.NetworkSettings.Networks {
		if n.IPAddress != "" {
			return Other{Address: n.IPAddress, e: e, id: id}
		}
	}
	t.Fatalf("the runtime gave no address for %s", id)
	return Other{}
}

// Dial is what the bystander hears from port 7777 of the address.
func (o Other) Dial(t *testing.T, address string) string {
	t.Helper()
	return o.Run(t, "sh", "-c", "nc -w 3 "+address+" 7777 < /dev/null")
}

// Remove removes the container before the test ends.
func (o Other) Remove(t *testing.T) {
	t.Helper()
	if err := o.e.remove(t.Context(), o.id); err != nil {
		t.Error(err)
	}
}

// Run is what a command in the container writes.
func (o Other) Run(t *testing.T, command ...string) string {
	t.Helper()
	_, resp, _, err := o.e.startExec(t.Context(), o.id, command)
	if err != nil {
		t.Fatal(err)
	}
	said, err := io.ReadAll(io.LimitReader(resp.Body, besideBytes))
	if err = errors.Join(err, resp.Body.Close()); err != nil {
		t.Fatal(err)
	}
	return plain(said)
}

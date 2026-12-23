package container

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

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
	id, err := e.create(t.Context(), containerBody{Image: image, Cmd: []string{"nc", "-lk", "-p", "7777", "-e", "echo", "bystander"}, Env: []string{},
		Labels: map[string]string{}, HostConfig: hostConfig{Memory: 32 << 20, NetworkMode: "bridge", SecurityOpt: []string{}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if rerr := e.remove(context.WithoutCancel(t.Context()), id); rerr != nil {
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
	_, resp, _, err := o.e.startExec(t.Context(), o.id, []string{"sh", "-c", "nc -w 3 " + address + " 7777 < /dev/null"})
	if err != nil {
		t.Fatal(err)
	}
	said, err := io.ReadAll(io.LimitReader(resp.Body, besideBytes))
	if err = errors.Join(err, resp.Body.Close()); err != nil {
		t.Fatal(err)
	}
	return plain(said)
}

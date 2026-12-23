package container

import (
	"context"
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

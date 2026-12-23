package container

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// Steps that are on the machine at once, of one Station or of several, must not reach each other: one may be a pull request's, and another
// may be testing against a database with a well-known password. So each step has a bridge network of its own, which only its holder or first
// service joins, and which is removed after them. The network carries the step's workspace label, so what removes the containers left for a
// workspace removes the network too.

// networkPrefix begins the name of every step's network.
const networkPrefix = "launchway-step-"

// ErrNetwork means the runtime gave the step no network of its own, so the step was not started.
var ErrNetwork = errors.New("container: the step was not started, as the runtime did not give it a network of its own")

// newNetworkName is a name no other step has.
func newNetworkName() string { return networkPrefix + uuid.NewString() }

// makeNetwork makes the network of the step with the workspace given. Podman lets its networks reach each other unless told to isolate
// them: strict keeps this one from every other, the runtime's default one included. Docker isolates its bridge networks and does not know the
// option.
func (e *Executor) makeNetwork(ctx context.Context, name, workspace string) error {
	return e.call(ctx, http.MethodPost, "/networks/create", nil, map[string]any{
		"Name":    name,
		"Driver":  "bridge",
		"Labels":  map[string]string{labelWorkspace: workspace},
		"Options": map[string]string{"isolate": "strict"},
	}, nil)
}

// removeNetwork removes a step's network. One that is gone, or was never made, is not an error.
func (e *Executor) removeNetwork(ctx context.Context, name string) error {
	err := e.call(ctx, http.MethodDelete, "/networks/"+url.PathEscape(name), nil, nil, nil)
	if isStatus(err, http.StatusNotFound) {
		return nil
	}
	return err
}

// removeNetworks removes the networks made for the workspaces that ours accepts. It is called after their containers have been removed, as a
// network with a container on it is not removed.
func (e *Executor) removeNetworks(ctx context.Context, ours func(workspace string) bool) error {
	filters, err := json.Marshal(map[string][]string{"label": {labelWorkspace}})
	if err != nil {
		return err
	}
	var list []struct {
		Name   string            `json:"Name"`
		Labels map[string]string `json:"Labels"`
	}
	if err := e.call(ctx, http.MethodGet, "/networks", url.Values{"filters": {string(filters)}}, nil, &list); err != nil {
		return err
	}
	var errs []error
	for _, n := range list {
		if strings.HasPrefix(n.Name, networkPrefix) && ours(n.Labels[labelWorkspace]) {
			errs = append(errs, e.removeNetwork(ctx, n.Name))
		}
	}
	return errors.Join(errs...)
}

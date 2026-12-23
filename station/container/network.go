package container

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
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

// podmanNeeded is what a Podman that cannot isolate a step's network is told. Podman 4.5 and earlier refuse the option strict, and so does
// netavark before 1.7 when a container starts.
const podmanNeeded = "Podman 4.6 with netavark 1.7, or later, is needed to keep a step's network apart from others"

// makeNetwork makes the network of the step with the workspace given. Docker keeps its bridge networks apart itself. Podman does not unless
// told to (makeIsolated). A warning about the network is a failure: the runtime then made something other than what was asked for.
func (e *Executor) makeNetwork(ctx context.Context, name, workspace string) error {
	labels := map[string]string{labelWorkspace: workspace}
	if e.cfg.Runtime == "podman" {
		return e.makeIsolated(ctx, name, labels)
	}
	var made struct {
		Warning string `json:"Warning"`
	}
	err := e.call(ctx, http.MethodPost, "/networks/create", nil, map[string]any{"Name": name, "Driver": "bridge", "Labels": labels}, &made)
	switch {
	case outOfAddresses(err):
		return fmt.Errorf("%w: Docker has no addresses left for another network: %w", agent.ErrNoRoom, err)
	case err != nil:
		return err
	case made.Warning != "":
		return fmt.Errorf("the runtime warned about the network: %s", made.Warning)
	}
	return nil
}

// outOfAddresses says Docker refused a network because its address pools are used up, which ends when other networks are removed.
func outOfAddresses(err error) bool {
	var r *refusal
	return errors.As(err, &r) && (strings.Contains(r.message, "address pools have been fully subnetted") || strings.Contains(r.message, "non-overlapping IPv4 address pool"))
}

// makeIsolated makes a network with Podman's own API, as the one it shares with Docker does not take the option isolate. strict keeps the
// network from every other, the runtime's default one included; with netavark's iptables firewall only until any isolated network loses its last
// container, as all share one rule that goes with the first. There the holder keeps steps apart (guard.go). The network has no name service: a
// step finds its services on localhost. The answer is the network as made, and one that does not say strict is refused.
func (e *Executor) makeIsolated(ctx context.Context, name string, labels map[string]string) error {
	var made struct {
		Options map[string]string `json:"options"`
	}
	err := e.call(ctx, http.MethodPost, "/v4.0.0/libpod/networks/create", nil, map[string]any{
		"name":        name,
		"driver":      "bridge",
		"labels":      labels,
		"dns_enabled": false,
		"options":     map[string]string{"isolate": "strict"},
	}, &made)
	var r *refusal
	switch {
	case errors.As(err, &r) && (strings.Contains(r.message, "isolate") || strings.Contains(r.message, `"strict"`)):
		return fmt.Errorf("%s: %w", podmanNeeded, err)
	case err != nil:
		return err
	case made.Options["isolate"] != "strict":
		return fmt.Errorf("the network was made without isolation: %s", podmanNeeded)
	}
	return nil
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

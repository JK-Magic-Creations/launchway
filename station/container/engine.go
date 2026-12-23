package container

import (
	"context"
	"errors"
	"net/http"
)

// ErrPodman means the executor is set to use Docker and Podman answers at the socket, as it does where Docker's socket is a link to Podman's.
var ErrPodman = errors.New("container: the runtime is set to docker, but Podman answers at the socket: start the Station with --runtime podman")

// CheckEngine refuses a Podman that is taken for Docker: a step's network is asked of the two in different ways, and only the one for Podman
// has it isolated (network.go). It does not change over by itself, as the operator then would not know what runs the steps. An error that is not
// ErrPodman is a runtime that did not answer.
func (e *Executor) CheckEngine(ctx context.Context) error {
	if e.cfg.Runtime != "docker" {
		return nil
	}
	var version struct {
		Components []struct {
			Name string `json:"Name"`
		} `json:"Components"`
	}
	if err := e.call(ctx, http.MethodGet, "/version", nil, nil, &version); err != nil {
		return err
	}
	for _, c := range version.Components {
		if c.Name == "Podman Engine" {
			return ErrPodman
		}
	}
	return nil
}

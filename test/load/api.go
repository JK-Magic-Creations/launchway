package load

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// API is the harness's own use of the server's API: starting runs, reading
// their state, and making a join token.
type API struct {
	Server string
	Token  string // an API token; empty when the server has no sign-in (auth mode none)
	HTTP   *http.Client
}

func (a *API) do(ctx context.Context, method, path, route string, in, out any) (int, error) {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute) // a request of the harness's own never waits longer than this
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(a.Server, "/")+path, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(routeHeader, route)
	req.Header.Set("X-Launchway-CSRF", "1") // changes need it with a session, and with no sign-in at all; a token ignores it
	if a.Token != "" {
		req.Header.Set("Authorization", "Bearer "+a.Token)
	}
	resp, err := a.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("%s %s: HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return resp.StatusCode, fmt.Errorf("%s %s: %w", method, path, err)
		}
	}
	return resp.StatusCode, nil
}

// StartRun starts a run of the project at its branch and returns the run's ID.
func (a *API) StartRun(ctx context.Context, project, ref string) (string, error) {
	var run struct {
		ID string `json:"id"`
	}
	_, err := a.do(ctx, http.MethodPost, "/api/v1/projects/"+project+"/runs", "api/start-run", map[string]string{"ref": ref}, &run)
	return run.ID, err
}

// RunStatus returns the status of a run.
func (a *API) RunStatus(ctx context.Context, id string) (string, error) {
	var run struct {
		Status string `json:"status"`
	}
	_, err := a.do(ctx, http.MethodGet, "/api/v1/runs/"+id, "api/get-run", nil, &run)
	return run.Status, err
}

// JoinToken makes a join token that enrols up to uses Stations.
func (a *API) JoinToken(ctx context.Context, uses int) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	_, err := a.do(ctx, http.MethodPost, "/api/v1/runner-join-tokens", "api/join-token",
		map[string]any{"max_uses": uses, "ttl": "1h", "description": "load test"}, &out)
	return out.Token, err
}

// Healthy reports whether the server answers its health check.
func (a *API) Healthy(ctx context.Context) bool {
	code, err := a.do(ctx, http.MethodGet, "/readyz", "api/readyz", nil, nil)
	return err == nil && code == http.StatusOK
}

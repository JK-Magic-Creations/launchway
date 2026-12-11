// Package httpclient is the one place that makes an HTTP client. Every request takes a
// context, and the client sets a limit on the whole request and on each stage of the
// connection (dialling, the TLS handshake, waiting for the first byte), so no call can
// hang for ever.
package httpclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// ErrNoTimeout is returned by New when the timeout is not positive.
var ErrNoTimeout = errors.New("httpclient: a client needs a positive timeout")

// Client sends requests with a limit on the time each may take.
type Client struct {
	c *http.Client
}

// New returns a client whose requests end after timeout, however slow the server is.
func New(timeout time.Duration) (*Client, error) {
	if timeout <= 0 {
		return nil, ErrNoTimeout
	}
	stage := min(timeout, 10*time.Second)
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: stage, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   stage,
		ResponseHeaderTimeout: timeout,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConns:          100,
		ForceAttemptHTTP2:     true,
	}
	return &Client{c: &http.Client{Timeout: timeout, Transport: transport}}, nil
}

// Do sends the request with ctx. The caller closes the response body.
func (c *Client) Do(ctx context.Context, req *http.Request) (*http.Response, error) {
	resp, err := c.c.Do(req.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("http %s %s: %w", req.Method, req.URL.Redacted(), err)
	}
	return resp, nil
}

// Get sends a GET request for url with ctx. The caller closes the response body.
func (c *Client) Get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("http get: %w", err)
	}
	return c.Do(ctx, req)
}

// Post sends a POST request for url with ctx. The caller closes the response body.
func (c *Client) Post(ctx context.Context, url, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return nil, fmt.Errorf("http post: %w", err)
	}
	req.Header.Set("Content-Type", contentType)
	return c.Do(ctx, req)
}

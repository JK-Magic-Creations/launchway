package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// ErrUnreachable means the server did not answer: the connection failed, was refused by the client's own rules, or timed out.
var ErrUnreachable = errors.New("cli: the server could not be reached")

// ErrTooBig means an answer is larger than the program reads.
var ErrTooBig = errors.New("cli: the answer is larger than the program reads")

const (
	// requestTimeout is the longest one request may take.
	requestTimeout = 2 * time.Minute
	// maxAnswer is the most bytes of an answer the program reads.
	maxAnswer = 32 << 20
)

// conn is a connection to one server: its address, the client that reaches it and the token, if any.
type conn struct {
	server  string
	token   string
	version string
	client  *httpclient.Client
	debug   *slog.Logger
}

// newClient makes the client of a server the user named. The client checks the server's certificate against the system's roots. Because
// the user chose the address, including one inside their own network, no address range is refused; the limits on time and on redirects
// stay.
func newClient() (*httpclient.Client, error) {
	everywhere := []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0")}
	opts := make([]httpclient.Option, 0, len(everywhere))
	for _, p := range everywhere {
		opts = append(opts, httpclient.WithAllowedRange(httpclient.Range{Name: "the user's own server", Prefix: p}))
	}
	return httpclient.New(requestTimeout, opts...)
}

// answer is what a server said.
type answer struct {
	status int
	header http.Header
	body   []byte
}

// send makes the request and reads the whole answer, up to maxAnswer. The token goes in the Authorization header and nowhere else.
func (c *conn) send(ctx context.Context, req faces.Request) (ans answer, err error) {
	target := c.server + req.Path
	if len(req.Query) > 0 {
		target += "?" + req.Query.Encode()
	}
	var body io.Reader
	if req.Body != nil {
		body = bytes.NewReader(req.Body)
	}
	hr, err := http.NewRequestWithContext(ctx, req.Method, target, body)
	if err != nil {
		return answer{}, fmt.Errorf("cli: %w", err)
	}
	for k, v := range req.Header {
		hr.Header[k] = v
	}
	hr.Header.Set("Accept", "application/json")
	hr.Header.Set("User-Agent", "launchway-cli/"+c.version)
	hr.Header.Set("X-Launchway-Via", "cli")
	if req.Body != nil {
		hr.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		hr.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.debug != nil {
		c.debug.Info("request", slog.String("method", req.Method), slog.String("url", target), slog.Any("headers", hr.Header))
	}
	res, err := c.client.Do(ctx, hr)
	if err != nil {
		return answer{}, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	data, err := readAll(res.Body, maxAnswer)
	switch {
	case errors.Is(err, ErrTooBig):
		return answer{}, ErrTooBig
	case err != nil:
		return answer{}, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	if c.debug != nil {
		c.debug.Info("answer", slog.Int("status", res.StatusCode), slog.String("request_id", res.Header.Get("X-Request-Id")), slog.Int("bytes", len(data)))
	}
	return answer{status: res.StatusCode, header: res.Header, body: data}, nil
}

// readAll reads at most limit bytes; a longer text is ErrTooBig.
func readAll(r io.Reader, limit int) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err == nil && len(data) > limit {
		return nil, ErrTooBig
	}
	return data, err
}

// freshKey makes an Idempotency-Key: 16 random bytes, in hex.
func freshKey() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("cli: no random bytes for an idempotency key: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// addressOf is the address of a server for messages, with no credential in it.
func addressOf(server string) string {
	u, err := url.Parse(server)
	if err != nil {
		return "the server"
	}
	return u.Redacted()
}

package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/egress"
)

const maxResponse = 8 << 20

// httpJSON is a small JSON client for the providers. Every request goes through the HTTP client it is given, which
// the server makes from the egress guard, so a CMDB on an internal address is reached only if an administrator allowed it.
type httpJSON struct {
	Client  *http.Client
	Base    string
	Headers map[string]string
	User    string
	Pass    string
	Pace    func(time.Duration) time.Duration // nil: wait as asked
}

func checkBase(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", fmt.Errorf("%q is not an address: write it as https://host", raw)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("the address holds no user name, query or fragment: put credentials in the secret part of the connection")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// retryWait is how long a rate-limited answer is waited out at most, and how many times the request is made again.
const (
	maxRetries   = 3
	maxRetryWait = 30 * time.Second
)

// pause is how long to wait before the next try: what the other side asked (Retry-After, in seconds), else a doubling
// wait, never more than maxRetryWait.
func pause(h http.Header, attempt int) time.Duration {
	if n, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After"))); err == nil && n >= 0 {
		return min(time.Duration(n)*time.Second, maxRetryWait)
	}
	return min(time.Duration(1<<attempt)*time.Second, maxRetryWait)
}

// do sends the request and reads the JSON answer into out (when it is not nil). A status outside 200 to 299 is an error
// that says what the other side answered, with a credential never in it. An answer that says "too many requests" (429)
// or "try later" (503) is waited out and tried again a few times, as the other side asked.
func (c *httpJSON) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = b
	}
	target := c.Base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	for attempt := 0; ; attempt++ {
		var rd io.Reader
		if payload != nil {
			rd = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, target, rd)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/json")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range c.Headers {
			req.Header.Set(k, v)
		}
		if c.User != "" {
			req.SetBasicAuth(c.User, c.Pass)
		}
		resp, err := c.Client.Do(req) //nolint:gosec // G704: the address was checked when the connection was saved and the client is the egress guard's
		if err != nil {
			return fmt.Errorf("cannot reach the CMDB: %v", scrub(err.Error(), c))
		}
		data, rerr := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
		resp.Body.Close()
		if rerr != nil {
			return rerr
		}
		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) && attempt < maxRetries {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(c.wait(pause(resp.Header, attempt))):
			}
			continue
		}
		if egress.Redirected(resp) {
			return fmt.Errorf("the CMDB answered with a redirect (%d), which is not followed: use the address it redirects to", resp.StatusCode)
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return fmt.Errorf("the CMDB answered %d: %s", resp.StatusCode, clip(scrub(string(data), c), 300))
		}
		if out == nil || len(bytes.TrimSpace(data)) == 0 {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("the CMDB's answer is not the JSON expected: %v", err)
		}
		return nil
	}
}

// wait is the pause as the client keeps it: a test shortens it.
func (c *httpJSON) wait(d time.Duration) time.Duration {
	if c.Pace != nil {
		return c.Pace(d)
	}
	return d
}

// scrub removes the credentials from text that may be shown or stored.
func scrub(s string, c *httpJSON) string {
	for _, secret := range []string{c.Pass, c.Headers["Authorization"], c.Headers["X-Api-Key"]} {
		if len(secret) >= 4 {
			s = strings.ReplaceAll(s, secret, "***")
		}
	}
	return s
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

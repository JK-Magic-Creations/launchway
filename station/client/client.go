// Package client is the Station's side of the protocol: the requests a Station makes to its server, each signed with its key as the
// server verifies them (kernel/access/stationkey), and the answers it reads back as typed errors. It makes no retry: a caller that
// wants one decides when, and it sends no request that the contract does not name.
//
// The client reaches the one server the operator configured. Its connections may go to loopback and private addresses, because a
// self-hosted server lives on a private network, and a redirect is never followed.
package client

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// The errors a call answers with. An answer the server gave is an *Error, which matches one of these with errors.Is; a failure to
// reach the server is any other error, and so is the answer of something in between (*Unreached): a proxy that has no server to pass the
// request to answers 401, 404, 409 or 503 of its own, which says nothing of the Station or of an item.
var (
	// ErrRefused is an answer that the Station's credential is not accepted: it is revoked, its key is not the server's, or its
	// signature does not hold. A Station that is refused stops; it does not try again.
	ErrRefused = errors.New("client: the server does not accept the Station's credential")
	// ErrClock is an answer that the request was made at a time too far from the server's: the machine's clock is wrong. The credential is not
	// refused, and the request works once the clock is right.
	ErrClock = errors.New("client: this machine's clock is too far from the server's: set it, by NTP for example")
	// ErrConflict is an answer that the item is not held under the fence named: its lease ended, it finished, or another Station has it.
	ErrConflict = errors.New("client: the item is not held under that fence")
	// ErrNotFound is an answer that the item, the Organization or the pool is not there for the Station.
	ErrNotFound = errors.New("client: not found")
	// ErrRateLimited is an answer that the Organization asked too often.
	ErrRateLimited = errors.New("client: the server is asked too often")
	// ErrUnavailable is an answer that the server cannot serve the request now.
	ErrUnavailable = errors.New("client: the server is unavailable")
	// ErrSuspended is an answer that the Organization is suspended: it can be read and not changed.
	ErrSuspended = errors.New("client: the Organization is suspended")
	// ErrRejected is an answer that the server refuses the values sent.
	ErrRejected = errors.New("client: the server refuses the request")
	// ErrStreamEnded is a claim whose stream ended with no answer: the server is shutting down, or the stream was cut short.
	ErrStreamEnded = errors.New("client: the claim ended with no answer")
)

// revokedReason is the reason a stream gives when the Station's credential is no longer accepted.
const revokedReason = "identity_revoked"

// problemType is how the type of each of the server's problems begins; its code follows.
const problemType = "urn:launchway:problem:"

// clockCode is the code of the refusal of a request whose times are too far from the server's clock.
const clockCode = "clock_skew"

// The codes of the refusals of a part of an object a Station writes.
const (
	// CodeStorageFull: the storage of the Organization is used up.
	CodeStorageFull = "storage_full"
	// CodeObjectTooLarge: the object would be larger than it may be.
	CodeObjectTooLarge = "object_too_large"
	// CodeObjectTooManyParts: the object has as many parts as it may have.
	CodeObjectTooManyParts = "object_too_many_parts"
	// CodeDigestMismatch: the bytes that arrived are not the ones the SHA-256 was made of.
	CodeDigestMismatch = "digest_mismatch"
)

// finalCodes are the codes of the server for the statuses that end what a Station does: its credential, an item or a result. The same status
// with another code, or with none, is not the server's word on that.
func finalCodes() map[int][]string {
	return map[int][]string{
		http.StatusUnauthorized: {"unauthenticated", clockCode},
		http.StatusNotFound:     {"not_found"},
		http.StatusConflict:     {"conflict", "already_exists"},
	}
}

// Unreached is an answer that is not one of the server's problems, so the server was not reached, or its answer did not come back.
type Unreached struct{ Status int }

func (e *Unreached) Error() string {
	return fmt.Sprintf("client: the server was not reached: something on the way answered %d", e.Status)
}

// Error is an answer of the server that is not a success.
type Error struct {
	// Status is the HTTP status and Code the code the problem names.
	Status int
	Code   string
}

func (e *Error) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("client: the server answered %d", e.Status)
	}
	return fmt.Sprintf("client: the server answered %d %s", e.Status, e.Code)
}

// Is matches the sentinel the answer means.
func (e *Error) Is(target error) bool {
	switch {
	case e.Code == clockCode:
		return target == ErrClock
	case e.Status == http.StatusUnauthorized || e.Code == revokedReason:
		return target == ErrRefused
	case e.Status == http.StatusConflict:
		return target == ErrConflict
	case e.Status == http.StatusNotFound:
		return target == ErrNotFound
	case e.Status == http.StatusTooManyRequests:
		return target == ErrRateLimited
	case e.Status == http.StatusServiceUnavailable:
		return target == ErrUnavailable
	case e.Status == http.StatusForbidden && e.Code == "organization_suspended":
		return target == ErrSuspended
	case e.Status == http.StatusBadRequest || e.Status == http.StatusUnprocessableEntity:
		return target == ErrRejected
	}
	return false
}

// Timeouts. The whole client's limit is set above the longest claim, so no call is cut short by it; each call has its own.
const (
	clientTimeout = 90 * time.Second
	callTimeout   = 15 * time.Second
	// assertionLife is how long an assertion is valid. The server checks it once, when the request arrives.
	assertionLife = 30 * time.Second
	// maxAnswer bounds an answer that is read whole.
	maxAnswer = 1 << 20
	// maxPart bounds the answer to a request for a part of a file.
	maxPart = 16 << 20
	// maxEvent bounds an event of a claim's stream, as the contract does.
	maxEvent = 64 << 10
)

// Config is what a client needs. Key, OrganizationID, Station and KeyVersion are the Station's identity; a client that only joins
// needs none of them.
type Config struct {
	// Server is the server's address: https, or http for a loopback host.
	Server string
	// Organization is the slug the Station joined under: the routes of the Organization name it.
	Organization string
	// CA is PEM text of the certificate authority that signed the server's certificate, for a private one. Nil for the system's.
	CA []byte
	// Clock reads the time the assertions are made at.
	Clock clock.Clock

	Key            ed25519.PrivateKey
	OrganizationID uuid.UUID
	Station        uuid.UUID
	KeyVersion     int
	// Start names this run of the program: an id that is larger than that of every run before (a UUID of version 7). uuid.Nil names none.
	Start uuid.UUID
}

// StartHeader is the header of a claim that names the run of the program that makes it.
const StartHeader = "Station-Start"

// Client is a Station's connection to its server.
type Client struct {
	base *url.URL
	http *httpclient.Client
	clk  clock.Clock
	slug string

	key     ed25519.PrivateKey
	orgID   uuid.UUID
	station uuid.UUID
	version int
	start   uuid.UUID
}

// ValidateServer reads a server address: it must be https, or http for a loopback host, and name a host and no path, query or user.
func ValidateServer(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("the server address is not a URL: %w", err)
	}
	host := u.Hostname()
	if host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("the server address names a host, and no path, query or user")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !loopbackHost(host) {
			return nil, errors.New("the server address is http, which is allowed only for a loopback host")
		}
	default:
		return nil, errors.New("the server address is neither https nor http")
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}, nil
}

// loopbackHost says whether a host is the loopback address or a name for it.
func loopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// New returns a client for the server. Its connections go to loopback and private addresses only, its redirects are refused, and
// its certificates are the system's, with those of cfg.CA added.
func New(cfg Config) (*Client, error) {
	base, err := ValidateServer(cfg.Server)
	if err != nil {
		return nil, err
	}
	if cfg.Clock == nil {
		return nil, errors.New("client: a clock is needed")
	}
	opts := []httpclient.Option{httpclient.WithMaxRedirects(0)}
	for _, p := range httpclient.LocalNetworks() {
		opts = append(opts, httpclient.WithAllowedRange(httpclient.Range{Name: "server's network", Prefix: p}))
	}
	if cfg.CA != nil {
		opts = append(opts, httpclient.WithExtraRoots(cfg.CA))
	}
	h, err := httpclient.New(clientTimeout, opts...)
	if err != nil {
		return nil, fmt.Errorf("client: %w", err)
	}
	return &Client{base: base, http: h, clk: cfg.Clock, slug: cfg.Organization, key: cfg.Key, orgID: cfg.OrganizationID, station: cfg.Station, version: cfg.KeyVersion, start: cfg.Start}, nil
}

// Joined is the identity the server gave a Station that joined.
type Joined struct {
	Station        uuid.UUID `json:"station"`
	OrganizationID uuid.UUID `json:"organization"`
	Pool           uuid.UUID `json:"pool"`
	KeyVersion     int       `json:"key_version"`
	Labels         []string  `json:"labels"`
}

// Join exchanges a join code for the Station's identity. The key is the Station's new key; its public half and a proof that the
// Station holds the private half are sent, and the caller keeps the key only when the answer is a success.
func (c *Client) Join(ctx context.Context, code string, key ed25519.PrivateKey) (Joined, error) {
	var j Joined
	body, err := json.Marshal(map[string]string{
		"code":       code,
		"public_key": stationkey.EncodeKey(publicOf(key)),
		"proof":      stationkey.JoinProof(key, code),
	})
	if err != nil {
		return j, err
	}
	raw, err := c.callWithToken(ctx, http.MethodPost, "/v1/stations/join", "", nil, body, "")
	if err != nil {
		return j, err
	}
	if err := json.Unmarshal(raw, &j); err != nil {
		return j, fmt.Errorf("client: the join answer: %w", err)
	}
	return j, nil
}

// Item is an item a claim took. Fence is what every later write of the claim names.
type Item struct {
	Item           uuid.UUID `json:"item"`
	Kind           string    `json:"kind"`
	Subject        uuid.UUID `json:"subject"`
	Fence          int64     `json:"fence"`
	Attempt        int       `json:"attempt"`
	LeaseExpiresAt time.Time `json:"lease_expires_at"`
	// RenewInSeconds is when the server wants the first renewal; a server that does not say gives zero.
	RenewInSeconds int `json:"renew_in_seconds"`
	// LeaseSeconds is how long the lease lasts from the claim on; a server that does not say gives zero.
	LeaseSeconds int `json:"lease_seconds"`
}

// Claim takes up to limit items of the Station's pool whose labels it has, waiting up to wait seconds when there are none. It
// returns no items when the wait ended with none.
// The claim carries the start of the program (Config.Start), so that the word that an earlier run ended never reaches it.
func (c *Client) Claim(ctx context.Context, limit, wait int) ([]Item, error) {
	query := url.Values{"limit": {strconv.Itoa(limit)}, "wait": {strconv.Itoa(wait)}}
	path := c.orgPath("/station-claims")
	claims, err := c.claims(http.MethodGet, path, query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	token, err := stationkey.Sign(c.key, claims)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(wait)*time.Second+callTimeout)
	defer cancel()
	req, err := c.request(ctx, http.MethodGet, path, query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Station "+token)
	if c.start != uuid.Nil {
		req.Header.Set(StartHeader, c.start.String())
	}
	resp, err := c.http.Do(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("client: claim: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, answerOf(resp)
	}
	items, rerr := readClaim(resp.Body)
	return items, closeWith(resp, rerr)
}

// readClaim reads the events of a claim's stream up to its answer: claimed with the items, or empty.
func readClaim(body io.Reader) ([]Item, error) {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 4096), maxEvent)
	var event string
	var data []string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = append(data, strings.TrimPrefix(line, "data: "))
		case line == "":
			items, done, err := claimEvent(event, strings.Join(data, "\n"))
			if err != nil {
				return nil, err
			}
			if done {
				return items, nil
			}
			event, data = "", nil
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("client: claim: %w", err)
	}
	return nil, ErrStreamEnded
}

// claimEvent reads one event: the items of claimed, nothing for empty, and for close the reason it ends with, which is an answer
// only when it says the credential is no longer accepted.
func claimEvent(event, data string) ([]Item, bool, error) {
	switch event {
	case "claimed":
		var out struct {
			Items []Item `json:"items"`
		}
		if err := json.Unmarshal([]byte(data), &out); err != nil {
			return nil, false, fmt.Errorf("client: the claimed event: %w", err)
		}
		return out.Items, true, nil
	case "empty":
		return nil, true, nil
	case "close":
		var out struct {
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal([]byte(data), &out); err == nil && out.Reason == revokedReason {
			return nil, false, &Error{Status: http.StatusUnauthorized, Code: revokedReason}
		}
		return nil, false, ErrStreamEnded
	}
	return nil, false, nil
}

// ErrModulePath is returned by Module for a path that is not a route of a module under the Station's Organization.
var ErrModulePath = errors.New("client: a module route is a path under the Organization, with no query, no dot segment and no empty segment")

// Module makes a signed request to a route of a module under the Station's own Organization, such as a module's own route for the work
// of an item it holds, and returns the body of a success. tail is the path after the Organization's, starting with a slash. The Station
// can reach no other path with it: no query, no dot segment, no empty segment and no escaped slash. A refusal of the server is an *Error.
func (c *Client) Module(ctx context.Context, method, tail string, body []byte) ([]byte, error) {
	if method != http.MethodGet && method != http.MethodPut && method != http.MethodPost || !moduleTail(tail) {
		return nil, ErrModulePath
	}
	return c.call(ctx, method, c.orgPath(tail), "", nil, body)
}

// moduleTail says whether a path is one of a module under the Organization.
func moduleTail(tail string) bool {
	if !strings.HasPrefix(tail, "/") || strings.ContainsAny(tail, "?#\\%") || len(tail) > 512 {
		return false
	}
	for _, seg := range strings.Split(tail[1:], "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// Lease is the answer to a renewal: when the lease ends now, whether the server asks the Station to stop the work, and when it wants the
// next renewal (zero from a server that does not say).
type Lease struct {
	LeaseExpiresAt time.Time `json:"lease_expires_at"`
	Stop           bool      `json:"stop"`
	RenewInSeconds int       `json:"renew_in_seconds"`
	// LeaseSeconds is how long the lease lasts from the renewal on; a server that does not say gives zero.
	LeaseSeconds int `json:"lease_seconds"`
}

// Renew extends the lease of an item the Station holds under the fence.
func (c *Client) Renew(ctx context.Context, item uuid.UUID, fence int64) (Lease, error) {
	body, err := json.Marshal(map[string]int64{"fence": fence})
	if err != nil {
		return Lease{}, err
	}
	raw, err := c.call(ctx, http.MethodPut, c.itemPath(item)+"/lease", "", nil, body)
	if err != nil {
		return Lease{}, err
	}
	var out Lease
	if err := json.Unmarshal(raw, &out); err != nil {
		return Lease{}, fmt.Errorf("client: the renewal answer: %w", err)
	}
	return out, nil
}

// Finish ends an item the Station holds under the fence, with its outcome and code. It answers whether the same finish was made
// before, which changed nothing now.
func (c *Client) Finish(ctx context.Context, item uuid.UUID, fence int64, outcome, code string) (bool, error) {
	body, err := json.Marshal(map[string]any{"fence": fence, "outcome": outcome, "code": code})
	if err != nil {
		return false, err
	}
	raw, err := c.call(ctx, http.MethodPut, c.itemPath(item)+"/result", "", nil, body)
	if err != nil {
		return false, err
	}
	var out struct {
		Replayed bool `json:"replayed"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return false, fmt.Errorf("client: the finish answer: %w", err)
	}
	return out.Replayed, nil
}

// Release hands an item back under the fence: it is queued again at once.
func (c *Client) Release(ctx context.Context, item uuid.UUID, fence int64) error {
	_, err := c.call(ctx, http.MethodDelete, c.itemPath(item)+"/claim", "fence="+strconv.FormatInt(fence, 10), nil, nil)
	return err
}

// Drop says that the Station no longer works on an item it held under the fence. The server then calls it lost, if it had begun, and does not
// wait for the lease to end. What the Station does not hold is left as it is.
func (c *Client) Drop(ctx context.Context, item uuid.UUID, fence int64) error {
	return c.drop(ctx, map[string]any{"item": item, "fence": fence})
}

// DropEarlier says that nothing runs any more of what runs of the program before this one claimed; with its own, nor of what this one did. What
// a later run claimed is left as it is, however late the word arrives.
func (c *Client) DropEarlier(ctx context.Context, own bool) error {
	if c.start == uuid.Nil {
		return c.drop(ctx, map[string]any{})
	}
	return c.drop(ctx, map[string]any{"start": c.start, "is_start_over": own})
}

func (c *Client) drop(ctx context.Context, in map[string]any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	_, err = c.call(ctx, http.MethodPut, c.orgPath("/station-losses"), "", nil, body)
	return err
}

// RotateKey moves the Station to next. The request is signed by the current key and its token names the new one; the new key signs
// that token, as the proof the server asks for. On success the client uses the new key and the version the server answered.
func (c *Client) RotateKey(ctx context.Context, next ed25519.PrivateKey) (int, error) {
	path := c.orgPath("/station-key")
	body := []byte("{}")
	claims, err := c.claims(http.MethodPut, path, "", body)
	if err != nil {
		return 0, err
	}
	claims.NewKey = stationkey.EncodeKey(publicOf(next))
	token, err := stationkey.Sign(c.key, claims)
	if err != nil {
		return 0, err
	}
	headers := map[string]string{"Station-Key-Proof": stationkey.RotateProof(next, token)}
	raw, err := c.callWithToken(ctx, http.MethodPut, path, "", headers, body, token)
	if err != nil {
		return 0, err
	}
	var out struct {
		KeyVersion int `json:"key_version"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return 0, fmt.Errorf("client: the rotation answer: %w", err)
	}
	c.key, c.version = next, out.KeyVersion
	return out.KeyVersion, nil
}

// orgPath is the path of a route of the Station's Organization, which the routes name by its slug.
func (c *Client) orgPath(tail string) string {
	return "/v1/organizations/" + c.slug + tail
}

// itemPath is the path of an item of the Station's Organization.
func (c *Client) itemPath(item uuid.UUID) string {
	return c.orgPath("/station-items/" + item.String())
}

// call sends a signed request and returns the body of a success.
func (c *Client) call(ctx context.Context, method, path, rawQuery string, headers map[string]string, body []byte) ([]byte, error) {
	claims, err := c.claims(method, path, rawQuery, body)
	if err != nil {
		return nil, err
	}
	token, err := stationkey.Sign(c.key, claims)
	if err != nil {
		return nil, err
	}
	return c.callWithToken(ctx, method, path, rawQuery, headers, body, token)
}

// callWithToken sends a request with a token made for it and returns the body of a success. An empty token sends no credential, which
// only the ceremony routes accept.
func (c *Client) callWithToken(ctx context.Context, method, path, rawQuery string, headers map[string]string, body []byte, token string) ([]byte, error) {
	return c.callWithTokenWithin(ctx, callTimeout, method, path, rawQuery, headers, body, token)
}

// callWithTokenWithin is callWithToken with the time the call may take.
func (c *Client) callWithTokenWithin(ctx context.Context, limit time.Duration, method, path, rawQuery string, headers map[string]string, body []byte, token string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	req, err := c.request(ctx, method, path, rawQuery, body)
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Station "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("client: %s: %w", method, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, answerOf(resp)
	}
	most := int64(maxAnswer)
	if headers["Range"] != "" {
		most = maxPart
	}
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, most))
	return raw, closeWith(resp, rerr)
}

// claims are the claims of an assertion for a request: its binding as stationkey defines it, and the Station's identity.
func (c *Client) claims(method, path, rawQuery string, body []byte) (stationkey.Claims, error) {
	var zero stationkey.Claims
	if c.key == nil {
		return zero, errors.New("client: the Station has no key")
	}
	audience, digest, idem, err := stationkey.Binding(stationkey.Request{Method: method, Path: path, RawQuery: rawQuery, Body: body})
	if err != nil {
		return zero, err
	}
	if c.version < 1 || c.version > math.MaxInt32 {
		return zero, errors.New("client: the key version is out of range")
	}
	now := c.clk.Now()
	jti, err := stationkey.Random(16)
	if err != nil {
		return zero, err
	}
	return stationkey.Claims{
		Issuer: c.station.String(), Subject: c.station.String(), Organization: c.orgID.String(), KeyVersion: int32(c.version),
		Audience: audience, BodyDigest: digest, IdempotencyKey: idem, IssuedAt: now.Unix(), Expires: now.Add(assertionLife).Unix(), ID: jti,
	}, nil
}

// request makes the HTTP request for a path of the server.
func (c *Client) request(ctx context.Context, method, path, rawQuery string, body []byte) (*http.Request, error) {
	u := *c.base
	u.Path = path
	u.RawQuery = rawQuery
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rd)
	if err != nil {
		return nil, fmt.Errorf("client: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Launchway-Station-Runs", runs)
	return req, nil
}

// runs names what this Station runs of what was added to a step after the first release. The server gives a step that needs one of them only
// to a Station that names it; an older server ignores the header.
const runs = "outputs,resources,services,split"

// answerOf is the error of an answer that is not a success: an *Error when the body is a problem of the server's, and otherwise an *Unreached.
// It reads and closes the body; a failure to read or close it is joined to the error, so the answer keeps its type.
func answerOf(resp *http.Response) error {
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	var p problem
	if json.Unmarshal(raw, &p) != nil || !p.isServers(resp.StatusCode) {
		return closeWith(resp, errors.Join(&Unreached{Status: resp.StatusCode}, rerr))
	}
	return closeWith(resp, errors.Join(&Error{Status: resp.StatusCode, Code: p.Code}, rerr))
}

// problem is what a Station reads of a problem document.
type problem struct {
	Type   string `json:"type"`
	Status int    `json:"status"`
	Code   string `json:"code"`
}

// isServers says whether the problem is one the server writes, under the status it came with.
func (p problem) isServers(status int) bool {
	if p.Code == "" || p.Type != problemType+p.Code || p.Status != status {
		return false
	}
	known, isFinal := finalCodes()[status]
	return !isFinal || slices.Contains(known, p.Code)
}

// closeWith closes the body of an answer and joins a failure to close it to err.
func closeWith(resp *http.Response, err error) error {
	return errors.Join(err, resp.Body.Close())
}

// publicOf is the public half of a key: an Ed25519 private key ends with it.
func publicOf(key ed25519.PrivateKey) ed25519.PublicKey {
	return ed25519.PublicKey(key[ed25519.SeedSize:])
}

// MayTryAgain says whether a call that failed can be made again: the server was not reached, or it answered that it is in trouble, is asked too
// often, or finds the machine's clock wrong. Any other answer of the server is final.
func MayTryAgain(err error) bool {
	var answer *Error
	if errors.As(err, &answer) {
		return answer.Status >= http.StatusInternalServerError || answer.Status == http.StatusTooManyRequests || answer.Code == clockCode
	}
	return isNetwork(err)
}

// isNetwork says whether an error is a failure to reach the server, rather than an answer of it.
func isNetwork(err error) bool {
	var answer *Error
	return err != nil && !errors.As(err, &answer)
}

// IsNetwork says whether an error is a failure to reach the server or to read its answer, which a caller may try again.
func IsNetwork(err error) bool { return isNetwork(err) }

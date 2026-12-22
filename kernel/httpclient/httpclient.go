// Package httpclient is the one place that makes an HTTP client. Every request takes a
// context, and the client sets a limit on the whole request (at most MaxTimeout) and on
// each stage of the connection, so no call can hang for ever.
//
// It also decides where a request may go. A connection is refused when the address it
// would be made to (checked after the name is resolved, so a name that resolves to an
// inside address does not get through) is loopback, link-local (which holds the cloud
// metadata address), private, a carrier-grade, multicast or reserved range, or one that
// carries an IPv4 address inside an IPv6 one (NAT64, 6to4, Teredo), unless the caller
// names a range to allow. A redirect may only stay on the host of the first request, a bounded
// number of times, and may not leave https for http. There is no proxy: a proxy would be
// the address the guard sees.
//
// A client trusts the system's certificate authorities. WithExtraRoots adds the certificates of a private authority to them, for a
// server whose certificate that authority signed; nothing turns verification off.
package httpclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

var (
	// ErrNoTimeout is returned by New when the timeout is not positive.
	ErrNoTimeout = errors.New("httpclient: a client needs a positive timeout")
	// ErrTimeoutTooLong is returned by New when the timeout is over MaxTimeout.
	ErrTimeoutTooLong = errors.New("httpclient: the timeout is over the maximum")
	// ErrBadOption is returned by New for an option that cannot be used.
	ErrBadOption = errors.New("httpclient: a bad option")
	// ErrBlockedAddress is the error of a connection to an address the guard refuses.
	ErrBlockedAddress = errors.New("httpclient: the address is not allowed")
	// ErrRedirect is the error of a redirect the policy refuses.
	ErrRedirect = errors.New("httpclient: the redirect is not allowed")
)

const (
	// MaxTimeout is the longest timeout a client may have.
	MaxTimeout = 5 * time.Minute
	// MaxRedirects is the most redirects a client may be allowed to follow.
	MaxRedirects     = 10
	defaultRedirects = 5
)

// Range is a named address range a caller allows, such as the cluster's pod network.
type Range struct {
	Name   string
	Prefix netip.Prefix
}

// Guard judges an address a connection is about to be made to. It returns an error to refuse it. It
// can only add to what the client already refuses.
type Guard func(addr netip.Addr) error

// Option changes how New makes a client.
type Option func(*settings) error

type settings struct {
	allowed   []Range
	guards    []Guard
	redirects int
	hosts     []string
	roots     *x509.CertPool
	socket    string
	peer      *tls.Config
	dial      time.Duration
	streams   bool
}

// WithStreams lets an answer's body last as long as its request's context: the timeout then bounds the connection and the wait for the
// answer's headers, not the whole request. It is for a stream that lasts as long as what it streams, such as the output of a container.
// New refuses it without WithUnixSocket, so no request to the network is ever without a bound, and a request whose context can never
// end is refused.
func WithStreams() Option {
	return func(s *settings) error {
		s.streams = true
		return nil
	}
}

// WithAllowedRange lets connections to addresses inside the range, which are refused by default.
func WithAllowedRange(r Range) Option {
	return func(s *settings) error {
		if r.Name == "" || !r.Prefix.IsValid() {
			return fmt.Errorf("%w: a range needs a name and a valid prefix", ErrBadOption)
		}
		s.allowed = append(s.allowed, r)
		return nil
	}
}

// WithGuard adds a check on every address a connection is made to.
func WithGuard(g Guard) Option {
	return func(s *settings) error {
		if g == nil {
			return fmt.Errorf("%w: a nil guard", ErrBadOption)
		}
		s.guards = append(s.guards, g)
		return nil
	}
}

// WithMaxRedirects sets how many redirects are followed, from 0 to MaxRedirects. The default is 5.
func WithMaxRedirects(n int) Option {
	return func(s *settings) error {
		if n < 0 || n > MaxRedirects {
			return fmt.Errorf("%w: redirects must be from 0 to %d", ErrBadOption, MaxRedirects)
		}
		s.redirects = n
		return nil
	}
}

// WithExtraRoots adds the certificates in pemText, PEM blocks of certificates, to the system's roots for the client's connections.
// Verification stays on: a server's certificate must still chain to one of them, or to a system root, and match its name. A text
// with no certificate in it is refused.
func WithExtraRoots(pemText []byte) Option {
	return func(s *settings) error {
		pool, err := x509.SystemCertPool()
		if err != nil {
			return fmt.Errorf("%w: the system's roots: %w", ErrBadOption, err)
		}
		if !pool.AppendCertsFromPEM(pemText) {
			return fmt.Errorf("%w: the text holds no certificate", ErrBadOption)
		}
		s.roots = pool
		return nil
	}
}

// WithPeer makes a client for another server of the same installation, at an address the operator set: it trusts roots and nothing
// else (not the system's), shows the server the certificate that cert gives for what the server accepts, asks for a certificate made for name whatever address it dials, speaks TLS 1.3
// only and gives up on a connection that does not open within dial. It goes together with WithAllowedRange, since such a server is
// at a private address.
func WithPeer(roots *x509.CertPool, cert func(*tls.CertificateRequestInfo) (*tls.Certificate, error), name string, dial time.Duration) Option {
	return func(s *settings) error {
		if roots == nil || cert == nil || name == "" || dial <= 0 {
			return fmt.Errorf("%w: a peer needs its roots, a certificate, a name and a time to connect", ErrBadOption)
		}
		s.peer = &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, GetClientCertificate: cert, ServerName: name}
		s.dial = dial
		return nil
	}
}

// WithRedirectHosts names hosts a redirect may go to besides the host of the first request.
func WithRedirectHosts(hosts ...string) Option {
	return func(s *settings) error {
		if slices.Contains(hosts, "") {
			return fmt.Errorf("%w: an empty host", ErrBadOption)
		}
		s.hosts = append(s.hosts, hosts...)
		return nil
	}
}

// WithUnixSocket makes the client speak plain HTTP to the unix socket at path, and to nothing else: every connection is made to that
// socket. A request's host is only the name sent in the Host header and is not dialled; a request whose host is an IP address is
// refused, and so is https, since no TLS is attempted over a socket. It cannot be combined with WithExtraRoots. The other limits
// (timeouts, redirects) apply as they do to a TCP client.
func WithUnixSocket(path string) Option {
	return func(s *settings) error {
		if !filepath.IsAbs(path) {
			return fmt.Errorf("%w: a unix socket needs an absolute path", ErrBadOption)
		}
		s.socket = path
		return nil
	}
}

// Client sends requests with a limit on the time each may take and a guard on where they go.
type Client struct {
	c *http.Client
}

// notPublic are the ranges no public server is in, besides those netip names (blocked): the shared range of carrier-grade NAT, which
// is inside someone's network; the ranges reserved for protocols, documentation, measurement and the future; and the ranges whose
// IPv6 addresses stand for an IPv4 one, through which a gateway of the network would lead to an address refused here.
func notPublic() []netip.Prefix {
	return []netip.Prefix{
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.88.99.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("::/96"), netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("100::/64"), netip.MustParsePrefix("fec0::/10"),
	}
}

// blocked reports whether an address is one that connections are refused to unless a range allows it.
func blocked(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsInterfaceLocalMulticast() ||
		addr.IsMulticast() || addr.IsPrivate() || addr.IsUnspecified() || slices.ContainsFunc(notPublic(), func(p netip.Prefix) bool { return p.Contains(addr) })
}

// check is the guard of the dialler: it runs for every address a connection is made to.
func (s *settings) check(addr netip.Addr) error {
	addr = addr.Unmap()
	if blocked(addr) && !slices.ContainsFunc(s.allowed, func(r Range) bool { return r.Prefix.Contains(addr) }) {
		return fmt.Errorf("%w: %s is loopback, link-local, private or reserved", ErrBlockedAddress, addr)
	}
	for _, g := range s.guards {
		if err := g(addr); err != nil {
			return fmt.Errorf("%w: %w", ErrBlockedAddress, err)
		}
	}
	return nil
}

// control is net.Dialer.Control: it sees the resolved address before the connection is made.
func (s *settings) control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBlockedAddress, err)
	}
	return s.check(ap.Addr())
}

// redirect is http.Client.CheckRedirect: same host (or a named one), bounded, never https to http.
func (s *settings) redirect(req *http.Request, via []*http.Request) error {
	if len(via) > s.redirects {
		return fmt.Errorf("%w: more than %d redirects", ErrRedirect, s.redirects)
	}
	first := via[0]
	switch {
	case first.URL.Scheme == "https" && req.URL.Scheme != "https":
		return fmt.Errorf("%w: from https to %s", ErrRedirect, req.URL.Scheme)
	case req.URL.Hostname() != first.URL.Hostname() && !slices.Contains(s.hosts, req.URL.Hostname()):
		return fmt.Errorf("%w: to another host, %s", ErrRedirect, req.URL.Hostname())
	}
	return nil
}

// New returns a client whose requests end after timeout, however slow the server is (WithStreams excepted).
func New(timeout time.Duration, opts ...Option) (*Client, error) {
	switch {
	case timeout <= 0:
		return nil, ErrNoTimeout
	case timeout > MaxTimeout:
		return nil, fmt.Errorf("%w: %s", ErrTimeoutTooLong, MaxTimeout)
	}
	s := &settings{redirects: defaultRedirects}
	for _, opt := range opts {
		if err := opt(s); err != nil {
			return nil, err
		}
	}
	stage := min(timeout, 10*time.Second)
	dial := stage
	if s.dial > 0 {
		dial = min(s.dial, stage)
	}
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: dial, KeepAlive: 30 * time.Second, Control: s.control}).DialContext,
		TLSHandshakeTimeout:   stage,
		ResponseHeaderTimeout: timeout,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConns:          100,
		ForceAttemptHTTP2:     true,
	}
	if s.roots != nil {
		transport.TLSClientConfig = &tls.Config{RootCAs: s.roots}
	}
	if s.peer != nil {
		if s.roots != nil || s.socket != "" {
			return nil, fmt.Errorf("%w: a peer has its own roots and no socket", ErrBadOption)
		}
		transport.TLSClientConfig = s.peer
	}
	if s.socket != "" {
		if s.roots != nil {
			return nil, fmt.Errorf("%w: a unix socket has no TLS, so it cannot take extra roots", ErrBadOption)
		}
		transport.DialContext = unixDialer(s.socket, stage)
		transport.DialTLSContext = func(context.Context, string, string) (net.Conn, error) {
			return nil, fmt.Errorf("%w: no TLS over a unix socket", ErrBlockedAddress)
		}
	}
	client := &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: s.redirect}
	if s.streams {
		if s.socket == "" {
			return nil, fmt.Errorf("%w: only a client of a unix socket may stream without a limit of time", ErrBadOption)
		}
		client.Timeout, client.Transport = 0, endless{transport}
	}
	return &Client{c: client}, nil
}

// endless is the transport of a client that streams: its requests have no limit of time of their own, so each must come with a context
// that can end.
type endless struct{ next http.RoundTripper }

func (e endless) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Context().Done() == nil {
		return nil, fmt.Errorf("%w: a request that may stream needs a context that ends", ErrBadOption)
	}
	return e.next.RoundTrip(req)
}

// HTTPClient returns the configured *http.Client, for a library that needs one. It has the same limits, guard
// and redirect policy; a caller must not change its fields.
func (c *Client) HTTPClient() *http.Client { return c.c }

// Do sends the request with ctx. The caller closes the response body.
func (c *Client) Do(ctx context.Context, req *http.Request) (*http.Response, error) {
	resp, err := c.c.Do(req.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("http %s %s: %w", req.Method, req.URL.Redacted(), err)
	}
	return resp, nil
}

// unixDialer returns the dialler of a client with WithUnixSocket: it connects to path whatever the request's host, and refuses a host
// that is an IP address, which would be a TCP connection the client was not given.
func unixDialer(path string, stage time.Duration) func(context.Context, string, string) (net.Conn, error) {
	d := &net.Dialer{Timeout: stage}
	return func(ctx context.Context, _, address string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrBlockedAddress, err)
		}
		if _, perr := netip.ParseAddr(host); perr == nil {
			return nil, fmt.Errorf("%w: %s is a TCP address; the client speaks only to its unix socket", ErrBlockedAddress, host)
		}
		return d.DialContext(ctx, "unix", path)
	}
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
